// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/telemetrycontract"
	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	// Span names bracketing collector-level work under --sdk-stdio. Engine
	// calls add telemetrycontract.SpanOCRExtract ("ocr.extract") and
	// telemetrycontract.SpanOCRRecognize ("ocr.recognize") as children.
	spanOCRClaim = "ocr.claim"
	spanOCRScan  = "ocr.scan"

	// Closed-set claim outcomes recorded on eshu_dp_ocr_claims_total,
	// eshu_dp_ocr_claim_duration_seconds, and ocr.claim span attributes.
	claimOutcomeComplete    = "complete"
	claimOutcomeUnchanged   = "unchanged"
	claimOutcomeGrantDenied = "grant_denied"
	claimOutcomeError       = "error"

	// Closed-set scan dispositions recorded on
	// eshu_dp_ocr_artifacts_scanned_total.
	scanDispositionAccepted         = "accepted"
	scanDispositionSkippedIrregular = "skipped_irregular"
	scanDispositionSkippedOversize  = "skipped_oversize"
	scanDispositionSkippedDuplicate = "skipped_duplicate"
	scanDispositionSkippedOverCap   = "skipped_over_cap"
	scanDispositionUnknown          = "unknown"

	// Closed-set fact kinds recorded on eshu_dp_ocr_facts_emitted_total.
	factKindDocument = "documentation_document"
	factKindSection  = "documentation_section"
	factKindOther    = "other"

	// Closed-set bounded failure reasons emitted on stderr logs, span error
	// descriptions, and bounded process errors. No raw input, URL, path, or
	// OCR text ever appears in a reason code.
	reasonInvalidArgs              = "invalid_args"
	reasonDecodeRequestFailed      = "decode_request_failed"
	reasonUnsupportedProtocol      = "unsupported_protocol"
	reasonTelemetryBootstrapFailed = "telemetry_bootstrap_failed"
	reasonTelemetryInitFailed      = "telemetry_init_failed"
	reasonTelemetryCollectFailed   = "telemetry_collect_failed"
	reasonTelemetryShutdownFailed  = "telemetry_shutdown_failed"
	reasonConfigInvalid            = "config_invalid"
	reasonCollectorDisabled        = "collector_disabled"
	reasonManifestInvalid          = "manifest_invalid"
	reasonGrantDenied              = "grant_denied"
	reasonEngineInitFailed         = "engine_init_failed"
	reasonSourceScanFailed         = "source_scan_failed"
	reasonDrainCanceled            = "drain_canceled"
	reasonDrainDeadlineExceeded    = "drain_deadline_exceeded"
	reasonDrainFailed              = "drain_failed"
	reasonFactProjectionFailed     = "fact_projection_failed"
	reasonResultValidationFailed   = "result_validation_failed"
	reasonResultEncodeFailed       = "result_encode_failed"
	reasonMaxResultBytesExceeded   = "max_result_bytes_exceeded"
	reasonUnknown                  = "unknown"
)

// claimDurationBuckets cover a fast empty/denied claim through a multi-artifact
// OCR drain in seconds. Explicit boundaries replace OTEL default millisecond
// buckets on all seconds histograms.
var claimDurationBuckets = []float64{
	0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120,
}

var silenceOTELOnce sync.Once

// silenceOTELGlobals installs a no-op OTEL error handler and discard logr
// logger once so OpenTelemetry SDK internals never write raw URLs, headers,
// credentials, or paths to stderr.
func silenceOTELGlobals() {
	silenceOTELOnce.Do(func() {
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) {}))
		otel.SetLogger(logr.Discard())
	})
}

// canonicalClaimOutcome enforces the closed allowlist for claim outcome labels
// and span attributes.
func canonicalClaimOutcome(value string) string {
	switch value {
	case claimOutcomeComplete, claimOutcomeUnchanged, claimOutcomeGrantDenied, claimOutcomeError:
		return value
	default:
		return claimOutcomeError
	}
}

// canonicalScanDisposition enforces the closed allowlist for scanned artifact
// disposition labels.
func canonicalScanDisposition(value string) string {
	switch value {
	case scanDispositionAccepted,
		scanDispositionSkippedIrregular,
		scanDispositionSkippedOversize,
		scanDispositionSkippedDuplicate,
		scanDispositionSkippedOverCap:
		return value
	default:
		return scanDispositionUnknown
	}
}

// canonicalFactKind enforces the closed allowlist for emitted fact kind labels.
func canonicalFactKind(value string) string {
	switch value {
	case factKindDocument, factKindSection:
		return value
	default:
		return factKindOther
	}
}

// canonicalFailureReason enforces the closed allowlist for bounded failure
// reasons across stderr logs, span error statuses, and returned errors.
func canonicalFailureReason(value string) string {
	switch value {
	case reasonInvalidArgs,
		reasonDecodeRequestFailed,
		reasonUnsupportedProtocol,
		reasonTelemetryBootstrapFailed,
		reasonTelemetryInitFailed,
		reasonTelemetryCollectFailed,
		reasonTelemetryShutdownFailed,
		reasonConfigInvalid,
		reasonCollectorDisabled,
		reasonManifestInvalid,
		reasonGrantDenied,
		reasonEngineInitFailed,
		reasonSourceScanFailed,
		reasonDrainCanceled,
		reasonDrainDeadlineExceeded,
		reasonDrainFailed,
		reasonFactProjectionFailed,
		reasonResultValidationFailed,
		reasonResultEncodeFailed,
		reasonMaxResultBytesExceeded:
		return value
	default:
		return reasonUnknown
	}
}

// claimInstruments holds the collector-level eshu_dp_ocr_* instruments
// recorded on the --sdk-stdio path alongside tesseract.Instruments.
type claimInstruments struct {
	claimsTotal      metric.Int64Counter
	claimDuration    metric.Float64Histogram
	artifactsScanned metric.Int64Counter
	factsEmitted     metric.Int64Counter
}

// newClaimInstruments registers collector-level eshu_dp_ocr_* instruments on
// meter with explicit histogram boundaries.
func newClaimInstruments(meter metric.Meter) (*claimInstruments, error) {
	if meter == nil {
		return nil, errors.New("claim instruments require a non-nil meter")
	}
	inst := &claimInstruments{}
	var err error
	if inst.claimsTotal, err = meter.Int64Counter(
		"eshu_dp_ocr_claims_total",
		metric.WithDescription("Document-import OCR collector claims by outcome (complete, unchanged, grant_denied, error)"),
		metric.WithUnit("{claim}"),
	); err != nil {
		return nil, fmt.Errorf("register eshu_dp_ocr_claims_total: %w", err)
	}
	if inst.claimDuration, err = meter.Float64Histogram(
		"eshu_dp_ocr_claim_duration_seconds",
		metric.WithDescription("Wall-clock duration of one document-import OCR collector claim by outcome"),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(claimDurationBuckets...),
	); err != nil {
		return nil, fmt.Errorf("register eshu_dp_ocr_claim_duration_seconds: %w", err)
	}
	if inst.artifactsScanned, err = meter.Int64Counter(
		"eshu_dp_ocr_artifacts_scanned_total",
		metric.WithDescription("Artifacts observed while scanning the input directory by disposition"),
		metric.WithUnit("{artifact}"),
	); err != nil {
		return nil, fmt.Errorf("register eshu_dp_ocr_artifacts_scanned_total: %w", err)
	}
	if inst.factsEmitted, err = meter.Int64Counter(
		"eshu_dp_ocr_facts_emitted_total",
		metric.WithDescription("Documentation facts emitted on the SDK wire by fact kind"),
		metric.WithUnit("{fact}"),
	); err != nil {
		return nil, fmt.Errorf("register eshu_dp_ocr_facts_emitted_total: %w", err)
	}
	return inst, nil
}

func (c *claimInstruments) recordClaim(ctx context.Context, outcome string, elapsed time.Duration) {
	if c == nil {
		return
	}
	attr := metric.WithAttributes(attribute.String(telemetrycontract.MetricDimensionOutcome, canonicalClaimOutcome(outcome)))
	if c.claimsTotal != nil {
		c.claimsTotal.Add(ctx, 1, attr)
	}
	if c.claimDuration != nil {
		c.claimDuration.Record(ctx, elapsed.Seconds(), attr)
	}
}

func (c *claimInstruments) recordScan(ctx context.Context, report scanReport) {
	if c == nil || c.artifactsScanned == nil {
		return
	}
	counts := []struct {
		disposition string
		count       int
	}{
		{scanDispositionAccepted, len(report.artifacts)},
		{scanDispositionSkippedIrregular, report.skippedIrregular},
		{scanDispositionSkippedOversize, report.skippedOversize},
		{scanDispositionSkippedDuplicate, report.skippedDuplicate},
		{scanDispositionSkippedOverCap, report.skippedOverCap},
	}
	for _, entry := range counts {
		if entry.count <= 0 {
			continue
		}
		c.artifactsScanned.Add(ctx, int64(entry.count), metric.WithAttributes(
			attribute.String("disposition", canonicalScanDisposition(entry.disposition)),
		))
	}
}

func (c *claimInstruments) recordFacts(ctx context.Context, facts []sdkcollector.Fact) {
	if c == nil || c.factsEmitted == nil || len(facts) == 0 {
		return
	}
	byKind := make(map[string]int64, 2)
	for _, fact := range facts {
		byKind[canonicalFactKind(fact.Kind)]++
	}
	for _, kind := range []string{factKindDocument, factKindSection, factKindOther} {
		if count := byKind[kind]; count > 0 {
			c.factsEmitted.Add(ctx, count, metric.WithAttributes(attribute.String("kind", kind)))
		}
	}
}

// newFallbackLogger constructs a canonical JSON stderr logger for errors that
// occur before sdkotel.BootstrapCollector succeeds (decode, protocol, or
// bootstrap failures).
func newFallbackLogger(writer io.Writer) *slog.Logger {
	if writer == nil {
		writer = io.Discard
	}
	bootstrap, err := telemetrycontract.NewBootstrap(applicationName)
	if err != nil {
		return slog.New(slog.NewJSONHandler(writer, nil))
	}
	return telemetrycontract.NewLoggerWithWriter(bootstrap, "collector", "collector", writer)
}

// boundedSDKStdioError returns a strictly bounded error carrying only a closed
// reason code and, when appropriate, a safe static sentinel (context.Canceled,
// context.DeadlineExceeded, or sdkcollector.ErrUnsupportedProtocol). Raw OS,
// URL, request, or subprocess error strings are never propagated.
func boundedSDKStdioError(reason string, cause error) error {
	code := canonicalFailureReason(reason)
	switch {
	case errors.Is(cause, context.Canceled):
		return fmt.Errorf("sdk-stdio %s: %w", code, context.Canceled)
	case errors.Is(cause, context.DeadlineExceeded):
		return fmt.Errorf("sdk-stdio %s: %w", code, context.DeadlineExceeded)
	case errors.Is(cause, sdkcollector.ErrUnsupportedProtocol):
		return fmt.Errorf("sdk-stdio %s: %w", code, sdkcollector.ErrUnsupportedProtocol)
	default:
		return fmt.Errorf("sdk-stdio %s", code)
	}
}
