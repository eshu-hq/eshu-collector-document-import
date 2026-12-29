# Contributing to eshu-collector-document-import

`eshu-collector-document-import` is the standalone pure-Go (`CGO_ENABLED=0`)
OCR document-import satellite collector for Eshu.

## Prerequisites

- Go matching the version declared in `go.mod`
- Docker (only required for `scripts/prove-ocr-sandbox.sh` and seed image builds)

## Local Verification

Run the full local CI parity suite before pushing:

```bash
make ci
```

Individual targets:

- `make vet` — `go vet ./...`
- `make lint` — `golangci-lint` (v2.13.0) + `gofumpt` formatting diff
- `make tidy-check` — `go mod tidy -diff` and clean `go.mod` / `go.sum`
- `make file-cap` — enforces the `<= 500` lines per `.go` file cap
- `make dir-cap` — enforces `<= 40` non-test `.go` files per directory
- `make boundary` — runs `depguard_test.go` module, GA pin, SPDX, and cap gates
- `make build` — pure-Go (`CGO_ENABLED=0`) build
- `make test` / `make race` / `make coverage` — unit tests, race detector, and
  75% coverage floor
- `make apk-floors` — verifies pinned Alpine package floors in both Dockerfiles

## Repository Rules

1. **Pure-Go satellite boundary:** Zero imports of `github.com/eshu-hq/eshu`,
   database drivers, CGO, or tree-sitter. All `github.com/eshu-hq/eshu-*`
   module pins must be GA semver releases (`vX.Y.Z`) with zero `replace`
   directives.
2. **SPDX & file caps:** Every `.go` file must begin with
   `// SPDX-License-Identifier: MIT` and stay at or below 500 lines. No
   `//nolint` directives.
3. **Telemetry & privacy:** Follow [docs/reference/telemetry.md](docs/reference/telemetry.md).
   Keep `stdout` strictly single-document JSON `collector.Result`, emit
   canonical JSON logs on `stderr` only, enforce closed-set allowlists on all
   metric labels and span attributes, and never echo raw file paths, document
   text, hostile request inputs, or credentials.
4. **Package docs:** Keep each package's `doc.go` and `README.md` aligned with
   its contract.
