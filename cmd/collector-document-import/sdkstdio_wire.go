// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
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
	sdkotel "github.com/eshu-hq/eshu-sdk/otel"
	"gopkg.in/yaml.v3"

	collectordocumentimport "github.com/eshu-hq/eshu-collector-document-import"
	"github.com/eshu-hq/eshu-collector-document-import/internal/componentgrant"
)

var (
	errMaxResultBytesExceeded = errors.New("max result bytes exceeded")
	errDenialValidationFailed = errors.New("denial validation failed")
)

// collectSDKStdioTelemetry snapshots in-process ManualReader metrics using a
// cancel-safe context. Collection errors are logged with a bounded reason code
// and never fail the claim.
func collectSDKStdioTelemetry(ctx context.Context, rt *sdkotel.CollectorRuntime) *sdkcollector.Telemetry {
	collectCtx := context.WithoutCancel(ctx)
	tel, err := rt.CollectTelemetry(collectCtx)
	if err != nil {
		rt.Logger.WarnContext(collectCtx, "collector telemetry snapshot failed",
			slog.String("reason", reasonTelemetryCollectFailed),
		)
		return nil
	}
	return tel
}

func denyReason(err error) string {
	switch {
	case errors.Is(err, errMaxResultBytesExceeded):
		return reasonMaxResultBytesExceeded
	case errors.Is(err, errDenialValidationFailed):
		return reasonResultValidationFailed
	default:
		return reasonResultEncodeFailed
	}
}

// denySDKStdio acks a deterministic grant denial as a terminal result with
// zero facts. Only the bounded failure class is logged and emitted on the wire,
// so no grant material or payload ever reaches stdout or stderr.
func denySDKStdio(
	ctx context.Context,
	stdout io.Writer,
	validator sdkcollector.Validator,
	claim sdkcollector.Claim,
	telemetry *sdkcollector.Telemetry,
	maxResultBytes int64,
	logger *slog.Logger,
) error {
	if logger != nil {
		logger.WarnContext(ctx, "sdk-stdio grant denied", slog.String("reason", reasonGrantDenied))
	}
	result := sdkcollector.Result{
		ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
		State:           sdkcollector.ResultTerminal,
		Claim:           claim,
		Generation: sdkcollector.Generation{
			ID:         claim.GenerationID,
			ObservedAt: time.Now().UTC(),
		},
		Statuses:  []sdkcollector.Status{{Class: sdkcollector.StatusFailure, FailureClass: grantDeniedFailureClass}},
		Telemetry: telemetry,
	}
	if _, err := validator.ValidateResult(result); err != nil {
		return errDenialValidationFailed
	}
	return encodeSDKStdioResult(ctx, stdout, result, maxResultBytes, logger)
}

// decodeSDKStdioRequest reads one bounded host request. A second JSON value
// fails closed: the host sends exactly one request per invocation.
func decodeSDKStdioRequest(stdin io.Reader) (sdkStdioRequest, error) {
	raw, err := io.ReadAll(io.LimitReader(stdin, sdkStdioMaxRequestBytes+1))
	if err != nil {
		return sdkStdioRequest{}, fmt.Errorf("sdk-stdio reads the host request: %w", err)
	}
	if len(raw) > sdkStdioMaxRequestBytes {
		return sdkStdioRequest{}, fmt.Errorf("sdk-stdio host request exceeds %d bytes", sdkStdioMaxRequestBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var request sdkStdioRequest
	if err := decoder.Decode(&request); err != nil {
		return sdkStdioRequest{}, fmt.Errorf("sdk-stdio decodes the host request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return sdkStdioRequest{}, fmt.Errorf("sdk-stdio host request carries a trailing JSON value")
		}
		return sdkStdioRequest{}, fmt.Errorf("sdk-stdio decodes the host request trailer: %w", err)
	}
	return request, nil
}

// loadSDKStdioManifest reads the component manifest without grant context:
// grant admission runs separately so a denial acks terminal instead of
// failing the process. An empty path serves the embedded manifest, which is
// the production claim path: the claim runs from the seeded payload without
// a /manifest.yaml file beside it. A set path reads a fixture manifest for
// tests.
func loadSDKStdioManifest(path string) (componentgrant.Manifest, error) {
	if strings.TrimSpace(path) == "" {
		var manifest componentgrant.Manifest
		if err := yaml.Unmarshal(collectordocumentimport.EmbeddedManifest, &manifest); err != nil {
			return componentgrant.Manifest{}, fmt.Errorf("sdk-stdio decodes the embedded manifest: %w", err)
		}
		return manifest, nil
	}
	// #nosec G304 -- path is a test fixture manifest, never operator free-form input.
	raw, err := os.ReadFile(path)
	if err != nil {
		return componentgrant.Manifest{}, fmt.Errorf("sdk-stdio reads the manifest: %w", err)
	}
	var manifest componentgrant.Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		return componentgrant.Manifest{}, fmt.Errorf("sdk-stdio decodes the manifest: %w", err)
	}
	return manifest, nil
}

// sdkContractForManifest builds the SDK validation contract from the
// installed manifest, mirroring the host's admission contract: the protocol
// the manifest declares and exactly the fact families it emits.
func sdkContractForManifest(manifest componentgrant.Manifest) (sdkcollector.Contract, error) {
	contract := sdkcollector.Contract{
		ProtocolVersion: manifest.Spec.Runtime.SDKProtocol,
		Facts:           make([]sdkcollector.FactDeclaration, 0, len(manifest.Spec.EmittedFacts)),
	}
	for _, family := range manifest.Spec.EmittedFacts {
		declaration := sdkcollector.FactDeclaration{
			Kind:             family.Kind,
			SchemaVersions:   append([]string(nil), family.SchemaVersions...),
			SourceConfidence: make([]sdkcollector.SourceConfidence, 0, len(family.SourceConfidence)),
		}
		for _, confidence := range family.SourceConfidence {
			declaration.SourceConfidence = append(declaration.SourceConfidence, sdkcollector.SourceConfidence(confidence))
		}
		contract.Facts = append(contract.Facts, declaration)
	}
	if len(contract.Facts) == 0 {
		return sdkcollector.Contract{}, fmt.Errorf("sdk-stdio manifest declares no emitted fact families")
	}
	return contract, nil
}

// liveProducerGrants reads the activation's producer grants from the
// component registry home. An empty home or an unreadable set yields no
// grants, which denies core-owned emission fail-closed exactly like the
// host's emission recheck.
func liveProducerGrants(home string) []componentgrant.ProducerGrant {
	return componentgrant.ReadGrants(home)
}

// encodeSDKStdioResult stages one indented JSON SDK result, enforces
// maxResultBytes after Result.Telemetry is attached (dropping Telemetry first
// so facts survive if telemetry pushes the response past the ceiling), and
// writes the bounded JSON document to stdout.
func encodeSDKStdioResult(
	ctx context.Context,
	stdout io.Writer,
	result sdkcollector.Result,
	maxResultBytes int64,
	logger *slog.Logger,
) error {
	stage := func(res sdkcollector.Result) ([]byte, error) {
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(res); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	encoded, err := stage(result)
	if err != nil {
		return err
	}
	if maxResultBytes > 0 && int64(len(encoded)) > maxResultBytes && result.Telemetry != nil {
		if logger != nil {
			logger.WarnContext(ctx, "dropping result telemetry to stay within max_result_bytes",
				slog.String("reason", reasonMaxResultBytesExceeded),
				slog.Int("encoded_bytes", len(encoded)),
				slog.Int64("max_result_bytes", maxResultBytes),
			)
		}
		result.Telemetry = nil
		encoded, err = stage(result)
		if err != nil {
			return err
		}
	}
	if maxResultBytes > 0 && int64(len(encoded)) > maxResultBytes {
		return errMaxResultBytesExceeded
	}
	n, err := stdout.Write(encoded)
	if err != nil {
		return err
	}
	if n != len(encoded) {
		return io.ErrShortWrite
	}
	return nil
}
