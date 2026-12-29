# eshu-collector-document-import

Standalone pure-Go (`CGO_ENABLED=0`) OCR document-import satellite collector
for Eshu (`dev.eshu.collector.document_import`).

## Overview

This repository extracts Eshu's `collector-document-import` satellite caller,
image preflight, OCR extraction/redaction pipeline, pinned Tesseract runner,
sandbox proof harness, and seed image build into an independent module with
zero dependency on `github.com/eshu-hq/eshu`, database drivers, or CGO.

Supported CLI modes of `cmd/collector-document-import`:

- `--version` / `-version` / `version` — print build version via
  `github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo`
- `seed --dest <dir> --image-ref <repo@sha256:64hex>` — copy the caller
  binary, stamp the platform's digest-pinned image reference into
  `manifest.yaml`, and materialize the pinned Tesseract engine payload
- `--sdk-stdio` — serve one `collector-sdk/v1alpha1` claim over stdin/stdout
  with canonical OpenTelemetry (`eshu-sdk/otel`), live `eshu_dp_ocr_*`
  `Result.Telemetry` relay, W3C trace propagation, and fail-closed read-only
  producer-grant checks against `$ESHU_COMPONENT_HOME/registry.json` before
  and after extraction

## Layout

- `manifest.yaml`, `manifest.go` — canonical component manifest and
  `EmbeddedManifest`
- `Dockerfile` — pure-Go seed image with pinned Alpine 3.21 Tesseract 5.5.0
  engine and build-time digest gate (`EXPECT_*` args from
  `specs/satellite-pins/ocr.<arch>.json`)
- `cmd/collector-document-import/` — CLI entrypoint, seed, `--sdk-stdio`
  adapter, directory source, and engine payload seeder
- `internal/docfacts/` — documentation fact envelopes, SDK wire projection,
  and deterministic `StableID` built on `eshu-sdk/factschema`
- `internal/componentgrant/` — read-only producer-grant reader and manifest
  validator mirroring Eshu core grant semantics
- `internal/preflight/picture/` — stdlib image format/dimension preflight
- `internal/ocr/` — source-neutral OCR extraction and secret/PII redaction
- `internal/ocr/tesseract/` — pinned out-of-process Tesseract runner and OTel
  instruments
- `docker/satellites/ocr/Dockerfile` — OCR satellite runtime Dockerfile
- `specs/satellite-pins/ocr.{amd64,arm64}.json` — per-arch binary, library
  set, and traineddata SHA-256 pins
- `docs/reference/telemetry.md` — canonical OpenTelemetry bootstrap,
  `eshu_dp_ocr_*` metrics, spans, logs, and privacy guarantees
- `CONTRIBUTING.md` — development workflow, CI parity, and repository gates
- `scripts/` — `prove-ocr-sandbox.sh`, `eval-ocr-wer.sh`,
  `verify-apk-floors.sh`, and `ocr-sandbox/Dockerfile`

## Verification

```bash
make ci
bash scripts/prove-ocr-sandbox.sh
```

See [docs/reference/telemetry.md](docs/reference/telemetry.md) for telemetry
signals and [CONTRIBUTING.md](CONTRIBUTING.md) for contributor guidelines.
