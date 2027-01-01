# Collector Document Import

## Purpose

This standalone pure-Go (`CGO_ENABLED=0`) satellite binary drains one batch of
operator-supplied, reviewed image artifacts through `internal/ocr` extraction
and emits the resulting `documentation_document` / `documentation_section`
facts over `collector-sdk/v1alpha1` stdio (`--sdk-stdio`), or materializes its
seed payload (`seed --dest <dir> --image-ref <repo@sha256:…>`).

## Ownership boundary

This binary owns explicit-artifact OCR drains only: list a directory, extract
each file, commit each generation, exit. It does not own discovery, archives,
providers, scheduling, polling, status serving, or other document-import
collectors. Runtime enablement, sandboxing, and dependency review stay
caller-owned per the `internal/ocr` contract; this binary is the caller that
carries them for its own drain.

What it explicitly does not do: deploy itself (no chart, no IaC reference; the
satellite activation lives in the deploy chart, not here), run on a schedule
(one-shot, then exit), or fall back to another engine (a missing pin is a
startup error, never a quiet substitution).

## Exported surface

Package `main`; nothing is imported by other packages.

- `Config`, `loadImportConfig` — startup configuration from the environment.
- `dirSource`, `newDirSource` — `collector.Source` adapter: one generation per
  distinct artifact, identity from content SHA-256.
- `drainOnce` — one-shot commit loop over the source.
- `buildEngine` — pinned backend verification.
- `runSeedCommand`, `seedComponent`, `parseSeedArgs` (`seed.go`) plus
  `enginePayloadForPlatform`, `seedEnginePayload` (`engine.go`) — the
  satellite seed branch: copy the caller, the installed manifest (stamped
  with the digest-pinned seed image), and the pinned tesseract engine
  payload (`engine/` with `bin/` + flat `lib/` + `tessdata/`, every file
  SHA-256-verified during a streaming copy, plus `pin-manifest.yaml` and
  the musl loader path file `lib-path`).
- `serveSDKStdio`, `captureCommitter` (`sdkstdio.go`) and `claimInstruments`
  (`telemetry.go`) — the satellite claim adapter: one host claim from stdin,
  canonical `eshu-sdk/otel.BootstrapCollector` telemetry wiring, existing
  verification plus the untouched drain, grant-checked commit into the SDK
  ack with live `Result.Telemetry` relay, served against the embedded
  manifest (`manifest.yaml` compiled into the caller).

See `doc.go` for the full godoc contract.

## Satellite activation

The seed image (root `Dockerfile`, pins under
[Seed image pins](#seed-image-pins)) carries the caller at
`/usr/local/bin/collector` (plus the legacy
`/usr/local/bin/eshu-collector-document-import` and `/collector` symlinks)
and the component manifest at `/manifest.yaml`. The activation chart runs
`/collector seed --dest <runtimeDir> --image-ref <seed.image>` as a seed
init container, then launches `<runtimeDir>/collector --sdk-stdio` per
claim through the component-extension host.

- `seed` writes `<dest>/collector` (executable),
  `<dest>/manifest.yaml` (seed image stamped in), and `<dest>/engine/`
  (`bin/tesseract`, every `ESHU_DOC_IMPORT_TESSERACT_LIBRARIES` pin flat
  under `lib/`, `tessdata/eng.traineddata`, plus `pin-manifest.yaml` and
  the musl loader path file `lib-path`), failing closed on any reference
  that is not digest-pinned (`repo@sha256:<64 hex>`) and removing the
  destination on any copy or digest failure, so no partial payload survives.
  The env pins move to the runtime dir at the IaC step; the seed writes
  exactly the pinned set (no seeded file unpinned, no pin unseeded).
- `--sdk-stdio` reads one bounded host claim, verifies the environment and
  engine pins exactly like the one-shot path, drains the activation
  artifact dir, and acks `complete` (facts), `unchanged` (empty drain), or
  `terminal` (deterministic grant denial). Facts are bound to the claimed
  scope and generation on the wire; content identity (stable key, payload)
  travels unchanged. The durable commit stays host-side. The claim path
  serves the embedded manifest, so `/manifest.yaml` stays only as the seed
  source inside the seed image.
- Grant source is the activation registry (`ESHU_COMPONENT_HOME`), which
  the chart reconcile populates before install. An unreadable or empty
  grant set denies core-owned emission fail-closed, mirroring the host's
  emission recheck. No new environment variables were added for either
  branch.

See `doc.go` for the full godoc contract.

## Seed image pins

`manifest.yaml` pins one seed image per platform by content digest. The
current pins were published on 2026-12-25 from the seed Dockerfile that
became this repository's root `Dockerfile`, before the repository was split
out, with the `EXPECT_*` build args taken from
`specs/satellite-pins/ocr.<arch>.json`. Every in-image gate passed (binary,
22-library set, model, engine version `5.5.0`):

| Platform | Image digest |
| --- | --- |
| `linux/amd64` | `sha256:1f5c4b85319aad295045b5fefe7a22f996716a07bbf387d1160b22d24e00e1d6` |
| `linux/arm64` | `sha256:027266a23356c9d446ec54a304660326062ee240034e4725113af18a44e21617` |

The image build copies `manifest.yaml` in, so an image cannot carry its own
digest. Only the repository file and the copies `collector seed` stamps at
deploy time carry the authoritative pin. Do not rebuild after the pin fill:
a rebuild voids the recorded digests. A rebuild re-pins `manifest.yaml` and
this table in the same commit; `manifest_test.go` verifies the pin shape
(this repository's image, a full non-zero `sha256` digest, one entry per
platform) and asserts that `manifest.yaml` and this table record the exact
same digest per platform.

## Dependencies

- `internal/ocr` — extraction and redaction; envelopes are projected to SDK facts unchanged via the local `sdkFactFromEnvelope` adapter.
- `internal/ocr/tesseract` — the only engine backend; pinned binary, libraries, and model digest, verified at startup.
- `internal/preflight/picture` — metadata-only image preflight, reached transitively through `ocr.Extract`.
- `eshu-sdk/collector` (`componentgrant`, `stdio`), `eshu-sdk/factschema` (`docfacts`), `eshu-sdk/otel`,
  `eshu-sdk/runtimecontract/{buildinfo,scope,telemetrycontract}` — wire
  protocol, read-only fail-closed producer-grant and manifest validation,
  documentation payloads and deterministic stable IDs, canonical OpenTelemetry
  bootstrap, scope, and build metadata contracts.

## Configuration

| Variable | Required when enabled | Role |
| --- | --- | --- |
| `ESHU_DOC_IMPORT_ENABLED` | — | Case-insensitive `true` opts in; anything else refuses the claim in `--sdk-stdio` mode with exit 1 (`reason="collector_disabled"`). |
| `ESHU_COMPONENT_HOME` | yes | Registry home holding `registry.json` with live producer grants; missing or unreadable grants produce a terminal `grant_denied` result. |
| `ESHU_DOC_IMPORT_TIER` | yes | Must be exactly `qa`: QA-tier-only engine injection (QA tier). |
| `ESHU_DOC_IMPORT_ARTIFACT_DIR` | yes | Absolute directory of reviewed image files. |
| `ESHU_DOC_IMPORT_TESSERACT_BINARY_PATH` | yes | Absolute tesseract path; never resolved via PATH. |
| `ESHU_DOC_IMPORT_TESSERACT_BINARY_SHA256` | yes | Pinned hex digest of the binary. |
| `ESHU_DOC_IMPORT_TESSERACT_LIBRARIES` | yes | `path=digest` pins, `;`-separated; at least one. |
| `ESHU_DOC_IMPORT_TESSERACT_TESSDATA_DIR` | yes | Absolute tessdata directory. |
| `ESHU_DOC_IMPORT_TESSERACT_MODEL_SHA256` | yes | Pinned hex digest of `eng.traineddata`. |
| `ESHU_DOC_IMPORT_TESSERACT_ENGINE_VERSION` | yes | Reviewed release, e.g. `5.5.0`. |
| `ESHU_DOC_IMPORT_SCOPE_PREFIX` | no | Default `document-import-ocr`. |
| `ESHU_DOC_IMPORT_SOURCE_SYSTEM` | no | Default `document_import`. |
| `ESHU_DOC_IMPORT_MAX_ARTIFACTS` | no | Per-run artifact bound; default 1024, must stay positive. |

Digests accept an optional `sha256:` prefix. Caps come from the pinned
`tesseract` defaults; raising one needs a design update.

## Telemetry

`--sdk-stdio` initializes OpenTelemetry through
`github.com/eshu-hq/eshu-sdk/otel.BootstrapCollector` and wires live
`rt.Meter`, `rt.Tracer`, and canonical `rt.Logger` into both the claim
lifecycle and the pinned `tesseract` engine (`buildEngine`):

- **Trace context:** Extracted from `req.TraceContext` (`trace_context` on
  the stdio request) with `TRACEPARENT` / `TRACESTATE` environment fallback.
  Optional OTLP span export uses `OTEL_EXPORTER_OTLP_*` with bounded
  non-fatal shutdown (`500ms` default) under `context.WithoutCancel`.
- **Metrics (`eshu_dp_ocr_*`, aligned with `manifest.yaml`):** Recorded into
  the in-process `ManualReader` and relayed to the host in
  `collector.Result.Telemetry`:
  - Collector-level: `eshu_dp_ocr_claims_total`,
    `eshu_dp_ocr_claim_duration_seconds` (explicit seconds buckets),
    `eshu_dp_ocr_artifacts_scanned_total`, `eshu_dp_ocr_facts_emitted_total`.
  - Engine-level (`internal/ocr/tesseract`): `eshu_dp_ocr_recognitions_total`,
    `eshu_dp_ocr_recognition_duration_seconds` (explicit seconds buckets),
    `eshu_dp_ocr_engine_peak_rss_bytes` (explicit bytes buckets),
    `eshu_dp_ocr_extractions_total`, `eshu_dp_ocr_redacted_regions_total`.
  - If attaching `Result.Telemetry` pushes the encoded stdout JSON past
    `MaxResultBytes` (`4 MiB`), telemetry is dropped first with a bounded
    canonical `WARN` on `stderr` so facts survive.
- **Spans:** Real bracketed spans `ocr.claim` -> `ocr.scan` and
  `ocr.extract` -> `ocr.recognize`, parented to the extracted host W3C trace
  context and marked `codes.Error` on failure and grant-denial paths.
- **Logs (`stderr` only):** Canonical JSON via `telemetrycontract` carrying
  `trace_id`/`span_id` and closed-set `reason`/`outcome` codes. `stdout` is
  strictly the single JSON `collector.Result`. Raw file paths, document text,
  hostile request inputs, and OTLP credentials are never written to `stderr`,
  `stdout`, metrics, or spans.

See `docs/reference/telemetry.md` for the full metric, span, and safety
contract.

## Gotchas / invariants

- Disabled means zero commits: `--sdk-stdio` refuses the claim with exit 1
  (`reason="collector_disabled"`), and the binary emits nothing until enabled
  with an artifact directory, live producer grants, and every engine pin.
- One generation per distinct content hash: duplicate bytes commit once, and
  re-runs over identical bytes name the same generation.
- Symlinks, directories, devices, oversize files, and entries past the cap
  are skipped and counted, never committed and never fatal.
- A cancelled context stops the drain before the next commit: committed
  generations stay committed, unstarted ones never begin.
- Non-image files commit the honest skipped observation the `ocr` package
  already emits; the engine is never invoked for them.
- Artifact file names persist verbatim in the document `Title` and in scope
  metadata (`artifact_name`); only the source URI passes through the
  redacting `safeSourceURI`. Use inert file names: redaction applies to file
  contents, not to names.
- A file rewritten between scan and drain fails the run instead of committing
  under a stale content identity.
- Hosted activation stays disabled: this wiring does not turn on any
  deployment stage by itself.

## Related docs

- Repository overview: `README.md`.
- Telemetry reference: `docs/reference/telemetry.md`.
- OCR extraction contract: `internal/ocr/README.md` and `internal/ocr/tesseract/README.md`.
