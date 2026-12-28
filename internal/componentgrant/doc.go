// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

// Package componentgrant provides read-only producer-grant evaluation and
// manifest validation for the standalone document-import satellite collector.
//
// It mirrors eshu internal/component grant semantics at extraction, read-only;
// core remains authority.
//
// Governed-kind and payloadSchemaRef closure:
// This satellite's governed-kind set is closed to the two documentation fact
// kinds it emits: documentation_document (1.0.0) and documentation_section
// (1.1.0). Local manifest validation denies any emittedFacts kind outside
// those two (no dev.example.* allowance). Likewise, payloadSchemaRef is
// validated against the closed allowlist {"", "documentation_document",
// "documentation_section"} rather than loading the full core fixturepack
// registry; Eshu core remains the authority for registry-wide schema refs.
package componentgrant
