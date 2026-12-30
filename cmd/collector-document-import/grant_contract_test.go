// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
)

// TestDocumentationGrantContract pins consumer-side fail-closed behavior for
// componentgrant.EvaluateEmission, componentgrant.ReadGrants, and
// Manifest.ValidateWithGrantsAt using componentgrant.DocumentationGovernedKinds.
func TestDocumentationGrantContract(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	governed := componentgrant.DocumentationGovernedKinds()
	liveGrant := func(kind, version string) componentgrant.ProducerGrant {
		return componentgrant.ProducerGrant{
			ProducerID:     componentID,
			Version:        componentVersion,
			Kind:           kind,
			SchemaVersions: []string{version},
			Scope:          "documentation",
			ExpiresAt:      now.Add(time.Hour),
		}
	}

	corruptHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(corruptHome, "registry.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write corrupt registry.json: %v", err)
	}

	cases := []struct {
		name          string
		grants        []componentgrant.ProducerGrant
		kind          string
		schemaVersion string
		scopes        []string
		wantAllowed   bool
		wantGoverned  bool
	}{
		{
			name:          "granted document",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   true,
			wantGoverned:  true,
		},
		{
			name:          "granted section",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.SectionFactKind, docfacts.SectionFactSchemaVersion)},
			kind:          docfacts.SectionFactKind,
			schemaVersion: docfacts.SectionFactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   true,
			wantGoverned:  true,
		},
		{
			name: "revoked grant denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.Revoked = true
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "expired grant denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.ExpiresAt = now.Add(-time.Second)
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "expiry boundary now == expires_at denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.ExpiresAt = now
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name: "scope mismatch denied",
			grants: []componentgrant.ProducerGrant{func() componentgrant.ProducerGrant {
				g := liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion)
				g.Scope = "repository"
				return g
			}()},
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "wrong schema version denied",
			grants:        []componentgrant.ProducerGrant{liveGrant(docfacts.SectionFactKind, "1.0.0")},
			kind:          docfacts.SectionFactKind,
			schemaVersion: "1.0.0",
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "non-governed kind denied",
			grants:        []componentgrant.ProducerGrant{liveGrant("other_fact", "1.0.0")},
			kind:          "other_fact",
			schemaVersion: "1.0.0",
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  false,
		},
		{
			name:          "nil grants denied",
			grants:        nil,
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
		{
			name:          "unreadable grant home denied",
			grants:        componentgrant.ReadGrants(corruptHome),
			kind:          docfacts.DocumentFactKind,
			schemaVersion: docfacts.FactSchemaVersion,
			scopes:        []string{"documentation"},
			wantAllowed:   false,
			wantGoverned:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			allowed, isGoverned := componentgrant.EvaluateEmission(
				tc.grants,
				governed,
				componentID,
				componentVersion,
				tc.kind,
				tc.schemaVersion,
				tc.scopes,
				now,
			)
			if allowed != tc.wantAllowed || isGoverned != tc.wantGoverned {
				t.Fatalf("EvaluateEmission = (%v, %v), want (%v, %v)", allowed, isGoverned, tc.wantAllowed, tc.wantGoverned)
			}
		})
	}

	t.Run("disallowed payloadSchemaRef rejected by manifest validation", func(t *testing.T) {
		t.Parallel()
		manifest := loadRepoManifest(t)
		manifest.Spec.EmittedFacts[0].PayloadSchemaRef = "repository"
		grants := []componentgrant.ProducerGrant{
			liveGrant(docfacts.DocumentFactKind, docfacts.FactSchemaVersion),
			liveGrant(docfacts.SectionFactKind, docfacts.SectionFactSchemaVersion),
		}
		if err := manifest.ValidateWithGrantsAt(grants, governed, now); err == nil {
			t.Fatal("ValidateWithGrantsAt with disallowed payloadSchemaRef: got nil error, want rejection")
		}
	})
}

// TestDocfactsStableIDAndEncodingParity pins golden SHA-256 vectors for
// DocumentStableID and SectionStableID plus EncodeDocument/EncodeSection
// JSON shapes consumed by this collector.
func TestDocfactsStableIDAndEncodingParity(t *testing.T) {
	t.Parallel()

	const wantDocument = "2bce7c3c81d83463003f0c078f3c6d7ca394a689a03979b2c0d710489c70c6b2"
	gotDoc := docfacts.DocumentStableID(docfacts.DocumentPayload{
		SourceID:   "s",
		DocumentID: "d",
		ExternalID: "e",
		RevisionID: "r",
	})
	if gotDoc != wantDocument {
		t.Fatalf("DocumentStableID = %q, want %q", gotDoc, wantDocument)
	}

	const wantSection = "04b20d14894a15085de0008447a5ff02a9801b7834ba4c2ccd29ec69ac3d6eea"
	gotSection := docfacts.SectionStableID(docfacts.SectionPayload{
		DocumentID:  "doc:1",
		RevisionID:  "r",
		SectionID:   "transcript:1",
		OrdinalPath: []int{1},
	})
	if gotSection != wantSection {
		t.Fatalf("SectionStableID = %q, want %q", gotSection, wantSection)
	}

	docMap, err := docfacts.EncodeDocument(docfacts.DocumentPayload{
		SourceID:       "src-1",
		DocumentID:     "doc:1",
		ExternalID:     "ext-1",
		RevisionID:     "rev-1",
		SourceMetadata: map[string]string{"ocr_status": "completed"},
	})
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if docMap["document_id"] != "doc:1" {
		t.Fatalf("document_id = %#v, want doc:1", docMap["document_id"])
	}
	meta, ok := docMap["source_metadata"].(map[string]any)
	if !ok || meta["ocr_status"] != "completed" {
		t.Fatalf("source_metadata = %#v, want ocr_status=completed", docMap["source_metadata"])
	}

	secMap, err := docfacts.EncodeSection(docfacts.SectionPayload{
		DocumentID:       "doc:1",
		RevisionID:       "rev-1",
		SectionID:        "ocr:1",
		OrdinalPath:      []int{1},
		Content:          "Deploy service",
		ContentFormat:    "text/plain",
		ContainsWarnings: true,
	})
	if err != nil {
		t.Fatalf("EncodeSection: %v", err)
	}
	if secMap["section_id"] != "ocr:1" {
		t.Fatalf("section_id = %#v, want ocr:1", secMap["section_id"])
	}
	if !reflect.DeepEqual(secMap["ordinal_path"], []any{float64(1)}) {
		t.Fatalf("ordinal_path = %#v, want []any{float64(1)}", secMap["ordinal_path"])
	}
	if secMap["contains_warnings"] != true {
		t.Fatalf("contains_warnings = %#v, want true", secMap["contains_warnings"])
	}
}
