// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestSDKStdioFailureSpansSetCodesError(t *testing.T) {
	t.Parallel()

	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)
	manifest := seedTestManifest(t, filepath.Join(work, "manifest.yaml"))

	t.Run("missing_artifact_dir", func(t *testing.T) {
		t.Parallel()
		missing := filepath.Join(t.TempDir(), "missing-dir")
		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, missing)[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
			spanProcessors:    []sdktrace.SpanProcessor{recorder},
		})
		if err == nil {
			t.Fatal("expected error for missing artifact dir")
		}
		var sawScanErr, sawClaimErr bool
		for _, sp := range recorder.Ended() {
			if sp.Name() == spanOCRScan && sp.Status().Code == codes.Error {
				sawScanErr = true
			}
			if sp.Name() == spanOCRClaim && sp.Status().Code == codes.Error {
				sawClaimErr = true
			}
		}
		if !sawScanErr || !sawClaimErr {
			t.Fatalf("expected codes.Error on both ocr.scan (%v) and ocr.claim (%v)", sawScanErr, sawClaimErr)
		}
	})

	t.Run("grant_denied_sets_error_span_and_relays_telemetry", func(t *testing.T) {
		t.Parallel()
		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, t.TempDir())[key] },
			manifestPath:      manifest,
			grantHome:         t.TempDir(),
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
			spanProcessors:    []sdktrace.SpanProcessor{recorder},
		})
		if err != nil {
			t.Fatalf("grant denied should ack terminal, got %v", err)
		}
		res := decodeStdioResult(t, &stdout)
		if res.State != sdkcollector.ResultTerminal || res.Telemetry == nil {
			t.Fatalf("denied result state=%q telemetry=%v", res.State, res.Telemetry)
		}
		sawClaimErr := false
		for _, sp := range recorder.Ended() {
			if sp.Name() == spanOCRClaim && sp.Status().Code == codes.Error && sp.Status().Description == reasonGrantDenied {
				sawClaimErr = true
			}
		}
		if !sawClaimErr {
			t.Fatal("expected ocr.claim span with codes.Error/grant_denied")
		}
	})
}

func TestSDKStdioCanariesNeverEchoOnStderrOrStdout(t *testing.T) {
	work := t.TempDir()
	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)
	manifest := seedTestManifest(t, filepath.Join(work, "manifest.yaml"))

	t.Run("hostile_protocol_version", func(t *testing.T) {
		const canary = "CANARY-HOSTILE-PROTO-9f3a"
		raw, err := json.Marshal(sdkStdioRequest{
			ProtocolVersion: canary,
			Claim:           stdioTestClaim(),
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var stdout, stderr bytes.Buffer
		runErr := serveSDKStdio(context.Background(), bytes.NewReader(raw), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, t.TempDir())[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
		})
		if !errors.Is(runErr, sdkcollector.ErrUnsupportedProtocol) {
			t.Fatalf("err = %v, want ErrUnsupportedProtocol", runErr)
		}
		for label, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String(), "error": runErr.Error()} {
			if strings.Contains(text, canary) {
				t.Fatalf("%s leaked hostile protocol_version canary %q: %q", label, canary, text)
			}
		}
		parseJSONLogLines(t, &stderr)
	})

	t.Run("secret_otlp_endpoint_userinfo_malformed", func(t *testing.T) {
		const secret = "CANARY_OTLP_SECRET_77"
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://ops:"+secret+"@:badport")
		var stdout, stderr bytes.Buffer
		runErr := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, t.TempDir())[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
		})
		if runErr == nil {
			t.Fatal("expected telemetry bootstrap failure for malformed OTLP endpoint")
		}
		for label, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String(), "error": runErr.Error()} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s leaked OTLP userinfo secret %q: %q", label, secret, text)
			}
		}
		parseJSONLogLines(t, &stderr)
	})

	t.Run("secret_otlp_endpoint_userinfo_unreachable", func(t *testing.T) {
		const secret = "CANARY_OTLP_SECRET_88"
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://ops:"+secret+"@127.0.0.1:1")
		var stdout, stderr bytes.Buffer
		runErr := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, t.TempDir())[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
		})
		if runErr != nil {
			t.Fatalf("unreachable OTLP endpoint should remain non-fatal, got %v", runErr)
		}
		for label, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String()} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s leaked OTLP userinfo secret %q: %q", label, secret, text)
			}
		}
		parseJSONLogLines(t, &stderr)
	})

	t.Run("raw_file_path_canaries_never_appear", func(t *testing.T) {
		const pathCanary = "CANARY_SECRET_DIR_44"
		existingDir := filepath.Join(t.TempDir(), pathCanary)
		if err := os.MkdirAll(existingDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		writeArtifact(t, existingDir, "receipt.png", decodePNG(t))

		recorder := tracetest.NewSpanRecorder()
		var stdout, stderr bytes.Buffer
		if err := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, existingDir)[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
			spanProcessors:    []sdktrace.SpanProcessor{recorder},
		}); err != nil {
			t.Fatalf("happy path with canary dir: %v", err)
		}
		if strings.Contains(stderr.String(), pathCanary) || strings.Contains(stdout.String(), pathCanary) {
			t.Fatalf("happy path leaked path canary %q (stderr=%q)", pathCanary, stderr.String())
		}
		for _, sp := range recorder.Ended() {
			for _, attr := range sp.Attributes() {
				if strings.Contains(attr.Value.String(), pathCanary) {
					t.Fatalf("span %q attr %q leaked path canary", sp.Name(), attr.Key)
				}
			}
		}

		missingDir := filepath.Join(t.TempDir(), pathCanary, "missing")
		stdout.Reset()
		stderr.Reset()
		runErr := serveSDKStdio(context.Background(), bytes.NewReader(stdioTestRequest(t, stdioTestClaim())), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return stdioTestEnv(t, missingDir)[key] },
			manifestPath:      manifest,
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(stdioTestEngine()),
			stderr:            &stderr,
			disableGlobalOTEL: true,
		})
		if runErr == nil {
			t.Fatal("expected error for missing canary dir")
		}
		for label, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String(), "error": runErr.Error()} {
			if strings.Contains(text, pathCanary) {
				t.Fatalf("%s leaked missing-dir path canary %q: %q", label, pathCanary, text)
			}
		}
		parseJSONLogLines(t, &stderr)
	})

	t.Run("unexpected_cli_arg_canary", func(t *testing.T) {
		const argCanary = "CANARY_CLI_ARG_55"
		var stdout, stderr bytes.Buffer
		runErr := runSDKStdioCommand(context.Background(), []string{"--sdk-stdio", "--secret=" + argCanary}, strings.NewReader(""), &stdout, &stderr)
		if runErr == nil {
			t.Fatal("expected error for unexpected CLI arg")
		}
		for label, text := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String(), "error": runErr.Error()} {
			if strings.Contains(text, argCanary) {
				t.Fatalf("%s leaked CLI arg canary %q: %q", label, argCanary, text)
			}
		}
		parseJSONLogLines(t, &stderr)
	})
}

func TestClosedSetAllowlists(t *testing.T) {
	t.Parallel()

	if got := canonicalClaimOutcome("/secret/path"); got != claimOutcomeError {
		t.Fatalf("canonicalClaimOutcome = %q, want %q", got, claimOutcomeError)
	}
	if got := canonicalScanDisposition("https://user:pass@host"); got != scanDispositionUnknown {
		t.Fatalf("canonicalScanDisposition = %q, want %q", got, scanDispositionUnknown)
	}
	if got := canonicalFactKind("unbounded_kind"); got != factKindOther {
		t.Fatalf("canonicalFactKind = %q, want %q", got, factKindOther)
	}
	if got := canonicalFailureReason("raw error /etc/shadow"); got != reasonUnknown {
		t.Fatalf("canonicalFailureReason = %q, want %q", got, reasonUnknown)
	}
}
