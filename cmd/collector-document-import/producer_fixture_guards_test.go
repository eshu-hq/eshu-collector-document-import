// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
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

	t.Run("accepts clean document with claim fencing_token and placeholder URLs", func(t *testing.T) {
		t.Parallel()
		doc := map[string]any{
			"claim": map[string]any{
				"fencing_token": "fence-1",
			},
			"facts": []any{
				map[string]any{
					"kind": docfacts.DocumentFactKind,
					"payload": map[string]any{
						"source_url": "https://docs.example.test/runbook.pdf",
						"note":       "Authorization: Bearer [redacted], Bearer ***, Bearer redacted:hmac-sha256:abc",
					},
				},
			},
		}
		if err := validateProducerShareSafety(doc, true); err != nil {
			t.Fatalf("validateProducerShareSafety(clean) error = %v, want nil", err)
		}
	})

	rejectCases := []struct {
		name string
		doc  map[string]any
		want string
	}{
		{
			name: "sensitive key outside claim fencing_token",
			doc:  map[string]any{"facts": []any{map[string]any{"payload": map[string]any{"api_key": "abc"}}}},
			want: "share-safety check failed",
		},
		{
			name: "PEM private key",
			doc:  map[string]any{"note": "-----BEGIN RSA PRIVATE KEY-----\nabc"},
			want: "PEM private key",
		},
		{
			name: "AWS access key",
			doc:  map[string]any{"note": "AKIAIOSFODNN7EXAMPLE"},
			want: "AWS access key",
		},
		{
			name: "GitHub token",
			doc:  map[string]any{"note": "ghp_123456789012345678901234567890123456"},
			want: "GitHub token",
		},
		{
			name: "GitLab token",
			doc:  map[string]any{"note": "glpat-abcdefghijklmnopqrstuv"},
			want: "GitLab token",
		},
		{
			name: "non-redacted Bearer token",
			doc:  map[string]any{"note": "Authorization: Bearer super-secret-value"},
			want: "non-redacted Bearer token",
		},
		{
			name: "credential URL with user and password",
			doc:  map[string]any{"url": "https://user:pass@docs.example.test/a"},
			want: "credential-bearing URL",
		},
		{
			name: "credential URL with userinfo only",
			doc:  map[string]any{"url": "https://token@docs.example.test/a"},
			want: "credential-bearing URL",
		},
		{
			name: "IPv4 loopback URL",
			doc:  map[string]any{"url": "http://127.0.0.1:8080/doc"},
			want: "loopback or unspecified",
		},
		{
			name: "IPv6 loopback URL",
			doc:  map[string]any{"url": "http://[::1]:8080/doc"},
			want: "loopback or unspecified",
		},
		{
			name: "IPv4-mapped IPv6 loopback URL",
			doc:  map[string]any{"url": "http://[::ffff:127.0.0.1]:8080/doc"},
			want: "loopback or unspecified",
		},
		{
			name: "localhost URL",
			doc:  map[string]any{"url": "http://localhost:9000/doc"},
			want: "loopback or unspecified",
		},
		{
			name: "non-placeholder HTTP host",
			doc:  map[string]any{"url": "https://internal.corp/doc"},
			want: "disallowed URL host",
		},
	}

	for _, tc := range rejectCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateProducerShareSafety(tc.doc, true)
			if err == nil {
				t.Fatalf("validateProducerShareSafety(%s) = nil, want error containing %q", tc.name, tc.want)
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
		return sdkcollector.Result{
			ProtocolVersion: sdkcollector.ProtocolVersionV1Alpha1,
			State:           sdkcollector.ResultComplete,
			Claim: sdkcollector.Claim{
				ID:            "claim-1",
				ComponentID:   "dev.eshu.collector.document_import",
				CollectorKind: "document_import",
				Scope:         sdkcollector.Scope{ID: "scope-1", Kind: "document_corpus"},
				GenerationID:  "gen-1",
				InstanceID:    "inst-1",
				FencingToken:  "fence-1",
				Deadline:      time.Date(2026, 6, 9, 16, 0, 0, 0, time.UTC),
			},
			Generation: sdkcollector.Generation{
				ID:         "gen-1",
				ObservedAt: time.Date(2026, 6, 9, 15, 0, 0, 0, time.UTC),
			},
			Facts: []sdkcollector.Fact{{
				Kind:          docfacts.DocumentFactKind,
				SchemaVersion: docfacts.DocumentSchemaVersion,
				StableKey:     "doc-1",
				SourceRef:     sdkcollector.SourceRef{URI: "document://runbook.pdf", RecordID: "doc-1"},
				Payload:       payload,
			}},
		}
	}

	t.Run("rejects non-deterministic Collect output", func(t *testing.T) {
		t.Parallel()
		calls := 0
		_, err := verifyProducerFixture(verifyProducerFixtureOptions{
			PayloadSchemas: schemas,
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
		artifact, err := verifyProducerFixture(verifyProducerFixtureOptions{
			PayloadSchemas: schemas,
			Collect:        collect,
		})
		if err != nil {
			t.Fatalf("baseline verifyProducerFixture: %v", err)
		}
		if _, err := verifyProducerFixture(verifyProducerFixtureOptions{
			PayloadSchemas: schemas,
			Collect:        collect,
			CommittedJSON:  []byte("{}\n"),
		}); err == nil || !strings.Contains(err.Error(), "differs from committed fixture") {
			t.Fatalf("committed JSON drift err = %v, want diff error", err)
		}
		if _, err := verifyProducerFixture(verifyProducerFixtureOptions{
			PayloadSchemas:  schemas,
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
		if _, err := verifyProducerFixture(verifyProducerFixtureOptions{
			PayloadSchemas: schemas,
			Collect:        func() (sdkcollector.Result, error) { return res, nil },
		}); err == nil || !strings.Contains(err.Error(), "no PayloadSchemas entry") {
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
