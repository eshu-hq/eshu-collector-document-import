# eshu-collector-document-import

This collector reads screenshots and scanned documents with OCR and turns the
text into documentation facts for [Eshu](https://docs.geteshu.com/). An
operator points it at a directory of reviewed images. It runs a pinned
Tesseract engine on each one, redacts text that looks like a password, key,
token, or personal data, and hands the remaining text to the Eshu host as
`documentation_document` and `documentation_section` facts. Redaction is
rule-based and has known limits, listed in
[internal/ocr/SECRET_RUNS.md](internal/ocr/SECRET_RUNS.md#limits).

It is a standalone pure-Go (`CGO_ENABLED=0`) satellite collector
(`dev.eshu.collector.document_import`) with no dependency on
`github.com/eshu-hq/eshu`, database drivers, or CGO.

## How it works

```mermaid
flowchart LR
    host["Eshu host claim (stdin)"] --> claim["serveSDKStdio"]
    claim --> config["loadImportConfig + producer grants"]
    config --> engine["buildEngine (verify tesseract pins)"]
    engine --> scan["dirSource (artifact directory)"]
    subgraph extract["ocr.Extract (per image)"]
        preflight["picture.Preflight (format and size)"] --> ocr["tesseract.Engine.Recognize"]
        ocr --> redact["redaction (label, row, column, secret run)"]
    end
    scan --> preflight
    redact --> facts["docfacts envelopes"]
    facts --> grant["componentgrant.EvaluateEmission"]
    grant --> result["collector.Result (stdout)"]
```

1. The host sends one claim on stdin. The collector checks its configuration
   and the live producer grants in `$ESHU_COMPONENT_HOME/registry.json`.
2. It verifies the Tesseract binary, its libraries, and `eng.traineddata`
   against pinned SHA-256 digests. A mismatch is a startup error; there is no
   fallback engine.
3. Each image passes a header-only preflight, then runs through Tesseract in a
   bounded subprocess (no shell, no `PATH`, scrubbed environment, capped
   output, deadline).
4. Redaction runs before any fact is built. The remaining text becomes
   documentation facts, each checked against the producer grants, and the
   result goes back to the host on stdout.

## CLI modes

`cmd/collector-document-import` supports three modes:

- `--version` / `-version` / `version` prints the build version via
  `github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo`.
- `seed --dest <dir> --image-ref <repo@sha256:64hex>` copies the caller
  binary, stamps the platform's digest-pinned image reference into
  `manifest.yaml`, and materializes the pinned Tesseract engine payload.
- `--sdk-stdio` serves one `collector-sdk/v1alpha1` claim over stdin/stdout
  with canonical OpenTelemetry (`eshu-sdk/otel`), the live `eshu_dp_ocr_*`
  `Result.Telemetry` relay, W3C trace propagation, and fail-closed read-only
  producer-grant checks before and after extraction.

## Configuration

The collector stays disabled until `ESHU_DOC_IMPORT_ENABLED=true` is set. When
enabled under `--sdk-stdio`, the required variables are:

- `ESHU_DOC_IMPORT_TIER` — must be `qa`
- `ESHU_DOC_IMPORT_ARTIFACT_DIR` — absolute path to the directory of reviewed
  image artifacts
- `ESHU_DOC_IMPORT_TESSERACT_BINARY_PATH` — absolute path to the pinned
  Tesseract binary
- `ESHU_DOC_IMPORT_TESSERACT_BINARY_SHA256` — 64-character hex SHA-256 digest
  of the binary
- `ESHU_DOC_IMPORT_TESSERACT_LIBRARIES` — semicolon-separated `path=digest`
  pins for the runtime libraries
- `ESHU_DOC_IMPORT_TESSERACT_TESSDATA_DIR` — absolute path to the directory
  containing `eng.traineddata`
- `ESHU_DOC_IMPORT_TESSERACT_MODEL_SHA256` — 64-character hex SHA-256 digest
  of `eng.traineddata`
- `ESHU_DOC_IMPORT_TESSERACT_ENGINE_VERSION` — expected Tesseract version
  string (for example `5.5.0`)
- `ESHU_COMPONENT_HOME` — directory containing the activation `registry.json`
  with live producer grants for `documentation_document` and
  `documentation_section`

Optional variables: `ESHU_DOC_IMPORT_SCOPE_PREFIX` (default
`document-import-ocr`), `ESHU_DOC_IMPORT_SOURCE_SYSTEM` (default
`document_import`), and `ESHU_DOC_IMPORT_MAX_ARTIFACTS` (default `1024`).
See [cmd/collector-document-import/README.md](cmd/collector-document-import/README.md#configuration)
for full details.

## Layout

- `manifest.yaml`, `manifest.go` — canonical component manifest and
  `EmbeddedManifest`
- `Dockerfile` — pure-Go seed image with the pinned Alpine 3.21 Tesseract 5.5.0
  engine and a build-time digest gate (`EXPECT_*` args from
  `specs/satellite-pins/ocr.<arch>.json`)
- `cmd/collector-document-import/` — CLI entrypoint, seed, `--sdk-stdio`
  adapter (including local `docfacts.Envelope` to `collector.Fact` projection),
  directory source, and engine payload seeder
- `internal/preflight/picture/` — standard-library image format and dimension
  preflight
- `internal/ocr/` — source-neutral OCR extraction and secret/PII redaction
- `internal/ocr/tesseract/` — pinned out-of-process Tesseract runner and OTel
  instruments
- `docker/satellites/ocr/Dockerfile` — OCR satellite runtime Dockerfile
- `specs/satellite-pins/ocr.{amd64,arm64}.json` — per-arch binary, library
  set, and traineddata SHA-256 pins
- `testdata/conformance/` — committed canonical producer fixture and SHA-256
  pin verified offline by `TestProducerFixtureConformance`
- `scripts/` — `prove-ocr-sandbox.sh`, `eval-ocr-wer.sh`,
  `verify-apk-floors.sh`, and `ocr-sandbox/Dockerfile`

## Verification

```bash
make ci
go test ./... -run TestProducerFixtureConformance -count=1
bash scripts/prove-ocr-sandbox.sh
```

`make ci` runs vet, lint, tidy, file and directory caps, the module boundary
tests, build, tests with the race detector, the 75% coverage floor, and the
apk floor check. `TestProducerFixtureConformance` exercises the `--sdk-stdio`
claim path offline against `manifest.yaml`, `factschema/fixturepack` JSON
Schemas, share-safety guards, two-run determinism, and the committed files in
`testdata/conformance/`. The sandbox proof runs the real pinned Tesseract under
`--network none --read-only --cap-drop ALL` and needs Docker.

## Related docs

- [docs/reference/telemetry.md](docs/reference/telemetry.md) — metrics,
  spans, logs, and privacy guarantees
- [CONTRIBUTING.md](CONTRIBUTING.md) — development workflow, CI parity, and
  repository gates
- [SECURITY.md](SECURITY.md) — how to report a vulnerability and the
  collector's security expectations
- [Eshu documentation](https://docs.geteshu.com/)
