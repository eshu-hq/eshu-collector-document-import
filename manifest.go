// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package collectordocumentimport

import _ "embed"

// EmbeddedManifest is the canonical component manifest shipped with the
// document-import collector binary. The claim path serves these bytes without
// requiring a manifest file on disk beside the binary; the seed subcommand
// stamps the deploy-time image digest into the destination copy.
//
//go:embed manifest.yaml
var EmbeddedManifest []byte
