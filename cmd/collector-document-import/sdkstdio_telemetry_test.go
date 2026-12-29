// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/runtimecontract/telemetrycontract"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/eshu-hq/eshu-collector-document-import/internal/ocr"
	"github.com/eshu-hq/eshu-collector-document-import/internal/ocr/tesseract"
)

// instrumentedStubExtractor exercises the live Tracer, tesseract.Instruments,
// and Logger injected by serveSDKStdio so tests prove both collector-level
// and OCR-engine-level eshu_dp_ocr_* metrics and ocr.* spans flow end-to-end.
type instrumentedStubExtractor struct {
	base        *stubEngine
	tracer      trace.Tracer
	instruments *tesseract.Instruments
	logger      *slog.Logger
	failErr     error
}

func (e *instrumentedStubExtractor) Extract(ctx context.Context, req ocr.Request) (ocr.Result, error) {
	ctx, span := e.tracer.Start(ctx, telemetrycontract.SpanOCRExtract)
	defer span.End()

	if e.failErr != nil {
		span.SetStatus(codes.Error, string(tesseract.OutcomeExecFailed))
		e.instruments.OCRRecognitions.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", "exec_failed")))
		e.instruments.OCRExtractions.Add(ctx, 1, metric.WithAttributes(attribute.String("status", "failed")))
		return ocr.Result{}, e.failErr
	}

	recCtx, recSpan := e.tracer.Start(ctx, telemetrycontract.SpanOCRRecognize)
	result, err := e.base.Extract(recCtx, req)
	recSpan.End()

	e.instruments.OCRRecognitions.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", "success")))
	e.instruments.OCRRecognitionDuration.Record(ctx, 0.12, metric.WithAttributes(attribute.String("outcome", "success")))
	e.instruments.OCRPeakRSS.Record(ctx, 32<<20)
	e.instruments.OCRExtractions.Add(ctx, 1, metric.WithAttributes(attribute.String("status", "completed")))
	e.instruments.OCRRedactedRegions.Add(ctx, 1)
	if e.logger != nil {
		e.logger.InfoContext(ctx, "stub ocr extraction finished", slog.String("ocr_status", "completed"))
	}
	return result, err
}

func stdioTestRequestWithTrace(t *testing.T, claim sdkcollector.Claim, tc *sdkcollector.TraceContext) []byte {
	t.Helper()
	raw, err := json.Marshal(sdkStdioRequest{
		ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
		Claim:           claim,
		Contract:        sdkcollector.Contract{ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1},
		TraceContext:    tc,
	})
	if err != nil {
		t.Fatalf("marshal test request: %v", err)
	}
	return raw
}

func parseJSONLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	scanner := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	for scanner.Scan() {
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(text), &entry); err != nil {
			t.Fatalf("stderr line is not valid JSON: %v\nline=%q", err, text)
		}
		lines = append(lines, entry)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan stderr: %v", err)
	}
	return lines
}

func TestSDKStdioTelemetryRelayAndTraceParenting(t *testing.T) {
	t.Parallel()

	const wantTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	const parentSpanID = "00f067aa0ba902b7"

	dir := t.TempDir()
	writeArtifact(t, dir, "receipt.png", decodePNG(t))
	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)

	recorder := tracetest.NewSpanRecorder()
	var stdout, stderr bytes.Buffer

	reqBytes := stdioTestRequestWithTrace(t, stdioTestClaim(), &sdkcollector.TraceContext{
		Traceparent: "00-" + wantTraceID + "-" + parentSpanID + "-01",
		Tracestate:  "eshu=active",
	})
	err := serveSDKStdio(context.Background(), bytes.NewReader(reqBytes), &stdout, sdkStdioDeps{
		getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
		manifestPath:      seedTestManifest(t, filepath.Join(work, "manifest.yaml")),
		grantHome:         grantHome,
		stderr:            &stderr,
		disableGlobalOTEL: true,
		spanProcessors:    []sdktrace.SpanProcessor{recorder},
		newExtractor: func(_ Config, tr trace.Tracer, inst *tesseract.Instruments, log *slog.Logger) (extractor, error) {
			if tr == nil || inst == nil || log == nil {
				t.Fatalf("newExtractor received nil telemetry dependency: tracer=%v inst=%v logger=%v", tr != nil, inst != nil, log != nil)
			}
			return &instrumentedStubExtractor{
				base:        stdioTestEngine(),
				tracer:      tr,
				instruments: inst,
				logger:      log,
			}, nil
		},
	})
	if err != nil {
		t.Fatalf("serveSDKStdio: %v", err)
	}

	result := decodeStdioResult(t, &stdout)
	if result.Telemetry == nil {
		t.Fatal("result.Telemetry = nil, want live eshu_dp_ocr_* metrics")
	}

	gotCounters := map[string]bool{}
	for _, c := range result.Telemetry.Counters {
		if !strings.HasPrefix(c.Name, "eshu_dp_ocr_") {
			t.Errorf("counter %q does not match manifest metricsPrefix eshu_dp_ocr_", c.Name)
		}
		gotCounters[c.Name] = true
	}
	for _, want := range []string{
		"eshu_dp_ocr_claims_total",
		"eshu_dp_ocr_artifacts_scanned_total",
		"eshu_dp_ocr_facts_emitted_total",
		"eshu_dp_ocr_recognitions_total",
		"eshu_dp_ocr_extractions_total",
		"eshu_dp_ocr_redacted_regions_total",
	} {
		if !gotCounters[want] {
			t.Errorf("missing counter %q in Result.Telemetry; got %v", want, gotCounters)
		}
	}

	gotHistograms := map[string][]float64{}
	for _, h := range result.Telemetry.Histograms {
		if !strings.HasPrefix(h.Name, "eshu_dp_ocr_") {
			t.Errorf("histogram %q does not match manifest metricsPrefix eshu_dp_ocr_", h.Name)
		}
		gotHistograms[h.Name] = h.Bounds
	}
	if !slices.Equal(gotHistograms["eshu_dp_ocr_claim_duration_seconds"], claimDurationBuckets) {
		t.Fatalf("claim duration buckets = %v, want explicit %v", gotHistograms["eshu_dp_ocr_claim_duration_seconds"], claimDurationBuckets)
	}
	if len(gotHistograms["eshu_dp_ocr_recognition_duration_seconds"]) == 0 || gotHistograms["eshu_dp_ocr_recognition_duration_seconds"][0] != 0.05 {
		t.Fatalf("recognition duration buckets = %v, want explicit seconds buckets", gotHistograms["eshu_dp_ocr_recognition_duration_seconds"])
	}
	if len(gotHistograms["eshu_dp_ocr_engine_peak_rss_bytes"]) == 0 || gotHistograms["eshu_dp_ocr_engine_peak_rss_bytes"][0] != float64(16<<20) {
		t.Fatalf("peak RSS buckets = %v, want explicit bytes buckets", gotHistograms["eshu_dp_ocr_engine_peak_rss_bytes"])
	}

	ended := recorder.Ended()
	byName := map[string]sdktrace.ReadOnlySpan{}
	for _, sp := range ended {
		byName[sp.Name()] = sp
		if sp.SpanContext().TraceID().String() != wantTraceID {
			t.Errorf("span %q trace_id = %s, want %s", sp.Name(), sp.SpanContext().TraceID(), wantTraceID)
		}
	}
	for _, want := range []string{spanOCRClaim, spanOCRScan, telemetrycontract.SpanOCRExtract, telemetrycontract.SpanOCRRecognize} {
		if _, ok := byName[want]; !ok {
			t.Fatalf("missing ended span %q; got %v", want, byName)
		}
	}
	claimSpan := byName[spanOCRClaim]
	if claimSpan.Parent().SpanID().String() != parentSpanID {
		t.Fatalf("ocr.claim parent span_id = %s, want %s", claimSpan.Parent().SpanID(), parentSpanID)
	}
	if byName[spanOCRScan].Parent().SpanID() != claimSpan.SpanContext().SpanID() {
		t.Fatalf("ocr.scan parent = %s, want ocr.claim %s", byName[spanOCRScan].Parent().SpanID(), claimSpan.SpanContext().SpanID())
	}

	logLines := parseJSONLogLines(t, &stderr)
	if len(logLines) == 0 {
		t.Fatal("expected canonical JSON log lines on stderr")
	}
	foundTraceLog := false
	for _, entry := range logLines {
		if entry["trace_id"] == wantTraceID {
			foundTraceLog = true
		}
		if entry["service_name"] != applicationName {
			t.Errorf("log entry service_name = %v, want %q", entry["service_name"], applicationName)
		}
	}
	if !foundTraceLog {
		t.Fatalf("no stderr JSON log line carried trace_id %q: %s", wantTraceID, stderr.String())
	}
}

func TestSDKStdioTraceContextEnvFallback(t *testing.T) {
	const wantTraceID = "11111111111111111111111111111111"
	const parentSpanID = "2222222222222222"
	t.Setenv("TRACEPARENT", "00-"+wantTraceID+"-"+parentSpanID+"-01")
	t.Setenv("TRACESTATE", "vendor=env")

	dir := t.TempDir()
	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)
	recorder := tracetest.NewSpanRecorder()
	var stdout, stderr bytes.Buffer

	err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
		getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
		manifestPath:      seedTestManifest(t, filepath.Join(work, "manifest.yaml")),
		grantHome:         grantHome,
		newExtractor:      stdioStubFactory(stdioTestEngine()),
		stderr:            &stderr,
		disableGlobalOTEL: true,
		spanProcessors:    []sdktrace.SpanProcessor{recorder},
	})
	if err != nil {
		t.Fatalf("serveSDKStdio env fallback: %v", err)
	}
	foundClaim := false
	for _, sp := range recorder.Ended() {
		if sp.Name() == spanOCRClaim {
			foundClaim = true
			if sp.SpanContext().TraceID().String() != wantTraceID || sp.Parent().SpanID().String() != parentSpanID {
				t.Fatalf("ocr.claim span context = trace:%s parent:%s, want trace:%s parent:%s",
					sp.SpanContext().TraceID(), sp.Parent().SpanID(), wantTraceID, parentSpanID)
			}
		}
	}
	if !foundClaim {
		t.Fatal("missing ocr.claim span after shutdown")
	}
}

func TestSDKStdioPostTelemetryMaxResultBytesDropsTelemetry(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeArtifact(t, dir, "receipt.png", decodePNG(t))
	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)
	manifest := seedTestManifest(t, filepath.Join(work, "manifest.yaml"))

	var baseOut bytes.Buffer
	if err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &baseOut, sdkStdioDeps{
		getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
		manifestPath:      manifest,
		grantHome:         grantHome,
		newExtractor:      stdioStubFactory(stdioTestEngine()),
		disableGlobalOTEL: true,
	}); err != nil {
		t.Fatalf("baseline serveSDKStdio: %v", err)
	}
	baseRes := decodeStdioResult(t, &baseOut)
	if baseRes.Telemetry == nil || len(baseRes.Facts) == 0 {
		t.Fatalf("baseline must carry both facts (%d) and telemetry (%v)", len(baseRes.Facts), baseRes.Telemetry != nil)
	}
	withTelemetryBytes := int64(baseOut.Len())
	noTelRes := baseRes
	noTelRes.Telemetry = nil
	var noTelBuf bytes.Buffer
	enc := json.NewEncoder(&noTelBuf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(noTelRes); err != nil {
		t.Fatalf("encode without telemetry: %v", err)
	}
	withoutTelemetryBytes := int64(noTelBuf.Len())
	if withTelemetryBytes <= withoutTelemetryBytes {
		t.Fatalf("expected telemetry to increase result bytes: with=%d without=%d", withTelemetryBytes, withoutTelemetryBytes)
	}

	tightCap := withoutTelemetryBytes + (withTelemetryBytes-withoutTelemetryBytes)/2
	var cappedOut, cappedErr bytes.Buffer
	if err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &cappedOut, sdkStdioDeps{
		getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
		manifestPath:      manifest,
		grantHome:         grantHome,
		newExtractor:      stdioStubFactory(stdioTestEngine()),
		stderr:            &cappedErr,
		maxResultBytes:    tightCap,
		disableGlobalOTEL: true,
	}); err != nil {
		t.Fatalf("serveSDKStdio under tight cap: %v", err)
	}
	if int64(cappedOut.Len()) > tightCap {
		t.Fatalf("encoded stdout = %d bytes, exceeds cap %d", cappedOut.Len(), tightCap)
	}
	cappedRes := decodeStdioResult(t, &cappedOut)
	if cappedRes.Telemetry != nil {
		t.Fatalf("expected Result.Telemetry to be dropped under cap %d, still present", tightCap)
	}
	if len(cappedRes.Facts) != len(baseRes.Facts) {
		t.Fatalf("facts survived = %d, want %d", len(cappedRes.Facts), len(baseRes.Facts))
	}
	foundWarn := false
	for _, entry := range parseJSONLogLines(t, &cappedErr) {
		if entry["severity_text"] == "WARN" && entry["reason"] == reasonMaxResultBytesExceeded {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected canonical WARN log with reason %q on stderr: %s", reasonMaxResultBytesExceeded, cappedErr.String())
	}

	var tinyOut, tinyErr bytes.Buffer
	if err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &tinyOut, sdkStdioDeps{
		getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
		manifestPath:      manifest,
		grantHome:         grantHome,
		newExtractor:      stdioStubFactory(stdioTestEngine()),
		stderr:            &tinyErr,
		maxResultBytes:    64,
		disableGlobalOTEL: true,
	}); err == nil {
		t.Fatal("expected failure when facts alone exceed maxResultBytes")
	}
}

func TestSDKStdioCancelSafeCollectAndShutdown(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeArtifact(t, dir, "receipt.png", decodePNG(t))
	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)
	manifest := seedTestManifest(t, filepath.Join(work, "manifest.yaml"))

	t.Run("canceled_ctx_still_relays_telemetry_and_flushes_spans", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer

		// Grant-denied ack runs CollectTelemetry and Shutdown on an already-canceled
		// caller context, proving context.WithoutCancel keeps both telemetry
		// snapshotting and span flushing intact.
		err := serveSDKStdio(ctx, bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
			manifestPath:      manifest,
			grantHome:         t.TempDir(),
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
			spanProcessors:    []sdktrace.SpanProcessor{recorder},
		})
		if err != nil {
			t.Fatalf("serveSDKStdio grant denial under canceled ctx: %v", err)
		}
		res := decodeStdioResult(t, &stdout)
		if res.State != sdkcollector.ResultTerminal {
			t.Fatalf("result state = %q, want terminal", res.State)
		}
		if res.Telemetry == nil || len(res.Telemetry.Counters) == 0 {
			t.Fatalf("expected non-nil Result.Telemetry under canceled ctx, got %+v", res.Telemetry)
		}
		if len(recorder.Ended()) == 0 {
			t.Fatal("expected spans flushed by Shutdown(WithoutCancel)")
		}
	})

	t.Run("canceled_during_drain_records_error_span_and_flushes", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer

		err := serveSDKStdio(ctx, bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, dir)[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
			spanProcessors:    []sdktrace.SpanProcessor{recorder},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		foundErrSpan := false
		for _, sp := range recorder.Ended() {
			if sp.Name() == spanOCRClaim && sp.Status().Code == codes.Error && sp.Status().Description == reasonDrainCanceled {
				foundErrSpan = true
			}
		}
		if !foundErrSpan {
			t.Fatalf("expected ocr.claim span with codes.Error/%s, got %d spans", reasonDrainCanceled, len(recorder.Ended()))
		}
	})
}
