// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package componentgrant

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const registryFileName = "registry.json"

// ProducerGrant is the core-issued authorization for a first-party producer
// to emit an approved core-owned fact kind. JSON tags match Eshu core's
// component.ProducerGrant disk format in registry.json.
type ProducerGrant struct {
	ProducerID     string    `json:"producer_id"`
	Version        string    `json:"version"`
	Kind           string    `json:"kind"`
	SchemaVersions []string  `json:"schema_versions"`
	Scope          string    `json:"scope"`
	ExpiresAt      time.Time `json:"expires_at"`
	Revoked        bool      `json:"revoked"`
}

// registryFile decodes only the grants field from $ESHU_COMPONENT_HOME/registry.json,
// ignoring unknown top-level fields such as components.
type registryFile struct {
	Grants []ProducerGrant `json:"grants"`
}

// ReadGrants reads producer grants read-only from filepath.Join(home, "registry.json").
// Every failure mode fails closed to nil (zero grants): blank or "." home,
// missing file, unreadable file, or corrupt JSON. It never creates or writes
// registry.json.
func ReadGrants(home string) []ProducerGrant {
	trimmed := strings.TrimSpace(home)
	if trimmed == "" {
		return nil
	}
	cleaned := filepath.Clean(trimmed)
	if cleaned == "." {
		return nil
	}
	path := filepath.Join(cleaned, registryFileName)
	// #nosec G304 -- path joins operator-configured ESHU_COMPONENT_HOME with fixed registry.json, read-only.
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var state registryFile
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil
	}
	return state.Grants
}

// NormalizeGrantVersion canonicalizes a grant version for identity comparison,
// matching core's normalizeSemver: trim whitespace and ensure a leading v.
func NormalizeGrantVersion(version string) string {
	return normalizeSemver(version)
}

func normalizeSemver(version string) string {
	trimmed := strings.TrimSpace(version)
	if strings.HasPrefix(trimmed, "v") {
		return trimmed
	}
	return "v" + trimmed
}

// EvaluateEmission reports whether grants authorize one emitted fact for the
// given producer identity at now. The governed-kind set is closed to the two
// documentation kinds (documentation_document and documentation_section); any
// kind outside that set fails closed (allowed=false, governed=true).
func EvaluateEmission(
	grants []ProducerGrant,
	producerID, version, kind, schemaVersion string,
	scopes []string,
	now time.Time,
) (allowed, governed bool) {
	trimmed := strings.TrimSpace(kind)
	wantVersion, ok := governedKinds[trimmed]
	if !ok || schemaVersion != wantVersion {
		return false, true
	}
	covered := grantedCoreKinds(producerID, version, scopes, grants, now)
	if slices.Contains(covered[trimmed], schemaVersion) {
		return true, true
	}
	return false, true
}

// grantedCoreKinds indexes live grants matching producerID, normalized version,
// and declared scopes onto the union of covered schema versions per kind.
func grantedCoreKinds(
	producerID, version string,
	scopes []string,
	grants []ProducerGrant,
	now time.Time,
) map[string][]string {
	granted := make(map[string][]string)
	declared := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if strings.TrimSpace(scope) != "" {
			declared[scope] = true
		}
	}
	wantVersion := normalizeSemver(version)
	for _, grant := range grants {
		if grant.Revoked || !now.Before(grant.ExpiresAt) {
			continue
		}
		if grant.ProducerID != producerID || normalizeSemver(grant.Version) != wantVersion {
			continue
		}
		if !declared[grant.Scope] {
			continue
		}
		granted[grant.Kind] = append(granted[grant.Kind], grant.SchemaVersions...)
	}
	return granted
}
