// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	sdkstdio "github.com/eshu-hq/eshu-sdk/collector/stdio"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	sdkotel "github.com/eshu-hq/eshu-sdk/otel"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/scope"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/eshu-hq/eshu-collector-document-import/internal/ocr/tesseract"
)

// sdkStdioRequest mirrors core extensionhost.Request on the stdio wire.
type sdkStdioRequest struct {
	ProtocolVersion string                     `json:"protocol_version"`
	Claim           sdkcollector.Claim         `json:"claim"`
	Contract        sdkcollector.Contract      `json:"contract"`
	Config          map[string]any             `json:"config,omitempty"`
	Continuation    json.RawMessage            `json:"continuation,omitempty"`
	TraceContext    *sdkcollector.TraceContext `json:"trace_context,omitempty"`
}

const (
	// sdkStdioMaxRequestBytes caps one host claim request, mirroring the
	// synthetic window emitter: the host's request is a bounded claim
	// envelope and anything past the cap fails closed.
	sdkStdioMaxRequestBytes = 4 << 20
	// sdkStdioDefaultMaxResultBytes bounds the encoded JSON result written to
	// stdout (matching paging.DefaultStdoutLimitBytes). Telemetry is dropped
	// before facts when attaching Result.Telemetry would cross this cap.
	sdkStdioDefaultMaxResultBytes int64 = 4 << 20
	// grantDeniedFailureClass is the bounded failure class a terminal
	// denial ack carries. The host records it on the claim, so a
	// deterministic denial terminal-fails instead of burning the attempt
	// budget on retries that can never succeed.
	grantDeniedFailureClass = "grant_denied"
	// componentHomeEnv is the registry home the activation reconcile
	// populates with live producer grants before install. It is owned by
	// the component registry contract; this caller only reads it.
	componentHomeEnv = "ESHU_COMPONENT_HOME"
)

// extractorFactory constructs the OCR extractor with live OpenTelemetry
// signals for one claim invocation.
type extractorFactory func(Config, trace.Tracer, *tesseract.Instruments, *slog.Logger) (extractor, error)

// sdkStdioDeps carries the stdio adapter's seams. Production wires the
// installed manifest, the activation registry home, and the pinned engine;
// tests inject a stub extractor, a temp manifest, a temp grant home, a tight
// byte cap, or span recorders so no test needs tesseract or a live backend.
type sdkStdioDeps struct {
	getenv            func(string) string
	manifestPath      string
	grantHome         string
	newExtractor      extractorFactory
	stderr            io.Writer
	maxResultBytes    int64
	disableGlobalOTEL bool
	spanProcessors    []sdktrace.SpanProcessor
}

// captureCommitter holds one drain in memory instead of committing it to
// Postgres: the satellite child has no database handle, so the drain's
// envelopes are projected onto the SDK wire and acked for the host to
// commit through its own grant-checked path.
type captureCommitter struct {
	envelopes []docfacts.Envelope
}

// compile-time proof that the capture stays on the local drain boundary.
var _ generationCommitter = (*captureCommitter)(nil)

// CommitScopeGeneration drains one generation's fact channel into memory.
func (c *captureCommitter) CommitScopeGeneration(
	_ context.Context,
	_ scope.IngestionScope,
	_ scope.ScopeGeneration,
	channel <-chan docfacts.Envelope,
) error {
	for envelope := range channel {
		c.envelopes = append(c.envelopes, envelope)
	}
	return nil
}

// serveSDKStdio serves one host claim from stdin and writes one SDK result
// to stdout. It bootstraps canonical OpenTelemetry via sdkotel.BootstrapCollector,
// runs startup verification and the pinned OCR drain with live Meter/Tracer/
// Logger signals, relays bounded eshu_dp_ocr_* deltas in Result.Telemetry, and
// commits the drained envelopes into the SDK result only when live producer
// grants authorize every emitted kind.
func serveSDKStdio(ctx context.Context, stdin io.Reader, stdout io.Writer, deps sdkStdioDeps) error {
	silenceOTELGlobals()
	if ctx == nil {
		ctx = context.Background()
	}
	getenv := deps.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	stderr := deps.stderr
	if stderr == nil {
		stderr = io.Discard
	}
	maxResultBytes := deps.maxResultBytes
	if maxResultBytes <= 0 {
		maxResultBytes = sdkStdioDefaultMaxResultBytes
	}
	newExtractor := deps.newExtractor
	if newExtractor == nil {
		newExtractor = defaultSDKStdioExtractor
	}

	fallbackLogger := newFallbackLogger(stderr)
	request, err := decodeSDKStdioRequest(stdin)
	if err != nil {
		fallbackLogger.WarnContext(ctx, "sdk-stdio request rejected", slog.String("reason", reasonDecodeRequestFailed))
		return boundedSDKStdioError(reasonDecodeRequestFailed, nil)
	}
	if err := sdkstdio.RequireProtocol(request.ProtocolVersion, sdkcollector.ProtocolVersionV1Alpha1); err != nil {
		fallbackLogger.WarnContext(ctx, "sdk-stdio protocol rejected", slog.String("reason", reasonUnsupportedProtocol))
		return boundedSDKStdioError(reasonUnsupportedProtocol, sdkcollector.ErrUnsupportedProtocol)
	}

	sdkReq := sdkcollector.Request{
		ProtocolVersion: request.ProtocolVersion,
		Claim:           request.Claim,
		Contract:        request.Contract,
		Config:          request.Config,
		TraceContext:    request.TraceContext,
	}
	tracedCtx, rt, err := sdkotel.BootstrapCollector(ctx, sdkotel.CollectorConfig{
		ServiceName:            applicationName,
		ServiceVersion:         buildinfo.AppVersion(),
		Component:              "collector",
		RuntimeRole:            "collector",
		LogWriter:              stderr,
		DisableGlobalProviders: deps.disableGlobalOTEL,
	}, sdkReq)
	if err != nil {
		fallbackLogger.WarnContext(ctx, "sdk-stdio telemetry bootstrap failed", slog.String("reason", reasonTelemetryBootstrapFailed))
		return boundedSDKStdioError(reasonTelemetryBootstrapFailed, nil)
	}
	for _, sp := range deps.spanProcessors {
		if sp != nil {
			rt.TracerProvider.RegisterSpanProcessor(sp)
		}
	}
	defer func() {
		shutdownCtx := context.WithoutCancel(tracedCtx)
		if shutdownErr := rt.Shutdown(shutdownCtx); shutdownErr != nil {
			rt.Logger.WarnContext(shutdownCtx, "collector telemetry shutdown failed",
				slog.String("reason", reasonTelemetryShutdownFailed),
			)
		}
	}()

	claims, err := newClaimInstruments(rt.Meter(""))
	if err != nil {
		rt.Logger.WarnContext(tracedCtx, "sdk-stdio telemetry instrument init failed", slog.String("reason", reasonTelemetryInitFailed))
		return boundedSDKStdioError(reasonTelemetryInitFailed, nil)
	}
	ocrInst, err := tesseract.NewInstruments(rt.Meter(""))
	if err != nil {
		rt.Logger.WarnContext(tracedCtx, "sdk-stdio OCR instrument init failed", slog.String("reason", reasonTelemetryInitFailed))
		return boundedSDKStdioError(reasonTelemetryInitFailed, nil)
	}

	claimStart := time.Now()
	claimCtx, claimSpan := rt.Tracer("").Start(tracedCtx, spanOCRClaim)
	claimOutcome := claimOutcomeError
	failureReason := ""
	var scanSummary scanReport
	generationsCount := 0
	factsCount := 0
	claimRecorded := false
	defer func() {
		if !claimRecorded {
			claims.recordClaim(context.WithoutCancel(claimCtx), claimOutcome, time.Since(claimStart))
		}
		claimSpan.SetAttributes(
			attribute.String("ocr.claim.outcome", canonicalClaimOutcome(claimOutcome)),
			attribute.Int("ocr.artifacts.accepted", len(scanSummary.artifacts)),
			attribute.Int("ocr.artifacts.skipped_irregular", scanSummary.skippedIrregular),
			attribute.Int("ocr.artifacts.skipped_oversize", scanSummary.skippedOversize),
			attribute.Int("ocr.artifacts.skipped_duplicate", scanSummary.skippedDuplicate),
			attribute.Int("ocr.artifacts.skipped_over_cap", scanSummary.skippedOverCap),
			attribute.Int("ocr.generations", generationsCount),
			attribute.Int("ocr.facts", factsCount),
		)
		if failureReason != "" {
			claimSpan.SetStatus(codes.Error, canonicalFailureReason(failureReason))
		}
		claimSpan.End()
	}()

	failClaim := func(reason string, cause error) error {
		code := canonicalFailureReason(reason)
		claimOutcome = claimOutcomeError
		failureReason = code
		rt.Logger.WarnContext(claimCtx, "sdk-stdio claim failed", slog.String("reason", code))
		return boundedSDKStdioError(code, cause)
	}

	cfg, err := loadImportConfig(getenv)
	if err != nil {
		return failClaim(reasonConfigInvalid, nil)
	}
	if !cfg.Enabled {
		return failClaim(reasonCollectorDisabled, nil)
	}
	manifest, err := loadSDKStdioManifest(deps.manifestPath)
	if err != nil {
		return failClaim(reasonManifestInvalid, nil)
	}
	contract, err := sdkContractForManifest(manifest)
	if err != nil {
		return failClaim(reasonManifestInvalid, nil)
	}
	validator := sdkcollector.NewValidator(contract)
	grantHome := deps.grantHome
	if grantHome == "" {
		grantHome = strings.TrimSpace(getenv(componentHomeEnv))
	}
	grants := liveProducerGrants(grantHome)
	now := time.Now().UTC()
	denyWithTelemetry := func() error {
		claimOutcome = claimOutcomeGrantDenied
		failureReason = reasonGrantDenied
		collectCtx := context.WithoutCancel(claimCtx)
		claims.recordClaim(collectCtx, claimOutcomeGrantDenied, time.Since(claimStart))
		claimRecorded = true
		tel := collectSDKStdioTelemetry(collectCtx, rt)
		if denyErr := denySDKStdio(collectCtx, stdout, validator, request.Claim, tel, maxResultBytes, rt.Logger); denyErr != nil {
			return failClaim(denyReason(denyErr), nil)
		}
		return nil
	}
	governed := componentgrant.DocumentationGovernedKinds()
	if err := manifest.ValidateWithGrantsAt(grants, governed, now); err != nil {
		return denyWithTelemetry()
	}

	engine, err := newExtractor(cfg, rt.Tracer(""), ocrInst, rt.Logger)
	if err != nil {
		return failClaim(reasonEngineInitFailed, nil)
	}

	scanCtx, scanSpan := rt.Tracer("").Start(claimCtx, spanOCRScan)
	src, err := newDirSourceContext(scanCtx, cfg.ArtifactDir, sourceOptions{
		engine:        engine,
		sourceSystem:  cfg.SourceSystem,
		scopePrefix:   cfg.ScopePrefix,
		maxInputBytes: cfg.Tesseract.MaxInputBytes,
		maxArtifacts:  cfg.MaxArtifacts,
	}, rt.Logger)
	if err != nil {
		scanSpan.SetStatus(codes.Error, reasonSourceScanFailed)
		scanSpan.End()
		return failClaim(reasonSourceScanFailed, nil)
	}
	scanSummary = src.scan
	claims.recordScan(scanCtx, scanSummary)
	scanSpan.SetAttributes(
		attribute.Int("ocr.artifacts.accepted", len(scanSummary.artifacts)),
		attribute.Int("ocr.artifacts.skipped_irregular", scanSummary.skippedIrregular),
		attribute.Int("ocr.artifacts.skipped_oversize", scanSummary.skippedOversize),
		attribute.Int("ocr.artifacts.skipped_duplicate", scanSummary.skippedDuplicate),
		attribute.Int("ocr.artifacts.skipped_over_cap", scanSummary.skippedOverCap),
	)
	scanSpan.End()

	capture := &captureCommitter{}
	generationsCount, _, err = drainOnce(claimCtx, src, capture, rt.Logger)
	if err != nil {
		reason := reasonDrainFailed
		switch {
		case errors.Is(err, context.Canceled):
			reason = reasonDrainCanceled
		case errors.Is(err, context.DeadlineExceeded):
			reason = reasonDrainDeadlineExceeded
		}
		return failClaim(reason, err)
	}

	emitted := make([]sdkcollector.Fact, 0, len(capture.envelopes))
	for _, envelope := range capture.envelopes {
		fact, err := sdkFactFromEnvelope(envelope)
		if err != nil {
			return failClaim(reasonFactProjectionFailed, nil)
		}
		// The satellite speaks for the claim: the wire binds every fact
		// to the claimed scope and generation while the content-derived
		// identity (stable key and payload) travels unchanged. The host
		// re-keys to the work item again before its durable commit, so no
		// content identity is lost at commit time.
		fact.SourceRef.SourceSystem = request.Claim.SourceSystem
		fact.SourceRef.ScopeID = request.Claim.Scope.ID
		fact.SourceRef.GenerationID = request.Claim.GenerationID
		allowed, _ := componentgrant.EvaluateEmission(
			grants,
			governed,
			manifest.Metadata.ID,
			manifest.Metadata.Version,
			fact.Kind,
			fact.SchemaVersion,
			manifest.Spec.CollectorKinds,
			now,
		)
		if !allowed {
			return denyWithTelemetry()
		}
		emitted = append(emitted, fact)
	}

	factsCount = len(emitted)
	result := sdkcollector.Result{
		ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
		Claim:           request.Claim,
		Generation: sdkcollector.Generation{
			ID:         request.Claim.GenerationID,
			ObservedAt: now,
		},
	}
	if len(emitted) == 0 {
		claimOutcome = claimOutcomeUnchanged
		result.State = sdkcollector.ResultUnchanged
		result.Statuses = []sdkcollector.Status{{Class: sdkcollector.StatusComplete, FactCount: 0}}
	} else {
		claimOutcome = claimOutcomeComplete
		result.State = sdkcollector.ResultComplete
		result.Facts = emitted
		result.Statuses = []sdkcollector.Status{{Class: sdkcollector.StatusComplete, FactCount: len(emitted)}}
	}

	collectCtx := context.WithoutCancel(claimCtx)
	claims.recordFacts(collectCtx, emitted)
	claims.recordClaim(collectCtx, claimOutcome, time.Since(claimStart))
	claimRecorded = true
	result.Telemetry = collectSDKStdioTelemetry(collectCtx, rt)

	if _, err := validator.ValidateResult(result); err != nil {
		return failClaim(reasonResultValidationFailed, nil)
	}
	if err := encodeSDKStdioResult(collectCtx, stdout, result, maxResultBytes, rt.Logger); err != nil {
		if errors.Is(err, errMaxResultBytesExceeded) {
			return failClaim(reasonMaxResultBytesExceeded, nil)
		}
		return failClaim(reasonResultEncodeFailed, nil)
	}
	rt.Logger.InfoContext(collectCtx, "sdk-stdio claim completed",
		slog.String("outcome", canonicalClaimOutcome(claimOutcome)),
		slog.Int("generations", generationsCount),
		slog.Int("facts", factsCount),
	)
	return nil
}

// defaultSDKStdioExtractor verifies the pinned tesseract installation and
// wires the live OpenTelemetry tracer, OCR metric instruments, and canonical
// stderr logger from sdkotel.BootstrapCollector.
func defaultSDKStdioExtractor(
	cfg Config,
	tracer trace.Tracer,
	instruments *tesseract.Instruments,
	logger *slog.Logger,
) (extractor, error) {
	return buildEngine(cfg.Tesseract, tracer, instruments, logger)
}

// hasSDKStdioFlag reports whether the invocation asks for the satellite
// claim adapter.
func hasSDKStdioFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--sdk-stdio" {
			return true
		}
	}
	return false
}

// runSDKStdioCommand serves one host claim on stdio. Only the bare
// --sdk-stdio flag is admitted: any other argument is a miswired adapter
// invocation and fails closed instead of serving under surprising flags.
func runSDKStdioCommand(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	for _, arg := range args {
		if arg != "--sdk-stdio" {
			newFallbackLogger(stderr).WarnContext(ctx, "sdk-stdio rejected unexpected arguments",
				slog.String("reason", reasonInvalidArgs),
			)
			return boundedSDKStdioError(reasonInvalidArgs, nil)
		}
	}
	return serveSDKStdio(ctx, stdin, stdout, sdkStdioDeps{getenv: os.Getenv, stderr: stderr})
}

// sdkFactFromEnvelope projects one documentation envelope onto its collector
// SDK wire shape. Host-owned fields (FactID, CollectorKind, FencingToken)
// never cross the wire. The returned fact shares the envelope payload map.
func sdkFactFromEnvelope(envelope docfacts.Envelope) (sdkcollector.Fact, error) {
	confidence, err := sdkConfidence(envelope.SourceConfidence)
	if err != nil {
		return sdkcollector.Fact{}, err
	}
	return sdkcollector.Fact{
		Kind:             envelope.FactKind,
		SchemaVersion:    envelope.SchemaVersion,
		StableKey:        envelope.StableFactKey,
		SourceConfidence: confidence,
		ObservedAt:       envelope.ObservedAt.UTC(),
		Tombstone:        envelope.IsTombstone,
		SourceRef: sdkcollector.SourceRef{
			SourceSystem: envelope.SourceRef.SourceSystem,
			ScopeID:      envelope.SourceRef.ScopeID,
			GenerationID: envelope.SourceRef.GenerationID,
			FactKey:      envelope.SourceRef.FactKey,
			URI:          envelope.SourceRef.SourceURI,
			RecordID:     envelope.SourceRef.SourceRecordID,
		},
		Payload: envelope.Payload,
	}, nil
}

func sdkConfidence(value docfacts.SourceConfidence) (sdkcollector.SourceConfidence, error) {
	switch value {
	case docfacts.SourceConfidenceObserved:
		return sdkcollector.SourceConfidenceObserved, nil
	case docfacts.SourceConfidenceReported:
		return sdkcollector.SourceConfidenceReported, nil
	case docfacts.SourceConfidenceInferred:
		return sdkcollector.SourceConfidenceInferred, nil
	case docfacts.SourceConfidenceDerived:
		return sdkcollector.SourceConfidenceDerived, nil
	default:
		return "", fmt.Errorf("source_confidence %q has no SDK wire value", value)
	}
}
