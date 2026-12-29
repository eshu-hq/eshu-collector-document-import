# Telemetry Reference

`eshu-collector-document-import` emits canonical OpenTelemetry metrics, traces,
and structured JSON logs on its `--sdk-stdio` satellite claim path via
`github.com/eshu-hq/eshu-sdk/otel.BootstrapCollector`.

The CLI `seed` and `--version` modes stay lightweight and do not initialize
OpenTelemetry providers.

## Bootstrap & Trace Context

On each `--sdk-stdio` invocation:

1. **Global OTEL silencing:** `otel.SetErrorHandler` (no-op) and
   `otel.SetLogger(logr.Discard())` are installed once so OpenTelemetry SDK
   internals can never echo raw endpoints, headers, or credentials to `stderr`.
2. **Trace extraction:** `sdkotel.BootstrapCollector` extracts W3C
   `traceparent` / `tracestate` from `req.TraceContext` (`trace_context` on the
   JSON request), falling back to the `TRACEPARENT` and `TRACESTATE`
   environment variables when absent.
3. **Optional OTLP span export:** Configured by standard `OTEL_EXPORTER_OTLP_*`
   variables (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL`,
   `OTEL_EXPORTER_OTLP_INSECURE`). When unset, no OTLP exporter is started.
4. **Cancel-safe collect & shutdown:** Both `rt.CollectTelemetry` and
   `rt.Shutdown` run under `context.WithoutCancel(ctx)` with a bounded default
   flush timeout (`500ms`, `sdkotel.DefaultCollectorShutdownTimeout`). Collection
   errors log via a bounded `WARN` reason code; `rt.Shutdown` is non-fatal and
   silenced by the installed no-op OTel error handler so telemetry teardown
   never fails a claim.

## Metrics (`eshu_dp_ocr_*`)

All metrics share the `eshu_dp_ocr_` prefix declared in `manifest.yaml`
(`spec.telemetry.metricsPrefix: eshu_dp_ocr_`), are collected via an in-process
`sdkmetric.ManualReader`, and are relayed to the host in
`collector.Result.Telemetry`.

| Metric | Type | Unit | Explicit Buckets | Closed-Set Labels |
| --- | --- | --- | --- | --- |
| `eshu_dp_ocr_claims_total` | Counter | `{claim}` | — | `outcome`: `complete`, `unchanged`, `grant_denied`, `error` |
| `eshu_dp_ocr_claim_duration_seconds` | Histogram | `s` | `0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120` | `outcome`: `complete`, `unchanged`, `grant_denied`, `error` |
| `eshu_dp_ocr_artifacts_scanned_total` | Counter | `{artifact}` | — | `disposition`: `accepted`, `skipped_irregular`, `skipped_oversize`, `skipped_duplicate`, `skipped_over_cap`, `unknown` |
| `eshu_dp_ocr_facts_emitted_total` | Counter | `{fact}` | — | `kind`: `documentation_document`, `documentation_section`, `other` |
| `eshu_dp_ocr_recognitions_total` | Counter | — | — | `outcome`: closed `tesseract.Outcome` set (`success`, `no_text`, `input_rejected`, `timeout`, `canceled`, `output_oversize`, `exec_failed`, `parse_failed`, `signaled`, `region_cap_exceeded`, `digest_mismatch`, `config_invalid`, `internal`) |
| `eshu_dp_ocr_recognition_duration_seconds` | Histogram | `s` | `0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20, 30, 60` | `outcome`: closed `tesseract.Outcome` set |
| `eshu_dp_ocr_engine_peak_rss_bytes` | Histogram | `By` | `16MiB, 32MiB, 64MiB, 128MiB, 256MiB, 512MiB, 1GiB, 2GiB` | — |
| `eshu_dp_ocr_extractions_total` | Counter | — | — | `status`: `completed`, `no_text`, `skipped`, `failed` |
| `eshu_dp_ocr_redacted_regions_total` | Counter | — | — | — |

### Post-Telemetry Result Byte Cap

`--sdk-stdio` enforces `MaxResultBytes` (`4 MiB` default) **after** attaching
`Result.Telemetry`. If attaching telemetry pushes the encoded JSON response
over budget:

1. `result.Telemetry` is dropped (`nil`).
2. A bounded canonical JSON `WARN` is logged to `stderr` with
   `reason="max_result_bytes_exceeded"`.
3. The result is re-encoded so drained documentation facts survive intact.
4. If the response still exceeds `MaxResultBytes` without telemetry, the
   invocation fails closed.

## Spans (`ocr.*`)

Spans bracket real work and inherit the extracted host W3C trace context:

```text
host span (traceparent)
└── ocr.claim
    ├── ocr.scan
    └── ocr.extract (per artifact)
        └── ocr.recognize (per image accepted by preflight)
```

- **Attributes:** Closed-set strings (`ocr.claim.outcome`, `status`, `outcome`,
  `ocr.format`), boolean (`ocr.process_started`), and numeric counts/sizes
  (`ocr.artifacts.*`, `ocr.generations`, `ocr.facts`, `ocr.source_bytes`,
  `ocr.input_bytes`, `ocr.pixels`, `ocr.peak_rss_bytes`, `ocr.stdout_bytes`,
  `ocr.stderr_bytes`, `ocr.region_count`, `ocr.redacted_region_count`).
- **Errors:** Every failure and grant-denial path sets `codes.Error` with a
  bounded closed-set reason or `tesseract.Outcome` description.

## Logging & Privacy Invariants

- **`stdout`:** Strictly one single-document JSON `collector.Result`. No log
  line or diagnostic text is ever written to `stdout`.
- **`stderr`:** Canonical JSON lines emitted via `telemetrycontract` carrying
  `service_name`, `service_namespace`, `severity_text`, `component`, and
  `runtime_role`, plus `trace_id` and `span_id` whenever an active claim span
  is in scope (pre-bootstrap fallback lines omit trace IDs).
- **Zero raw echo:** Raw file paths, filenames, artifact directory paths,
  document/OCR text, hostile request fields (such as `protocol_version`),
  OTLP endpoint URLs/userinfo, and raw `err.Error()` strings from
  `BootstrapCollector`, `RequireProtocol`, `os.Open`/`os.ReadDir`, or OCR
  subprocess execution are never logged to `stderr`, emitted in spans, or
  attached to metric labels.
