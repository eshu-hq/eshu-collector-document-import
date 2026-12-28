// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"reflect"

	"github.com/eshu-hq/eshu-sdk/factschema"
	documentationv1 "github.com/eshu-hq/eshu-sdk/factschema/documentation/v1"
)

const (
	// DocumentFactKind identifies one documentation document.
	DocumentFactKind = "documentation_document"
	// SectionFactKind identifies one section in a document revision.
	SectionFactKind = "documentation_section"

	// FactSchemaVersion is the schema version for documentation_document.
	FactSchemaVersion = "1.0.0"
	// SectionFactSchemaVersion is the schema version for documentation_section.
	SectionFactSchemaVersion = "1.1.0"
)

// OwnerRef identifies an owner reference reported by a documentation source.
type OwnerRef struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	SourceURI   string `json:"source_uri,omitempty"`
}

// ACLSummary records bounded access metadata reported by a documentation source.
type ACLSummary struct {
	Visibility     string   `json:"visibility"`
	ReaderGroups   []string `json:"reader_groups,omitempty"`
	WriterGroups   []string `json:"writer_groups,omitempty"`
	ReaderUsers    []string `json:"reader_users,omitempty"`
	WriterUsers    []string `json:"writer_users,omitempty"`
	HasInherited   bool     `json:"has_inherited,omitempty"`
	IsPartial      bool     `json:"is_partial,omitempty"`
	SourceACLState string   `json:"source_acl_state,omitempty"`
	PartialReason  string   `json:"partial_reason,omitempty"`
}

// DocumentPayload describes one source-neutral documentation document revision.
type DocumentPayload struct {
	SourceID          string            `json:"source_id"`
	DocumentID        string            `json:"document_id"`
	ExternalID        string            `json:"external_id"`
	RevisionID        string            `json:"revision_id"`
	CanonicalURI      string            `json:"canonical_uri,omitempty"`
	Title             string            `json:"title,omitempty"`
	ParentDocumentID  string            `json:"parent_document_id,omitempty"`
	DocumentType      string            `json:"document_type,omitempty"`
	Format            string            `json:"format,omitempty"`
	Language          string            `json:"language,omitempty"`
	Labels            []string          `json:"labels,omitempty"`
	OwnerRefs         []OwnerRef        `json:"owner_refs,omitempty"`
	ACLSummary        *ACLSummary       `json:"acl_summary,omitempty"`
	SourceMetadata    map[string]string `json:"source_metadata,omitempty"`
	ContentHash       string            `json:"content_hash,omitempty"`
	DocumentCreatedAt string            `json:"document_created_at,omitempty"`
	DocumentUpdatedAt string            `json:"document_updated_at,omitempty"`
}

// SectionPayload describes one bounded section in a document revision.
type SectionPayload struct {
	DocumentID       string            `json:"document_id"`
	RevisionID       string            `json:"revision_id"`
	SectionID        string            `json:"section_id"`
	ParentSectionID  string            `json:"parent_section_id,omitempty"`
	SectionAnchor    string            `json:"section_anchor,omitempty"`
	HeadingText      string            `json:"heading_text,omitempty"`
	OrdinalPath      []int             `json:"ordinal_path,omitempty"`
	Content          string            `json:"content,omitempty"`
	ContentFormat    string            `json:"content_format,omitempty"`
	TextHash         string            `json:"text_hash,omitempty"`
	ExcerptHash      string            `json:"excerpt_hash,omitempty"`
	SourceStartRef   string            `json:"source_start_ref,omitempty"`
	SourceEndRef     string            `json:"source_end_ref,omitempty"`
	SourceMetadata   map[string]string `json:"source_metadata,omitempty"`
	ContainsWarnings bool              `json:"contains_warnings,omitempty"`
}

// DocumentStableID returns a deterministic stable ID for a documentation
// document revision, matching Eshu core's docs.DocumentStableID byte-for-byte.
func DocumentStableID(payload DocumentPayload) string {
	return StableID(DocumentFactKind, map[string]any{
		"source_id":   payload.SourceID,
		"document_id": payload.DocumentID,
		"external_id": payload.ExternalID,
		"revision_id": payload.RevisionID,
	})
}

// SectionStableID returns a deterministic stable ID for a documentation
// section revision, matching Eshu core's docs.SectionStableID byte-for-byte.
func SectionStableID(payload SectionPayload) string {
	return StableID(SectionFactKind, map[string]any{
		"document_id":    payload.DocumentID,
		"revision_id":    payload.RevisionID,
		"section_id":     payload.SectionID,
		"section_anchor": payload.SectionAnchor,
		"ordinal_path":   payload.OrdinalPath,
		"text_hash":      payload.TextHash,
		"excerpt_hash":   payload.ExcerptHash,
	})
}

// EncodeDocument encodes a DocumentPayload through the SDK factschema encoder
// and normalizes the map into JSON round-trip shape.
func EncodeDocument(payload DocumentPayload) (map[string]any, error) {
	encoded, err := factschema.EncodeDocumentationDocument(documentationv1.Document{
		DocumentID:        payload.DocumentID,
		SourceID:          stringPtr(payload.SourceID),
		ExternalID:        stringPtr(payload.ExternalID),
		RevisionID:        stringPtr(payload.RevisionID),
		CanonicalURI:      stringPtr(payload.CanonicalURI),
		Title:             stringPtr(payload.Title),
		ParentDocumentID:  stringPtr(payload.ParentDocumentID),
		DocumentType:      stringPtr(payload.DocumentType),
		Format:            stringPtr(payload.Format),
		Language:          stringPtr(payload.Language),
		Labels:            payload.Labels,
		OwnerRefs:         encodeOwnerRefs(payload.OwnerRefs),
		ACLSummary:        encodeACLSummary(payload.ACLSummary),
		SourceMetadata:    payload.SourceMetadata,
		ContentHash:       stringPtr(payload.ContentHash),
		DocumentCreatedAt: stringPtr(payload.DocumentCreatedAt),
		DocumentUpdatedAt: stringPtr(payload.DocumentUpdatedAt),
	})
	if err != nil {
		return nil, err
	}
	return jsonShapeMap(encoded), nil
}

// EncodeSection encodes a SectionPayload through the SDK factschema encoder
// and normalizes the map into JSON round-trip shape.
func EncodeSection(payload SectionPayload) (map[string]any, error) {
	encoded, err := factschema.EncodeDocumentationSection(documentationv1.Section{
		DocumentID:       payload.DocumentID,
		RevisionID:       payload.RevisionID,
		SectionID:        payload.SectionID,
		ParentSectionID:  stringPtr(payload.ParentSectionID),
		SectionAnchor:    stringPtr(payload.SectionAnchor),
		HeadingText:      stringPtr(payload.HeadingText),
		OrdinalPath:      payload.OrdinalPath,
		Content:          stringPtr(payload.Content),
		ContentFormat:    stringPtr(payload.ContentFormat),
		TextHash:         stringPtr(payload.TextHash),
		ExcerptHash:      stringPtr(payload.ExcerptHash),
		SourceStartRef:   stringPtr(payload.SourceStartRef),
		SourceEndRef:     stringPtr(payload.SourceEndRef),
		SourceMetadata:   payload.SourceMetadata,
		ContainsWarnings: boolPtr(payload.ContainsWarnings),
	})
	if err != nil {
		return nil, err
	}
	return jsonShapeMap(encoded), nil
}

func encodeOwnerRefs(values []OwnerRef) []documentationv1.OwnerRef {
	if values == nil {
		return nil
	}
	out := make([]documentationv1.OwnerRef, 0, len(values))
	for _, value := range values {
		out = append(out, documentationv1.OwnerRef{
			Kind:        stringPtr(value.Kind),
			ID:          stringPtr(value.ID),
			DisplayName: stringPtr(value.DisplayName),
			SourceURI:   stringPtr(value.SourceURI),
		})
	}
	return out
}

func encodeACLSummary(value *ACLSummary) *documentationv1.ACLSummary {
	if value == nil {
		return nil
	}
	return &documentationv1.ACLSummary{
		Visibility:     stringPtr(value.Visibility),
		ReaderGroups:   value.ReaderGroups,
		WriterGroups:   value.WriterGroups,
		ReaderUsers:    value.ReaderUsers,
		WriterUsers:    value.WriterUsers,
		HasInherited:   boolPtr(value.HasInherited),
		IsPartial:      boolPtr(value.IsPartial),
		SourceACLState: stringPtr(value.SourceACLState),
		PartialReason:  stringPtr(value.PartialReason),
	}
}

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func boolPtr(value bool) *bool {
	if !value {
		return nil
	}
	return &value
}

func jsonShapeMap(payload map[string]any) map[string]any {
	out := make(map[string]any, len(payload))
	for key, value := range payload {
		out[key] = normalizeJSONShapeValue(value)
	}
	return out
}

func normalizeJSONShapeValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return jsonShapeMap(typed)
	case map[string]string:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = item
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, normalizeJSONShapeValue(item))
		}
		return out
	case []string:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, item)
		}
		return out
	case []int:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, float64(item))
		}
		return out
	case int:
		return float64(typed)
	case int8:
		return float64(typed)
	case int16:
		return float64(typed)
	case int32:
		return float64(typed)
	case int64:
		return float64(typed)
	case uint:
		return float64(typed)
	case uint8:
		return float64(typed)
	case uint16:
		return float64(typed)
	case uint32:
		return float64(typed)
	case uint64:
		return float64(typed)
	}
	if value == nil {
		return nil
	}
	reflected := reflect.ValueOf(value)
	if reflected.Kind() != reflect.Slice {
		return value
	}
	out := make([]any, 0, reflected.Len())
	for i := 0; i < reflected.Len(); i++ {
		out = append(out, normalizeJSONShapeValue(reflected.Index(i).Interface()))
	}
	return out
}
