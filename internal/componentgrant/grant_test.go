// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package componentgrant

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	testProducerID = "dev.eshu.collector.document_import"
	testVersion    = "0.1.0"
	testScope      = "documentation"
)

func baseGrant(now time.Time) ProducerGrant {
	return ProducerGrant{
		ProducerID:     testProducerID,
		Version:        testVersion,
		Kind:           "documentation_document",
		SchemaVersions: []string{"1.0.0"},
		Scope:          testScope,
		ExpiresAt:      now.Add(time.Hour),
		Revoked:        false,
	}
}

func TestEvaluateEmissionMatrix(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		grants        []ProducerGrant
		producerID    string
		version       string
		kind          string
		schemaVersion string
		scopes        []string
		wantAllowed   bool
	}{
		{
			name:          "live grant allows exact match",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   true,
		},
		{
			name: "revoked grant denied",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.Revoked = true
				return g
			}()},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name: "expired grant denied",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.ExpiresAt = now.Add(-time.Second)
				return g
			}()},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name: "zero expires_at is expired",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.ExpiresAt = time.Time{}
				return g
			}()},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name: "boundary equality now == expires_at is expired",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.ExpiresAt = now
				return g
			}()},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name: "v prefix on grant version matches bare manifest version",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.Version = "v0.1.0"
				return g
			}()},
			producerID:    testProducerID,
			version:       "0.1.0",
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   true,
		},
		{
			name:          "v prefix on manifest version matches bare grant version",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       "v0.1.0",
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   true,
		},
		{
			name:          "wrong producer id denied",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    "dev.eshu.collector.other",
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "padded producer id denied (byte-equal)",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    " " + testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "wrong version denied",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       "0.2.0",
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "wrong scope denied",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{"git"},
			wantAllowed:   false,
		},
		{
			name: "empty grant scope never matches even empty manifest scope",
			grants: []ProducerGrant{func() ProducerGrant {
				g := baseGrant(now)
				g.Scope = ""
				return g
			}()},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "1.0.0",
			scopes:        []string{"", "   "},
			wantAllowed:   false,
		},
		{
			name:          "wrong kind denied",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_section",
			schemaVersion: "1.1.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "wrong schema version denied",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "2.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "schema version is exact string (no v-prefix normalization)",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_document",
			schemaVersion: "v1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name:          "non-governed custom kind denied fail-closed",
			grants:        []ProducerGrant{baseGrant(now)},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "dev.example.custom",
			schemaVersion: "1.0.0",
			scopes:        []string{testScope},
			wantAllowed:   false,
		},
		{
			name: "union across grants covers multiple schema versions",
			grants: []ProducerGrant{
				baseGrant(now),
				{
					ProducerID:     testProducerID,
					Version:        "v0.1.0",
					Kind:           "documentation_section",
					SchemaVersions: []string{"1.1.0"},
					Scope:          testScope,
					ExpiresAt:      now.Add(2 * time.Hour),
				},
			},
			producerID:    testProducerID,
			version:       testVersion,
			kind:          "documentation_section",
			schemaVersion: "1.1.0",
			scopes:        []string{testScope},
			wantAllowed:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			allowed, governed := EvaluateEmission(
				tc.grants,
				tc.producerID,
				tc.version,
				tc.kind,
				tc.schemaVersion,
				tc.scopes,
				now,
			)
			if !governed {
				t.Fatalf("governed = false, want true")
			}
			if allowed != tc.wantAllowed {
				t.Fatalf("allowed = %v, want %v", allowed, tc.wantAllowed)
			}
		})
	}
}

func TestReadGrantsFailClosedAndCoreCompatibility(t *testing.T) {
	t.Parallel()

	t.Run("blank and dot home return nil", func(t *testing.T) {
		t.Parallel()
		for _, home := range []string{"", "   ", ".", "./"} {
			if got := ReadGrants(home); got != nil {
				t.Fatalf("ReadGrants(%q) = %+v, want nil", home, got)
			}
		}
	})

	t.Run("missing registry file returns nil", func(t *testing.T) {
		t.Parallel()
		if got := ReadGrants(t.TempDir()); got != nil {
			t.Fatalf("ReadGrants(empty dir) = %+v, want nil", got)
		}
	})

	t.Run("corrupt json returns nil", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "registry.json"), []byte("{corrupt"), 0o600); err != nil {
			t.Fatalf("write corrupt registry: %v", err)
		}
		if got := ReadGrants(dir); got != nil {
			t.Fatalf("ReadGrants(corrupt) = %+v, want nil", got)
		}
	})

	t.Run("unreadable registry path returns nil", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		// A directory named registry.json cannot be read as a file.
		if err := os.Mkdir(filepath.Join(dir, "registry.json"), 0o700); err != nil {
			t.Fatalf("mkdir registry.json: %v", err)
		}
		if got := ReadGrants(dir); got != nil {
			t.Fatalf("ReadGrants(dir-as-file) = %+v, want nil", got)
		}
	})

	t.Run("literal core-written registry.json with components field decodes read-only", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		const literalCoreRegistry = `{
  "components": [
    {
      "id": "dev.eshu.collector.document_import",
      "version": "0.1.0",
      "publisher": "eshu-hq",
      "manifest_sha256": "sha256:0000000000000000000000000000000000000000000000000000000000000000",
      "activations": [
        {
          "instance_id": "document-import-qa-0",
          "enabled": true
        }
      ]
    }
  ],
  "grants": [
    {
      "producer_id": "dev.eshu.collector.document_import",
      "version": "0.1.0",
      "kind": "documentation_document",
      "schema_versions": ["1.0.0"],
      "scope": "documentation",
      "expires_at": "2027-01-01T00:00:00Z",
      "revoked": false
    },
    {
      "producer_id": "dev.eshu.collector.document_import",
      "version": "v0.1.0",
      "kind": "documentation_section",
      "schema_versions": ["1.1.0"],
      "scope": "documentation",
      "expires_at": "2027-01-01T00:00:00Z",
      "revoked": false
    }
  ]
}
`
		regPath := filepath.Join(dir, "registry.json")
		if err := os.WriteFile(regPath, []byte(literalCoreRegistry), 0o600); err != nil {
			t.Fatalf("write literal registry.json: %v", err)
		}
		grants := ReadGrants(dir)
		if len(grants) != 2 {
			t.Fatalf("ReadGrants returned %d grants, want 2", len(grants))
		}
		if grants[0].Kind != "documentation_document" || grants[1].Kind != "documentation_section" {
			t.Fatalf("unexpected grants: %+v", grants)
		}
		after, err := os.ReadFile(regPath)
		if err != nil {
			t.Fatalf("re-read registry.json: %v", err)
		}
		if string(after) != literalCoreRegistry {
			t.Fatal("ReadGrants modified registry.json; must be strictly read-only")
		}
	})
}

func TestManifestValidationClosedKindsAndArtifacts(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	validManifest := func() Manifest {
		return Manifest{
			APIVersion: "eshu.dev/v1alpha1",
			Kind:       "ComponentPackage",
			Metadata: Metadata{
				ID:        testProducerID,
				Name:      "Document import collector",
				Publisher: "eshu-hq",
				Version:   testVersion,
			},
			Spec: Spec{
				CompatibleCore: ">=0.0.5 <0.2.0",
				ComponentType:  ComponentTypeCollector,
				CollectorKinds: []string{testScope},
				Runtime: RuntimeContract{
					SDKProtocol: CollectorSDKProtocolV1Alpha1,
					Adapter:     RuntimeAdapterProcess,
				},
				Artifacts: []Artifact{
					{
						Platform: "linux/amd64",
						Image:    "ghcr.io/eshu-hq/eshu-collector-document-import@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
					},
				},
				EmittedFacts: []FactFamily{
					{
						Kind:             "documentation_document",
						PayloadSchemaRef: "documentation_document",
						SchemaVersions:   []string{"1.0.0"},
						SourceConfidence: []string{"observed"},
					},
					{
						Kind:             "documentation_section",
						PayloadSchemaRef: "documentation_section",
						SchemaVersions:   []string{"1.1.0"},
						SourceConfidence: []string{"observed"},
					},
				},
			},
		}
	}
	grants := []ProducerGrant{
		baseGrant(now),
		{
			ProducerID:     testProducerID,
			Version:        testVersion,
			Kind:           "documentation_section",
			SchemaVersions: []string{"1.1.0"},
			Scope:          testScope,
			ExpiresAt:      now.Add(time.Hour),
		},
	}

	if err := validManifest().ValidateWithGrantsAt(grants, now); err != nil {
		t.Fatalf("valid manifest with grants failed: %v", err)
	}
	if err := validManifest().ValidateWithGrantsAt(nil, now); err == nil {
		t.Fatal("valid manifest without grants succeeded, want error")
	}

	// Non-governed custom kind must be denied (no dev.example.* allowance).
	customKind := validManifest()
	customKind.Spec.EmittedFacts = append(customKind.Spec.EmittedFacts, FactFamily{
		Kind:             "dev.example.custom",
		SchemaVersions:   []string{"1.0.0"},
		SourceConfidence: []string{"observed"},
	})
	if err := customKind.ValidateWithGrantsAt(grants, now); err == nil {
		t.Fatal("manifest declaring dev.example.custom succeeded, want denial")
	}

	// Ungoverned schema version for a governed kind must fail closed even with a matching grant.
	wrongVer := validManifest()
	wrongVer.Spec.EmittedFacts[0].SchemaVersions = []string{"2.0.0"}
	wrongVerGrants := append(append([]ProducerGrant(nil), grants...), ProducerGrant{
		ProducerID: testProducerID, Version: testVersion, Kind: "documentation_document",
		SchemaVersions: []string{"2.0.0"}, Scope: testScope, ExpiresAt: now.Add(time.Hour),
	})
	if err := wrongVer.ValidateWithGrantsAt(wrongVerGrants, now); err == nil {
		t.Fatal("manifest declaring documentation_document 2.0.0 succeeded, want denial")
	}
	if allowed, governed := EvaluateEmission(wrongVerGrants, testProducerID, testVersion, "documentation_document", "2.0.0", []string{testScope}, now); allowed || !governed {
		t.Fatalf("EvaluateEmission(documentation_document 2.0.0) = (%v, %v), want (false, true)", allowed, governed)
	}

	// Disallowed payloadSchemaRef must fail.
	badRef := validManifest()
	badRef.Spec.EmittedFacts[0].PayloadSchemaRef = "repository"
	if err := badRef.ValidateWithGrantsAt(grants, now); err == nil {
		t.Fatal("manifest declaring non-allowlisted payloadSchemaRef succeeded, want denial")
	}

	// Artifact digest gate.
	for _, bad := range []Artifact{
		{Platform: "", Image: "ghcr.io/eshu-hq/eshu-collector-document-import@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
		{Platform: "linux/amd64", Image: ""},
		{Platform: "linux/amd64", Image: "ghcr.io/eshu-hq/eshu-collector-document-import:latest"},
		{Platform: "linux/amd64", Image: "ghcr.io/eshu-hq/eshu-collector-document-import@sha256:1234"},
	} {
		if err := bad.Validate(); err == nil {
			t.Errorf("Artifact(%+v).Validate() = nil, want error", bad)
		}
	}
}
