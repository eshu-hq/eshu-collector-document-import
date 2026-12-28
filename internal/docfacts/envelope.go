// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package docfacts

import (
	"fmt"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/factschema/identity"
)

const (
	// SourceConfidenceObserved marks directly observed source facts.
	SourceConfidenceObserved = "observed"
	// SourceConfidenceReported marks source-reported metadata.
	SourceConfidenceReported = "reported"
	// SourceConfidenceInferred marks heuristically inferred facts.
	SourceConfidenceInferred = "inferred"
	// SourceConfidenceDerived marks facts derived from other facts.
	SourceConfidenceDerived = "derived"
)

// Ref identifies the source-local record that produced one fact.
type Ref struct {
	SourceSystem   string
	ScopeID        string
	GenerationID   string
	FactKey        string
	SourceURI      string
	SourceRecordID string
}

// ScopeGenerationKey returns the scope-generation boundary for this ref.
func (r Ref) ScopeGenerationKey() string {
	return fmt.Sprintf("%s:%s", r.ScopeID, r.GenerationID)
}

// Envelope is the internal representation of one emitted fact envelope.
type Envelope struct {
	FactID           string
	ScopeID          string
	GenerationID     string
	FactKind         string
	StableFactKey    string
	SchemaVersion    string
	CollectorKind    string
	FencingToken     int64
	SourceConfidence string
	ObservedAt       time.Time
	Payload          map[string]any
	IsTombstone      bool
	SourceRef        Ref
}

// ScopeGenerationKey returns the scope-generation boundary for this envelope.
func (e Envelope) ScopeGenerationKey() string {
	return fmt.Sprintf("%s:%s", e.ScopeID, e.GenerationID)
}

// Clone returns a replay-safe copy of the envelope.
func (e Envelope) Clone() Envelope {
	cloned := e
	if e.Payload != nil {
		cloned.Payload = cloneMap(e.Payload)
	}
	return cloned
}

// StableID returns a deterministic SHA-256 identifier over factType and the
// normalized identity map, delegating directly to eshu-sdk/factschema/identity
// for byte-for-byte parity with Eshu core's facts.StableID.
func StableID(factType string, fields map[string]any) string {
	return identity.StableID(factType, fields)
}

// SDKFactFromEnvelope projects one internal envelope onto its collector SDK
// wire shape, matching Eshu core's factenvelope.SDKFactFromInternal. Host-owned
// fields (FactID, CollectorKind, FencingToken) never cross the wire.
func SDKFactFromEnvelope(envelope Envelope) (sdkcollector.Fact, error) {
	confidence, err := sdkConfidence(envelope.SourceConfidence)
	if err != nil {
		return sdkcollector.Fact{}, err
	}
	return sdkcollector.Fact{
		Kind:             envelope.FactKind,
		SchemaVersion:    envelope.SchemaVersion,
		StableKey:        envelope.StableFactKey,
		SourceConfidence: confidence,
		ObservedAt:       envelope.ObservedAt.UTC(),
		Tombstone:        envelope.IsTombstone,
		SourceRef: sdkcollector.SourceRef{
			SourceSystem: envelope.SourceRef.SourceSystem,
			ScopeID:      envelope.SourceRef.ScopeID,
			GenerationID: envelope.SourceRef.GenerationID,
			FactKey:      envelope.SourceRef.FactKey,
			URI:          envelope.SourceRef.SourceURI,
			RecordID:     envelope.SourceRef.SourceRecordID,
		},
		Payload: envelope.Payload,
	}, nil
}

func sdkConfidence(value string) (sdkcollector.SourceConfidence, error) {
	switch value {
	case SourceConfidenceObserved:
		return sdkcollector.SourceConfidenceObserved, nil
	case SourceConfidenceReported:
		return sdkcollector.SourceConfidenceReported, nil
	case SourceConfidenceInferred:
		return sdkcollector.SourceConfidenceInferred, nil
	case SourceConfidenceDerived:
		return sdkcollector.SourceConfidenceDerived, nil
	default:
		return "", fmt.Errorf("source_confidence %q has no SDK wire value", value)
	}
}

func cloneMap(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	cloned := make(map[string]any, len(input))
	for key, value := range input {
		cloned[key] = cloneValue(value)
	}
	return cloned
}

func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneMap(typed)
	case []any:
		cloned := make([]any, len(typed))
		for i := range typed {
			cloned[i] = cloneValue(typed[i])
		}
		return cloned
	default:
		return typed
	}
}
