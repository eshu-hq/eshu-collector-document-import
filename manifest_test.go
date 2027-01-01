// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectordocumentimport

import (
	"bytes"
	"os"
	"testing"

	"github.com/eshu-hq/eshu-sdk/collector"
	"gopkg.in/yaml.v3"
)

func TestEmbeddedManifestMatchesDisk(t *testing.T) {
	t.Parallel()

	onDisk, err := os.ReadFile("manifest.yaml")
	if err != nil {
		t.Fatalf("read manifest.yaml: %v", err)
	}
	if !bytes.Equal(onDisk, EmbeddedManifest) {
		t.Fatal("EmbeddedManifest differs from manifest.yaml on disk")
	}

	var doc struct {
		Metadata struct {
			ID      string `yaml:"id"`
			Version string `yaml:"version"`
		} `yaml:"metadata"`
		Spec struct {
			CollectorKinds []string `yaml:"collectorKinds"`
			Runtime        struct {
				SDKProtocol string `yaml:"sdkProtocol"`
				Adapter     string `yaml:"adapter"`
			} `yaml:"runtime"`
			Artifacts []struct {
				Platform string `yaml:"platform"`
				Image    string `yaml:"image"`
			} `yaml:"artifacts"`
			EmittedFacts []struct {
				Kind string `yaml:"kind"`
			} `yaml:"emittedFacts"`
		} `yaml:"spec"`
	}
	if err := yaml.Unmarshal(EmbeddedManifest, &doc); err != nil {
		t.Fatalf("unmarshal manifest.yaml: %v", err)
	}
	if doc.Metadata.ID != "dev.eshu.collector.document-import" {
		t.Fatalf("metadata.id = %q, want dev.eshu.collector.document-import", doc.Metadata.ID)
	}
	if doc.Metadata.Version != "0.1.0" {
		t.Fatalf("metadata.version = %q, want 0.1.0", doc.Metadata.Version)
	}
	if len(doc.Spec.CollectorKinds) != 1 || doc.Spec.CollectorKinds[0] != "documentation" {
		t.Fatalf("spec.collectorKinds = %v, want [documentation]", doc.Spec.CollectorKinds)
	}
	if doc.Spec.Runtime.SDKProtocol != collector.ProtocolVersionV1Alpha1 || doc.Spec.Runtime.Adapter != "process" {
		t.Fatalf("spec.runtime = %+v, want %q/process", doc.Spec.Runtime, collector.ProtocolVersionV1Alpha1)
	}
	if len(doc.Spec.Artifacts) != 2 {
		t.Fatalf("spec.artifacts count = %d, want 2 (amd64 + arm64)", len(doc.Spec.Artifacts))
	}
	if len(doc.Spec.EmittedFacts) != 2 {
		t.Fatalf("spec.emittedFacts count = %d, want 2", len(doc.Spec.EmittedFacts))
	}
}
