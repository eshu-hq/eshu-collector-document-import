// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/factschema/identity"
)

func TestStableIDMatchesSDKIdentity(t *testing.T) {
	t.Parallel()

	doc := DocumentPayload{
		SourceID:   "src-1",
		DocumentID: "doc:1",
		ExternalID: "ext-1",
		RevisionID: "rev-1",
	}
	wantDoc := identity.StableID(DocumentFactKind, map[string]any{
		"source_id":   doc.SourceID,
		"document_id": doc.DocumentID,
		"external_id": doc.ExternalID,
		"revision_id": doc.RevisionID,
	})
	if got := DocumentStableID(doc); got != wantDoc {
		t.Fatalf("DocumentStableID = %q, want %q", got, wantDoc)
	}

	sec := SectionPayload{
		DocumentID:    "doc:1",
		RevisionID:    "rev-1",
		SectionID:     "ocr:1",
		SectionAnchor: "ocr-region-1",
		OrdinalPath:   []int{1},
		TextHash:      "sha256:aaa",
		ExcerptHash:   "sha256:bbb",
	}
	wantSec := identity.StableID(SectionFactKind, map[string]any{
		"document_id":    sec.DocumentID,
		"revision_id":    sec.RevisionID,
		"section_id":     sec.SectionID,
		"section_anchor": sec.SectionAnchor,
		"ordinal_path":   sec.OrdinalPath,
		"text_hash":      sec.TextHash,
		"excerpt_hash":   sec.ExcerptHash,
	})
	if got := SectionStableID(sec); got != wantSec {
		t.Fatalf("SectionStableID = %q, want %q", got, wantSec)
	}
}

func TestEncodeDocumentAndSectionJSONShape(t *testing.T) {
	t.Parallel()

	docMap, err := EncodeDocument(DocumentPayload{
		SourceID:       "src-1",
		DocumentID:     "doc:1",
		ExternalID:     "ext-1",
		RevisionID:     "rev-1",
		Title:          "Runbook",
		DocumentType:   "image",
		Format:         "image_ocr",
		Language:       "en",
		SourceMetadata: map[string]string{"ocr_status": "completed"},
		ContentHash:    "sha256:deadbeef",
	})
	if err != nil {
		t.Fatalf("EncodeDocument: %v", err)
	}
	if docMap["document_id"] != "doc:1" {
		t.Fatalf("document_id = %v, want doc:1", docMap["document_id"])
	}
	meta, ok := docMap["source_metadata"].(map[string]any)
	if !ok || meta["ocr_status"] != "completed" {
		t.Fatalf("source_metadata = %#v, want map[string]any with ocr_status=completed", docMap["source_metadata"])
	}

	secMap, err := EncodeSection(SectionPayload{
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
		t.Fatalf("section_id = %v, want ocr:1", secMap["section_id"])
	}
	ord, ok := secMap["ordinal_path"].([]any)
	if !ok || len(ord) != 1 || ord[0] != float64(1) {
		t.Fatalf("ordinal_path = %#v, want []any{float64(1)}", secMap["ordinal_path"])
	}
	if secMap["contains_warnings"] != true {
		t.Fatalf("contains_warnings = %#v, want true", secMap["contains_warnings"])
	}
}

func TestSDKFactFromEnvelope(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 11, 1, 12, 0, 0, 0, time.FixedZone("EST", -5*3600))
	env := Envelope{
		FactID:           "host-owned-dropped",
		ScopeID:          "scope-1",
		GenerationID:     "gen-1",
		FactKind:         DocumentFactKind,
		StableFactKey:    "stable-1",
		SchemaVersion:    FactSchemaVersion,
		CollectorKind:    "documentation",
		FencingToken:     42,
		SourceConfidence: SourceConfidenceObserved,
		ObservedAt:       ts,
		Payload:          map[string]any{"document_id": "doc:1"},
		SourceRef: Ref{
			SourceSystem:   "document_import",
			ScopeID:        "scope-1",
			GenerationID:   "gen-1",
			FactKey:        "stable-1",
			SourceURI:      "document-import/a.png",
			SourceRecordID: "rec-1",
		},
	}
	fact, err := SDKFactFromEnvelope(env)
	if err != nil {
		t.Fatalf("SDKFactFromEnvelope: %v", err)
	}
	if fact.Kind != DocumentFactKind || fact.SchemaVersion != FactSchemaVersion || fact.StableKey != "stable-1" {
		t.Fatalf("fact header = %+v", fact)
	}
	if fact.SourceConfidence != sdkcollector.SourceConfidenceObserved {
		t.Fatalf("confidence = %q, want observed", fact.SourceConfidence)
	}
	if !fact.ObservedAt.Equal(ts.UTC()) || fact.ObservedAt.Location() != time.UTC {
		t.Fatalf("ObservedAt = %v, want UTC %v", fact.ObservedAt, ts.UTC())
	}
	if fact.SourceRef.URI != "document-import/a.png" || fact.SourceRef.RecordID != "rec-1" {
		t.Fatalf("SourceRef = %+v", fact.SourceRef)
	}

	env.SourceConfidence = "unknown"
	if _, err := SDKFactFromEnvelope(env); err == nil {
		t.Fatal("SDKFactFromEnvelope with unknown confidence: got nil, want error")
	}
}
