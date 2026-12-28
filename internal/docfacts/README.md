# internal/docfacts

Typed documentation fact envelopes, deterministic `StableID` helpers backed by
`github.com/eshu-hq/eshu-sdk/factschema/identity`, payload encoders backed by
`github.com/eshu-hq/eshu-sdk/factschema`, and wire projection to
`github.com/eshu-hq/eshu-sdk/collector.Fact`.

Covers the two documentation fact kinds emitted by the document-import OCR
collector:

- `documentation_document` (`1.0.0`)
- `documentation_section` (`1.1.0`)
