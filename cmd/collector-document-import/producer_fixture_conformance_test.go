// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	sdkcollector "github.com/eshu-hq/eshu-sdk/collector"
	"github.com/eshu-hq/eshu-sdk/collector/conformance"
	"github.com/eshu-hq/eshu-sdk/factschema/docfacts"
	"github.com/eshu-hq/eshu-sdk/factschema/fixturepack"
	"gopkg.in/yaml.v3"

	collectordocumentimport "github.com/eshu-hq/eshu-collector-document-import"
	"github.com/eshu-hq/eshu-collector-document-import/internal/ocr"
)

const (
	conformanceFixtureRelPath = "testdata/conformance/producer-fixture.json"
	conformancePinRelPath     = "testdata/conformance/producer-fixture.pin.json"
)

func loadConformanceManifest(t *testing.T) conformance.Manifest {
	t.Helper()
	var manifest conformance.Manifest
	if err := yaml.Unmarshal(collectordocumentimport.EmbeddedManifest, &manifest); err != nil {
		t.Fatalf("decode embedded manifest into conformance.Manifest: %v", err)
	}
	return manifest
}

func conformanceCoreFacts(manifest conformance.Manifest) *conformance.CoreFactContext {
	return &conformance.CoreFactContext{
		ComponentID:      manifest.Metadata.ID,
		ComponentVersion: manifest.Metadata.Version,
		Facts: []conformance.CoreFactAuthorization{
			{
				Kind: docfacts.DocumentFactKind,
				Emissions: []conformance.CoreFactEmission{{
					CollectorKind:  "documentation",
					SchemaVersions: []string{docfacts.FactSchemaVersion},
				}},
				ReducerPhases:    []string{"documentation_materialization"},
				PayloadSchemaRef: docfacts.DocumentFactKind,
			},
			{
				Kind: docfacts.SectionFactKind,
				Emissions: []conformance.CoreFactEmission{{
					CollectorKind:  "documentation",
					SchemaVersions: []string{docfacts.SectionFactSchemaVersion},
				}},
				ReducerPhases:    []string{"documentation_materialization"},
				PayloadSchemaRef: docfacts.SectionFactKind,
			},
		},
	}
}

func conformanceClaim() sdkcollector.Claim {
	return sdkcollector.Claim{
		ComponentID:   componentID,
		InstanceID:    "document-import-qa-0",
		CollectorKind: "documentation",
		SourceSystem:  "document_import",
		Scope:         sdkcollector.Scope{ID: "document-import-ocr-conformance", Kind: "documentation_source"},
		SourceRunID:   "run-conformance",
		GenerationID:  "generation-conformance",
		WorkItemID:    "work-conformance",
		FencingToken:  "fence-1",
		Attempt:       1,
		Deadline:      time.Date(2026, time.June, 9, 16, 0, 0, 0, time.UTC),
		ConfigHandle:  "config:document-import",
	}
}

// TestProducerFixtureConformance drives the production serveSDKStdio claim path
// offline against a local fixture image, validates the emitted SDK Result
// against manifest.yaml, factschema/fixturepack JSON Schemas, contract rules,
// share-safety guards, and two-run determinism, and verifies the committed
// producer fixture and digest pin under testdata/conformance/.
func TestProducerFixtureConformance(t *testing.T) {
	t.Parallel()

	manifest := loadConformanceManifest(t)
	contract := manifest.Contract()
	schemas := fixturepack.Schemas()

	artifactDir := t.TempDir()
	writeArtifact(t, artifactDir, "runbook-screenshot.png", decodePNG(t))

	grantHome := t.TempDir()
	recordDocGrants(t, grantHome)

	const secretCanary = "placeholder-secret-canary-9zqx"
	engine := &stubEngine{
		result: ocr.EngineResult{
			EngineName:    "tesseract",
			EngineVersion: "5.5.0",
			Language:      "eng",
			Regions: []ocr.Region{
				{
					RegionID:   "r1",
					Text:       "Runbook: verify primary database latency before failover",
					Bounds:     ocr.Bounds{X: 0.05, Y: 0.10, Width: 0.85, Height: 0.12},
					Confidence: 0.98,
				},
				{
					RegionID:   "r2",
					Text:       "Password: " + secretCanary,
					Bounds:     ocr.Bounds{X: 0.05, Y: 0.30, Width: 0.60, Height: 0.10},
					Confidence: 0.95,
				},
			},
		},
	}

	env := stdioTestEnv(t, artifactDir)
	reqBytes := stdioTestRequest(t, conformanceClaim())

	collect := func() (sdkcollector.Result, error) {
		var stdout bytes.Buffer
		err := serveSDKStdio(context.Background(), bytes.NewReader(reqBytes), &stdout, sdkStdioDeps{
			getenv:            func(key string) string { return env[key] },
			grantHome:         grantHome,
			newExtractor:      stdioStubFactory(engine),
			disableGlobalOTEL: true,
		})
		if err != nil {
			return sdkcollector.Result{}, err
		}
		var result sdkcollector.Result
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			return sdkcollector.Result{}, err
		}
		if result.Telemetry == nil || (len(result.Telemetry.Counters) == 0 && len(result.Telemetry.Histograms) == 0) {
			return sdkcollector.Result{}, os.ErrInvalid
		}
		if err := result.Telemetry.Validate(); err != nil {
			return sdkcollector.Result{}, err
		}
		// Telemetry carries wall-clock claim duration histograms; clear it
		// after verifying non-empty relay so the producer fixture captures
		// deterministic claim, generation, fact, and status payloads.
		result.Telemetry = nil
		return result, nil
	}

	fixturePath := filepath.Join("..", "..", filepath.FromSlash(conformanceFixtureRelPath))
	pinPath := filepath.Join("..", "..", filepath.FromSlash(conformancePinRelPath))

	committedFixture, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read committed fixture %s: %v", conformanceFixtureRelPath, err)
	}
	committedPinBytes, err := os.ReadFile(pinPath)
	if err != nil {
		t.Fatalf("read committed pin %s: %v", conformancePinRelPath, err)
	}
	var committedPin conformance.ProducerFixturePin
	if err := json.Unmarshal(committedPinBytes, &committedPin); err != nil {
		t.Fatalf("decode committed pin %s: %v", conformancePinRelPath, err)
	}
	if !isLowerHex64(strings.TrimSpace(committedPin.SHA256)) {
		t.Fatalf("committed pin %s sha256 = %q, want 64-character lowercase hex digest", conformancePinRelPath, committedPin.SHA256)
	}

	artifact, err := conformance.VerifyProducerFixture(conformance.VerifyProducerFixtureOptions{
		ProducerFixtureOptions: conformance.ProducerFixtureOptions{
			PayloadSchemas:          schemas,
			Contract:                &contract,
			Manifest:                &manifest,
			CoreFacts:               conformanceCoreFacts(manifest),
			ReservedFactKinds:       []string{docfacts.DocumentFactKind, docfacts.SectionFactKind},
			EnforcePlaceholderHosts: true,
		},
		Collect:         collect,
		CommittedJSON:   committedFixture,
		CommittedSHA256: committedPin.SHA256,
	})
	if err != nil {
		t.Fatalf("conformance.VerifyProducerFixture: %v", err)
	}

	if strings.Contains(string(artifact.CanonicalJSON), secretCanary) {
		t.Fatal("canonical producer fixture leaked the redacted OCR secret canary")
	}

	// Verify emitted fact kinds match manifest.yaml spec.emittedFacts.
	manifestKinds := make([]string, 0, len(manifest.Spec.EmittedFacts))
	for _, family := range manifest.Spec.EmittedFacts {
		manifestKinds = append(manifestKinds, family.Kind)
	}
	sort.Strings(manifestKinds)
	if !reflect.DeepEqual(artifact.FactKinds, manifestKinds) {
		t.Fatalf("emitted fact kinds = %v, want manifest.yaml kinds %v", artifact.FactKinds, manifestKinds)
	}

	if committedPin.SchemaVersion != conformance.ProducerFixturePinSchemaVersion {
		t.Fatalf("pin schema_version = %q, want %q", committedPin.SchemaVersion, conformance.ProducerFixturePinSchemaVersion)
	}
	if committedPin.FixturePath != conformanceFixtureRelPath {
		t.Fatalf("pin fixture_path = %q, want %q", committedPin.FixturePath, conformanceFixtureRelPath)
	}
	if committedPin.FactCount != artifact.FactCount {
		t.Fatalf("pin fact_count = %d, want %d", committedPin.FactCount, artifact.FactCount)
	}
	if !reflect.DeepEqual(committedPin.FactKinds, artifact.FactKinds) {
		t.Fatalf("pin fact_kinds = %v, want %v", committedPin.FactKinds, artifact.FactKinds)
	}
}
