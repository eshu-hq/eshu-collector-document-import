# internal/componentgrant

Read-only producer-grant reader and manifest validator for
`eshu-collector-document-import`.

Mirrors `eshu` `internal/component` grant semantics at extraction, read-only;
core remains authority.

## Key Invariants

- Reads only `$ESHU_COMPONENT_HOME/registry.json` (`{"grants": [...]}`),
  ignoring unknown top-level fields such as `components`. Never writes
  `registry.json`.
- Fails closed on every read failure (blank or `.` home, missing file,
  unreadable file, corrupt JSON) by returning zero grants.
- Closed governed-kind set: `documentation_document` (`1.0.0`) and
  `documentation_section` (`1.1.0`). Any other kind in `emittedFacts` or
  post-drain emission is denied.
- Closed `payloadSchemaRef` allowlist: empty or one of the two governed kind
  names (`documentation_document`, `documentation_section`).
- Exact grant predicates: `!Revoked`, `now.Before(ExpiresAt)` (strict; zero
  time and equality are expired), byte-equal `ProducerID`, normalized semver
  `Version` (optional leading `v`), `Scope` in manifest `collectorKinds`
  (blank never matches), `Kind == strings.TrimSpace(kind)`, exact string
  membership of `SchemaVersion` in `SchemaVersions`, union across grants.
