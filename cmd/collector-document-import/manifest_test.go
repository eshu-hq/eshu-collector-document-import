// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eshu-hq/eshu-sdk/collector/componentgrant"
	"gopkg.in/yaml.v3"
)

// loadRepoManifest reads the checked-in seed manifest under test.
func loadRepoManifest(t *testing.T) componentgrant.Manifest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.yaml"))
	if err != nil {
		t.Fatalf("read manifest.yaml: %v", err)
	}
	var manifest componentgrant.Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode manifest.yaml: %v", err)
	}
	return manifest
}

// repoManifestGrants authorizes the checked-in component identity for both
// documentation families, mirroring the activation grant flow.
func repoManifestGrants() []componentgrant.ProducerGrant {
	return []componentgrant.ProducerGrant{
		{
			ProducerID:     componentID,
			Version:        componentVersion,
			Kind:           "documentation_document",
			SchemaVersions: []string{"1.0.0"},
			Scope:          "documentation",
			ExpiresAt:      time.Now().UTC().Add(24 * time.Hour),
		},
		{
			ProducerID:     componentID,
			Version:        componentVersion,
			Kind:           "documentation_section",
			SchemaVersions: []string{"1.1.0"},
			Scope:          "documentation",
			ExpiresAt:      time.Now().UTC().Add(24 * time.Hour),
		},
	}
}

// seedImagePattern is the only artifact image shape the manifest may pin:
// this component's seed repository addressed by a full sha256 content digest.
// Exact digest lockstep with the README seed-pin table is enforced by
// TestRepoManifestDigestsMatchReadmeSeedPinTable.
var seedImagePattern = regexp.MustCompile(`^` + regexp.QuoteMeta(seedImageRepo) + `@sha256:([0-9a-f]{64})$`)

// zeroDigest is the all-zero placeholder a pin fill must never leave behind.
var zeroDigest = strings.Repeat("0", 64)

// repoManifestImage returns the checked-in manifest's artifact image for
// platform, failing the test when the platform is not pinned.
func repoManifestImage(t *testing.T, platform string) string {
	t.Helper()
	for _, artifact := range loadRepoManifest(t).Spec.Artifacts {
		if artifact.Platform == platform {
			return artifact.Image
		}
	}
	t.Fatalf("manifest has no artifact for platform %q", platform)
	return ""
}

// TestRepoManifestSeedContract proves the checked-in manifest carries the
// reviewed seed contract: pinned identity, the SDK process runtime,
// one digest-pinned artifact per platform, and exactly the two documentation
// families the caller drains.
func TestRepoManifestSeedContract(t *testing.T) {
	t.Parallel()

	manifest := loadRepoManifest(t)
	if manifest.APIVersion != "eshu.dev/v1alpha1" || manifest.Kind != "ComponentPackage" {
		t.Fatalf("manifest head = %q/%q, want eshu.dev/v1alpha1/ComponentPackage", manifest.APIVersion, manifest.Kind)
	}
	if manifest.Metadata.ID != componentID {
		t.Fatalf("manifest id = %q, want %q", manifest.Metadata.ID, componentID)
	}
	if manifest.Metadata.Version != componentVersion {
		t.Fatalf("manifest version = %q, want %q", manifest.Metadata.Version, componentVersion)
	}
	if manifest.Spec.Runtime.SDKProtocol != "collector-sdk/v1alpha1" || manifest.Spec.Runtime.Adapter != "process" {
		t.Fatalf("manifest runtime = %+v, want collector-sdk/v1alpha1/process", manifest.Spec.Runtime)
	}
	if len(manifest.Spec.CollectorKinds) != 1 || manifest.Spec.CollectorKinds[0] != "documentation" {
		t.Fatalf("manifest collectorKinds = %q, want [documentation]", manifest.Spec.CollectorKinds)
	}
	if len(manifest.Spec.Artifacts) != 2 {
		t.Fatalf("manifest artifacts = %d, want 2 (amd64+arm64)", len(manifest.Spec.Artifacts))
	}
	seen := map[string]int{"linux/amd64": 0, "linux/arm64": 0}
	for _, artifact := range manifest.Spec.Artifacts {
		if err := artifact.Validate(); err != nil {
			t.Fatalf("manifest artifact %q fails the digest gate: %v", artifact.Platform, err)
		}
		if _, ok := seen[artifact.Platform]; !ok {
			t.Fatalf("manifest artifact platform %q is not a pinned seed platform", artifact.Platform)
		}
		seen[artifact.Platform]++
		match := seedImagePattern.FindStringSubmatch(artifact.Image)
		if match == nil {
			t.Fatalf("manifest artifact %q image = %q, want %s@sha256:<64 lowercase hex>", artifact.Platform, artifact.Image, seedImageRepo)
		}
		if match[1] == zeroDigest {
			t.Fatalf("manifest artifact %q image = %q carries the all-zero placeholder digest", artifact.Platform, artifact.Image)
		}
	}
	for platform, count := range seen {
		if count != 1 {
			t.Fatalf("manifest artifact platform %q appears %d times, want exactly 1", platform, count)
		}
	}
	if manifest.Spec.CompatibleCore != ">=0.1.1 <0.2.0" {
		t.Fatalf("manifest compatibleCore = %q, want %q", manifest.Spec.CompatibleCore, ">=0.1.1 <0.2.0")
	}
	wantFamilies := map[string]struct {
		version    string
		confidence string
	}{
		"documentation_document": {"1.0.0", "observed"},
		"documentation_section":  {"1.1.0", "observed"},
	}
	if len(manifest.Spec.EmittedFacts) != len(wantFamilies) {
		t.Fatalf("manifest emittedFacts = %d families, want %d", len(manifest.Spec.EmittedFacts), len(wantFamilies))
	}
	for _, family := range manifest.Spec.EmittedFacts {
		want, ok := wantFamilies[family.Kind]
		if !ok {
			t.Fatalf("manifest declares unexpected family %q", family.Kind)
		}
		if len(family.SchemaVersions) != 1 || family.SchemaVersions[0] != want.version {
			t.Fatalf("family %q versions = %q, want [%s]", family.Kind, family.SchemaVersions, want.version)
		}
		if len(family.SourceConfidence) != 1 || family.SourceConfidence[0] != want.confidence {
			t.Fatalf("family %q confidence = %q, want [%s]", family.Kind, family.SourceConfidence, want.confidence)
		}
		if family.PayloadSchemaRef != family.Kind {
			t.Fatalf("family %q payloadSchemaRef = %q, want the kind-keyed fixture-pack ref", family.Kind, family.PayloadSchemaRef)
		}
	}
	if phases := manifest.Spec.ConsumerContracts.Reducer.Phases; len(phases) != 1 || phases[0] != "documentation_materialization" {
		t.Fatalf("manifest reducer phases = %q, want [documentation_materialization]", phases)
	}
	if manifest.Spec.Telemetry.MetricsPrefix != "eshu_dp_ocr_" {
		t.Fatalf("manifest telemetry metricsPrefix = %q, want %q", manifest.Spec.Telemetry.MetricsPrefix, "eshu_dp_ocr_")
	}
}

// TestRepoManifestGrantGating proves the checked-in manifest admits the
// activation only with live producer grants for both core-owned families,
// and fails closed without them.
func TestRepoManifestGrantGating(t *testing.T) {
	t.Parallel()

	manifest := loadRepoManifest(t)
	governed := componentgrant.DocumentationGovernedKinds()
	if err := manifest.ValidateWithGrants(repoManifestGrants(), governed); err != nil {
		t.Fatalf("manifest with live grants: %v", err)
	}
	if err := manifest.ValidateWithGrants(nil, governed); err == nil {
		t.Fatal("manifest without grants: got nil error, want the core-owned denial")
	}
}

var readmePinRowPattern = regexp.MustCompile("(?m)^\\|\\s*`(linux/(?:amd64|arm64))`\\s*\\|\\s*`(sha256:[0-9a-f]{64})`\\s*\\|$")

// TestRepoManifestDigestsMatchReadmeSeedPinTable proves manifest.yaml and the
// README seed-pin table record the exact same digest per platform so neither
// copy can drift or carry a swapped digest silently.
func TestRepoManifestDigestsMatchReadmeSeedPinTable(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	matches := readmePinRowPattern.FindAllStringSubmatch(string(raw), -1)
	readmePins := make(map[string]string, len(matches))
	for _, m := range matches {
		if _, dup := readmePins[m[1]]; dup {
			t.Fatalf("README.md seed-pin table lists platform %q more than once", m[1])
		}
		readmePins[m[1]] = seedImageRepo + "@" + m[2]
	}
	if len(readmePins) != 2 {
		t.Fatalf("README.md seed-pin table has %d platform rows, want 2 (linux/amd64 and linux/arm64)", len(readmePins))
	}
	for _, artifact := range loadRepoManifest(t).Spec.Artifacts {
		want, ok := readmePins[artifact.Platform]
		if !ok {
			t.Fatalf("README.md seed-pin table missing platform %q", artifact.Platform)
		}
		if artifact.Image != want {
			t.Fatalf("manifest artifact %q = %q, README.md seed-pin table = %q", artifact.Platform, artifact.Image, want)
		}
	}
}
