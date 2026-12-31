// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/conformance"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	"github.com/eshu-hq/eshu-sdk/factschema/fixturepack"
)

func isLowerHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func TestProducerFixtureSafetyGuardsSeeded(t *testing.T) {
	t.Parallel()

	resultWithPayload := func(payload map[string]any) sdkcollector.Result {
		claim := conformanceClaim()
		return sdkcollector.Result{
			ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
			State:           sdkcollector.ResultComplete,
			Claim:           claim,
			Generation: sdkcollector.Generation{
				ID:         claim.GenerationID,
				ObservedAt: time.Date(2026, 6, 9, 15, 0, 0, 0, time.UTC),
			},
			Facts: []sdkcollector.Fact{{
				Kind:          docfacts.DocumentFactKind,
				SchemaVersion: "1.0.0",
				StableKey:     "doc-1",
				SourceRef:     sdkcollector.SourceRef{URI: "document://runbook.pdf", RecordID: "doc-1"},
				Payload:       payload,
			}},
		}
	}

	opts := conformance.ProducerFixtureOptions{
		EnforcePlaceholderHosts: true,
	}

	t.Run("accepts clean document with claim fencing_token and placeholder URLs", func(t *testing.T) {
		t.Parallel()
		res := resultWithPayload(map[string]any{
			"source_url": "https://docs.example.test/runbook.pdf",
			"note":       "Authorization: Bearer [redacted], Bearer ***, Bearer redacted:hmac-sha256:abc",
		})
		if _, err := conformance.RecordProducerFixture(res, opts); err != nil {
			t.Fatalf("RecordProducerFixture(clean) error = %v, want nil", err)
		}
	})

	rejectCases := []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{
			name:    "sensitive key outside claim fencing_token",
			payload: map[string]any{"api_key": "abc"},
			want:    "share-safety",
		},
		{
			name:    "PEM private key",
			payload: map[string]any{"note": "-----BEGIN RSA PRIVATE KEY-----\nabc"},
			want:    "PEM private key",
		},
		{
			name:    "AWS access key",
			payload: map[string]any{"note": "AKIAIOSFODNN7EXAMPLE"},
			want:    "AWS access key",
		},
		{
			name:    "GitHub token",
			payload: map[string]any{"note": "ghp_123456789012345678901234567890123456"},
			want:    "GitHub token",
		},
		{
			name:    "GitLab token",
			payload: map[string]any{"note": "glpat-abcdefghijklmnopqrstuv"},
			want:    "GitLab token",
		},
		{
			name:    "non-redacted Bearer token",
			payload: map[string]any{"note": "Authorization: Bearer super-secret-value"},
			want:    "Bearer",
		},
		{
			name:    "credential URL with user and password",
			payload: map[string]any{"url": "https://user:pass@docs.example.test/a"},
			want:    "credential-bearing URL",
		},
		{
			name:    "credential URL with userinfo only",
			payload: map[string]any{"url": "https://token@docs.example.test/a"},
			want:    "credential-bearing URL",
		},
		{
			name:    "IPv4 loopback URL",
			payload: map[string]any{"url": "http://127.0.0.1:8080/doc"},
			want:    "loopback",
		},
		{
			name:    "IPv6 loopback URL",
			payload: map[string]any{"url": "http://[::1]:8080/doc"},
			want:    "loopback",
		},
		{
			name:    "IPv4-mapped IPv6 loopback URL",
			payload: map[string]any{"url": "http://[::ffff:127.0.0.1]:8080/doc"},
			want:    "loopback",
		},
		{
			name:    "localhost URL",
			payload: map[string]any{"url": "http://localhost:9000/doc"},
			want:    "loopback",
		},
		{
			name:    "non-placeholder HTTP host",
			payload: map[string]any{"url": "https://internal.corp/doc"},
			want:    "host",
		},
	}

	for _, tc := range rejectCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := conformance.RecordProducerFixture(resultWithPayload(tc.payload), opts)
			if err == nil {
				t.Fatalf("RecordProducerFixture(%s) = nil, want error containing %q", tc.name, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestProducerFixtureVerifierGuardsSeeded(t *testing.T) {
	t.Parallel()

	validDocPayload, ok := fixturepack.ValidPayload(docfacts.DocumentFactKind)
	if !ok {
		t.Fatalf("fixturepack missing valid payload for %s", docfacts.DocumentFactKind)
	}
	schemas := map[string]json.RawMessage{}
	rawSchema, ok := fixturepack.SchemaFor(docfacts.DocumentFactKind)
	if !ok {
		t.Fatalf("fixturepack missing schema for %s", docfacts.DocumentFactKind)
	}
	schemas[docfacts.DocumentFactKind] = rawSchema

	baseResult := func(title string) sdkcollector.Result {
		payload := make(map[string]any, len(validDocPayload))
		for k, v := range validDocPayload {
			payload[k] = v
		}
		payload["title"] = title
		claim := conformanceClaim()
		return sdkcollector.Result{
			ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
			State:           sdkcollector.ResultComplete,
			Claim:           claim,
			Generation: sdkcollector.Generation{
				ID:         claim.GenerationID,
				ObservedAt: time.Date(2026, 6, 9, 15, 0, 0, 0, time.UTC),
			},
			Facts: []sdkcollector.Fact{{
				Kind:          docfacts.DocumentFactKind,
				SchemaVersion: "1.0.0",
				StableKey:     "doc-1",
				SourceRef:     sdkcollector.SourceRef{URI: "document://runbook.pdf", RecordID: "doc-1"},
				Payload:       payload,
			}},
		}
	}

	t.Run("rejects non-deterministic Collect output", func(t *testing.T) {
		t.Parallel()
		calls := 0
		_, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: conformance.ProducerFixtureOptions{
				PayloadSchemas: schemas,
			},
			Collect: func() (sdkcollector.Result, error) {
				calls++
				if calls == 1 {
					return baseResult("run-one"), nil
				}
				return baseResult("run-two"), nil
			},
		})
		if err == nil || !strings.Contains(err.Error(), "non-deterministic") {
			t.Fatalf("err = %v, want non-deterministic error", err)
		}
	})

	t.Run("rejects committed JSON drift and SHA-256 mismatch", func(t *testing.T) {
		t.Parallel()
		collect := func() (sdkcollector.Result, error) { return baseResult("stable"), nil }
		artifact, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: conformance.ProducerFixtureOptions{
				PayloadSchemas: schemas,
			},
			Collect: collect,
		})
		if err != nil {
			t.Fatalf("baseline VerifyProducerFixture: %v", err)
		}
		if _, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: conformance.ProducerFixtureOptions{
				PayloadSchemas: schemas,
			},
			Collect:       collect,
			CommittedJSON: []byte("{}\n"),
		}); err == nil || !strings.Contains(err.Error(), "differs from committed") {
			t.Fatalf("committed JSON drift err = %v, want diff error", err)
		}
		if _, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: conformance.ProducerFixtureOptions{
				PayloadSchemas: schemas,
			},
			Collect:         collect,
			CommittedJSON:   artifact.CanonicalJSON,
			CommittedSHA256: strings.Repeat("0", 64),
		}); err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("sha256 mismatch err = %v, want sha256 error", err)
		}
	})

	t.Run("rejects unschematized fact kind", func(t *testing.T) {
		t.Parallel()
		res := baseResult("stable")
		res.Facts[0].Kind = "dev.example.unschematized"
		if _, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
			ProducerFixtureOptions: conformance.ProducerFixtureOptions{
				PayloadSchemas: schemas,
			},
			Collect: func() (sdkcollector.Result, error) { return res, nil },
		}); err == nil || !strings.Contains(err.Error(), "unschematized") {
			t.Fatalf("unschematized err = %v, want missing schema error", err)
		}
	})

	t.Run("isLowerHex64 rejects empty and malformed digests", func(t *testing.T) {
		t.Parallel()
		if isLowerHex64("") || isLowerHex64("abc") || isLowerHex64(strings.Repeat("A", 64)) || isLowerHex64(strings.Repeat("z", 64)) {
			t.Fatal("isLowerHex64 accepted invalid digest")
		}
		if !isLowerHex64(strings.Repeat("a0", 32)) {
			t.Fatal("isLowerHex64 rejected valid 64-char lowercase hex digest")
		}
	})
}
