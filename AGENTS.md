# eshu-collector-document-import Agent Rules

`eshu-collector-document-import` is the standalone pure-Go (`CGO_ENABLED=0`)
OCR document-import satellite collector (`dev.eshu.collector.document_import`).
It owns explicit-artifact image OCR extraction, PII/secret redaction,
digest-pinned Tesseract execution, satellite seeding (`seed`), and the
`collector-sdk/v1alpha1` stdio claim adapter (`--sdk-stdio`).

## Architectural Boundaries

- **Zero core / DB / CGO imports:** Never import `github.com/eshu-hq/eshu`,
  database drivers, tree-sitter, or CGO. All `github.com/eshu-hq/eshu-*`
  dependencies in `go.mod` must be GA semver releases (`vX.Y.Z`) with zero
  `replace` directives (`depguard_test.go`).
- **Fail-closed grants & pins:** Core-owned `documentation_document` and
  `documentation_section` emissions require live producer grants from
  `$ESHU_COMPONENT_HOME/registry.json`. Tesseract binary, runtime libraries,
  and `eng.traineddata` digests are strictly verified; never fall back to an
  unpinned engine.
- **No raw data leaks:** Redaction runs before documentation fact envelopes are
  built. Never emit raw file paths, filenames, artifact directories, document
  or OCR text, hostile request inputs, or OTLP URLs/credentials on `stderr`,
  `stdout`, metric labels, or span attributes.

## Telemetry Contract (`--sdk-stdio`)

- Bootstrap canonical telemetry via `github.com/eshu-hq/eshu-sdk/otel.BootstrapCollector`,
  passing live `rt.Meter`, `rt.Tracer`, and `rt.Logger` into `buildEngine` and
  the claim pipeline.
- Prefix all metrics with `eshu_dp_ocr_` (matching `manifest.yaml`). Pass
  `metric.WithExplicitBucketBoundaries(...)` on every seconds/bytes histogram.
- Enforce explicit `switch` closed-set allowlists on all metric labels, span
  attributes, and stderr failure reasons.
- Enforce `MaxResultBytes` **after** attaching `Result.Telemetry`; drop
  `result.Telemetry = nil` with a bounded canonical `WARN` on `stderr` before
  failing so facts survive.
- Always pass `context.WithoutCancel(ctx)` to `rt.CollectTelemetry` and
  `rt.Shutdown`.
- Install `otel.SetErrorHandler` (no-op) and `otel.SetLogger(logr.Discard())`.
  Keep `stdout` strictly single-document JSON `collector.Result` and `stderr`
  strictly canonical JSON logs.

## Required Quality Gates

- MIT SPDX header (`// SPDX-License-Identifier: MIT`) on every `.go` file.
- `<= 500` lines per `.go` file and `<= 40` non-test `.go` files per directory.
- Zero `//nolint` directives and zero weakened tests or coverage floors (`>= 75%`).
- Update `doc.go`, `README.md`, and `docs/reference/telemetry.md` whenever a
  package or telemetry contract changes.
- Run `make ci` (vet, lint, fmt, tidy-check, file-cap, dir-cap, boundary,
  build, test, `-race`, coverage, apk-floors) after the final edit.
