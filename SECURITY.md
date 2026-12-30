# Security Policy

## Supported Versions

Security fixes target the latest tagged release and `main`.

| Version | Supported |
| ------- | --------- |
| Latest  | Yes       |
| Older   | No        |

## Reporting a Vulnerability

Do not open a public GitHub issue for security problems.

1. Use [GitHub private vulnerability reporting](https://github.com/eshu-hq/eshu-collector-document-import/security/advisories/new) or follow the [organization security policy](https://github.com/eshu-hq/.github/blob/main/SECURITY.md).
2. Include impact, reproduction steps, affected components, and any suggested mitigation.

## Security Expectations for `eshu-collector-document-import`

- On the `--sdk-stdio` claim path, logs (`stderr`), metric labels, and span
  attributes never carry document or OCR text, file paths, or OTLP endpoints or
  credentials. `stdout` carries only the single `collector.Result`, whose facts
  hold the OCR text left after redaction.
- Redaction runs before documentation facts are built and withholds text that
  looks like a password, key, token, or personal data. It is rule-based and
  has documented gaps; see
  [internal/ocr/SECRET_RUNS.md](internal/ocr/SECRET_RUNS.md#limits) and the
  limits in [internal/ocr/README.md](internal/ocr/README.md). Review artifacts
  before import.
- Artifact file names are kept verbatim in the document title and the
  `artifact_name` scope metadata. Redaction applies to file contents, not to
  names, so use inert file names.
- Tesseract runs only as the pinned binary, libraries, and `eng.traineddata`
  whose SHA-256 digests the operator supplies. A mismatch is a startup error;
  there is no fallback to an unpinned engine.
- Each OCR run is a bounded subprocess: no shell, no `PATH` lookup, a scrubbed
  environment, a private `0700` working directory, a deadline, and capped
  stdout and stderr. On Linux the child also gets an address-space limit
  (`RLIMIT_AS`) and the deadline kills its whole process group.
- The OCR path needs no network. The sandbox proof
  (`scripts/prove-ocr-sandbox.sh`) runs the engine under `--network none
  --read-only --cap-drop ALL --security-opt no-new-privileges`, and deployments
  should apply the same isolation. The only outbound traffic the binary makes
  is optional OTLP export when `OTEL_EXPORTER_OTLP_*` is set.
- Core-owned fact emission requires live producer grants from
  `$ESHU_COMPONENT_HOME/registry.json`; an unreadable or empty grant set
  denies emission.
- Never commit credentials, tokens, private keys, or real customer documents
  to the repository or tests. Test fixtures use synthetic secrets only.
