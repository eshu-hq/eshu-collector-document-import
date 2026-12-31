// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/conformance"
)

// Local producer-fixture verifier matching the canonicalization, determinism,
// share-safety, and pin format of eshu-sdk#196 while go.mod remains pinned to
// GA eshu-sdk/collector v0.6.0 (enforced by TestGAEshuPins in depguard_test.go).
// Once eshu-sdk#196 merges and tags a GA collector release, swap this local
// helper 1:1 to conformance.VerifyProducerFixture.

const (
	canonicalObservedAt             = "2000-01-01T00:00:00Z"
	canonicalGenerationIDPrefix     = "canonical-generation"
	canonicalDerivedHashLen         = 16
	canonicalIndent                 = "  "
	canonicalPayloadKey             = "payload"
	producerFixturePinSchemaVersion = "eshu.collector.producer_fixture_pin.v1"
)

type producerFixturePin struct {
	SchemaVersion string   `json:"schema_version"`
	FixturePath   string   `json:"fixture_path,omitempty"`
	SHA256        string   `json:"sha256"`
	FactCount     int      `json:"fact_count"`
	FactKinds     []string `json:"fact_kinds"`
}

type producerFixtureArtifact struct {
	CanonicalJSON []byte
	SHA256        string
	FactCount     int
	FactKinds     []string
}

type verifyProducerFixtureOptions struct {
	PayloadSchemas          map[string]json.RawMessage
	Contract                *sdkcollector.Contract
	Manifest                *conformance.Manifest
	CoreFacts               *conformance.CoreFactContext
	ReservedFactKinds       []string
	EnforcePlaceholderHosts bool
	Collect                 func() (sdkcollector.Result, error)
	CommittedJSON           []byte
	CommittedSHA256         string
}

func verifyProducerFixture(opts verifyProducerFixtureOptions) (producerFixtureArtifact, error) {
	if opts.Collect == nil {
		return producerFixtureArtifact{}, errors.New("verify producer fixture: Collect is required")
	}

	firstResult, err := opts.Collect()
	if err != nil {
		return producerFixtureArtifact{}, fmt.Errorf("verify producer fixture: collect run 1: %w", err)
	}
	firstArtifact, err := recordProducerFixture(firstResult, opts)
	if err != nil {
		return producerFixtureArtifact{}, fmt.Errorf("verify producer fixture: run 1: %w", err)
	}

	secondResult, err := opts.Collect()
	if err != nil {
		return producerFixtureArtifact{}, fmt.Errorf("verify producer fixture: collect run 2: %w", err)
	}
	secondArtifact, err := recordProducerFixture(secondResult, opts)
	if err != nil {
		return producerFixtureArtifact{}, fmt.Errorf("verify producer fixture: run 2: %w", err)
	}

	if !bytes.Equal(firstArtifact.CanonicalJSON, secondArtifact.CanonicalJSON) {
		return producerFixtureArtifact{}, fmt.Errorf(
			"verify producer fixture: non-deterministic output across repeated Collect runs (%s)",
			firstLineDiff(firstArtifact.CanonicalJSON, secondArtifact.CanonicalJSON),
		)
	}

	if opts.CommittedJSON != nil && !bytes.Equal(firstArtifact.CanonicalJSON, opts.CommittedJSON) {
		return producerFixtureArtifact{}, fmt.Errorf(
			"verify producer fixture: recorded fixture differs from committed JSON (%s)",
			firstLineDiff(opts.CommittedJSON, firstArtifact.CanonicalJSON),
		)
	}

	if wantSHA := strings.TrimSpace(opts.CommittedSHA256); wantSHA != "" && firstArtifact.SHA256 != wantSHA {
		return producerFixtureArtifact{}, fmt.Errorf(
			"verify producer fixture: sha256 mismatch: got %s, want %s",
			firstArtifact.SHA256,
			wantSHA,
		)
	}

	return firstArtifact, nil
}

func recordProducerFixture(result sdkcollector.Result, opts verifyProducerFixtureOptions) (producerFixtureArtifact, error) {
	if len(result.Facts) == 0 {
		return producerFixtureArtifact{}, errors.New("producer fixture must emit at least one fact")
	}
	if opts.Manifest != nil {
		report := conformance.Run(conformance.Request{
			CoreFacts:         opts.CoreFacts,
			Manifest:          *opts.Manifest,
			Fixtures:          []sdkcollector.Result{result},
			Mode:              conformance.ModeFixture,
			ReservedFactKinds: opts.ReservedFactKinds,
			PayloadSchemas:    opts.PayloadSchemas,
		})
		if !report.OK() {
			return producerFixtureArtifact{}, fmt.Errorf("producer fixture conformance failed: %s", formatConformanceFindings(report))
		}
	}
	if opts.Contract != nil {
		if _, err := sdkcollector.NewValidator(*opts.Contract).ValidateResult(result); err != nil {
			return producerFixtureArtifact{}, fmt.Errorf("producer fixture contract validation failed: %w", err)
		}
	}
	if opts.PayloadSchemas != nil {
		for _, fact := range result.Facts {
			if _, ok := opts.PayloadSchemas[fact.Kind]; !ok {
				return producerFixtureArtifact{}, fmt.Errorf("producer fixture emitted unschematized fact kind %q", fact.Kind)
			}
		}
		if err := conformance.ValidatePayloadSchemas(opts.PayloadSchemas, result); err != nil {
			return producerFixtureArtifact{}, fmt.Errorf("producer fixture payload schema validation failed: %w", err)
		}
	}

	decoded, canonicalJSON, err := canonicalizeProducerResult(result)
	if err != nil {
		return producerFixtureArtifact{}, err
	}
	if err := validateProducerShareSafety(decoded, opts.EnforcePlaceholderHosts); err != nil {
		return producerFixtureArtifact{}, err
	}

	sum := sha256.Sum256(canonicalJSON)
	return producerFixtureArtifact{
		CanonicalJSON: canonicalJSON,
		SHA256:        hex.EncodeToString(sum[:]),
		FactCount:     len(result.Facts),
		FactKinds:     sortedUniqueFactKinds(result.Facts),
	}, nil
}

func canonicalizeProducerResult(result sdkcollector.Result) (any, []byte, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal producer fixture result: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, nil, fmt.Errorf("decode producer fixture JSON: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, nil, errors.New("decode producer fixture JSON: unexpected trailing content")
	}

	defaultScopeID := extractRootScopeID(decoded)
	transformed := transformCanonicalValue(decoded, defaultScopeID, false, false)

	encoded, err := marshalCanonicalIndent(transformed)
	if err != nil {
		return nil, nil, err
	}
	return transformed, append(encoded, '\n'), nil
}

func extractRootScopeID(root any) string {
	doc, ok := root.(map[string]any)
	if !ok {
		return ""
	}
	claim, ok := doc["claim"].(map[string]any)
	if !ok {
		return ""
	}
	sc, ok := claim["scope"].(map[string]any)
	if !ok {
		return ""
	}
	id, _ := sc["id"].(string)
	return id
}

func scopeIDForObject(obj map[string]any, defaultScopeID string) string {
	if id, ok := obj["scope_id"].(string); ok && id != "" {
		return id
	}
	if sc, ok := obj["scope"].(map[string]any); ok {
		if id, ok := sc["id"].(string); ok && id != "" {
			return id
		}
	}
	return defaultScopeID
}

func derivedGenerationID(scopeID string) string {
	if scopeID == "" {
		return canonicalGenerationIDPrefix
	}
	sum := sha256.Sum256([]byte(scopeID))
	return canonicalGenerationIDPrefix + "-" + hex.EncodeToString(sum[:])[:canonicalDerivedHashLen]
}

func transformCanonicalValue(value any, defaultScopeID string, inPayload, inGeneration bool) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		effectiveScopeID := defaultScopeID
		if !inPayload {
			effectiveScopeID = scopeIDForObject(typed, defaultScopeID)
		}
		for key, child := range typed {
			if !inPayload {
				switch {
				case key == "observed_at":
					out[key] = canonicalObservedAt
					continue
				case key == "generation_id":
					out[key] = derivedGenerationID(effectiveScopeID)
					continue
				case inGeneration && key == "id":
					out[key] = derivedGenerationID(effectiveScopeID)
					continue
				}
			}
			childInPayload := inPayload || key == canonicalPayloadKey
			childInGeneration := !childInPayload && key == "generation"
			transformed := transformCanonicalValue(child, defaultScopeID, childInPayload, childInGeneration)
			if !inPayload {
				if array, isArray := transformed.([]any); isArray {
					sortEnvelopeArray(key, array)
				}
			}
			out[key] = transformed
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, elem := range typed {
			out[i] = transformCanonicalValue(elem, defaultScopeID, inPayload, false)
		}
		return out
	default:
		return typed
	}
}

func sortEnvelopeArray(key string, array []any) {
	switch key {
	case "facts", "tombstones":
		sortArrayByFields(array, "kind", "stable_key")
	case "statuses":
		sortArrayByFields(array, "class", "failure_class")
	case "scopes":
		sortArrayByFields(array, "scope_id")
	}
}

func sortArrayByFields(array []any, fields ...string) {
	if len(array) < 2 {
		return
	}
	keys := make([][]string, len(array))
	for i, element := range array {
		row := make([]string, len(fields))
		if obj, ok := element.(map[string]any); ok {
			for f, field := range fields {
				row[f], _ = obj[field].(string)
			}
		}
		keys[i] = row
	}
	tiebreak := make([]string, len(array))
	tiebreakReady := make([]bool, len(array))
	tiebreakFor := func(i int) string {
		if !tiebreakReady[i] {
			if encoded, err := marshalCanonicalIndent(array[i]); err == nil {
				tiebreak[i] = string(encoded)
			}
			tiebreakReady[i] = true
		}
		return tiebreak[i]
	}

	order := make([]int, len(array))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ia, ib := order[a], order[b]
		for f := range fields {
			if keys[ia][f] != keys[ib][f] {
				return keys[ia][f] < keys[ib][f]
			}
		}
		return tiebreakFor(ia) < tiebreakFor(ib)
	})
	sorted := make([]any, len(array))
	for i, j := range order {
		sorted[i] = array[j]
	}
	copy(array, sorted)
}

func marshalCanonicalIndent(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", canonicalIndent)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("marshal canonical producer fixture: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func sortedUniqueFactKinds(facts []sdkcollector.Fact) []string {
	seen := make(map[string]struct{}, len(facts))
	for _, fact := range facts {
		seen[fact.Kind] = struct{}{}
	}
	kinds := make([]string, 0, len(seen))
	for kind := range seen {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	return kinds
}

func formatConformanceFindings(report conformance.Report) string {
	if len(report.Findings) == 0 {
		return string(report.Status)
	}
	parts := make([]string, 0, len(report.Findings))
	for _, finding := range report.Findings {
		parts = append(parts, fmt.Sprintf("%s: %s", finding.Code, finding.Message))
	}
	return strings.Join(parts, "; ")
}

func firstLineDiff(want, got []byte) string {
	wantLines := strings.Split(string(want), "\n")
	gotLines := strings.Split(string(got), "\n")
	for i := 0; i < len(wantLines) && i < len(gotLines); i++ {
		if wantLines[i] != gotLines[i] {
			return fmt.Sprintf("line %d:\n  want: %s\n  got:  %s", i+1, strings.TrimSpace(wantLines[i]), strings.TrimSpace(gotLines[i]))
		}
	}
	return fmt.Sprintf("lengths differ: want %d lines, got %d lines", len(wantLines), len(gotLines))
}
