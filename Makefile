# Local CI parity for github.com/eshu-hq/eshu-collector-document-import.
GO ?= go
GOLANGCI_LINT_VERSION ?= v2.13.0

export CGO_ENABLED := 0

.PHONY: build test race coverage vet lint tidy-check file-cap dir-cap boundary apk-floors pre-push ci

build:
	$(GO) build ./...

test:
	$(GO) test -count=1 ./...

race:
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

coverage:
	@tmp=$$(mktemp); trap 'rm -f "$$tmp"' EXIT; \
	$(GO) test -count=1 -coverprofile="$$tmp" ./... && \
	total=$$($(GO) tool cover -func="$$tmp" | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}'); \
	echo "Total coverage: $${total}% (floor: 75%)"; \
	awk -v cov="$$total" 'BEGIN { exit (cov + 0 < 75.0) ? 1 : 0 }'

vet:
	$(GO) vet ./...

lint:
	$(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...
	@tmp=$$(mktemp); trap 'rm -f "$$tmp"' EXIT; \
	$(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) fmt --diff ./... > "$$tmp" || true; \
	if [ -s "$$tmp" ]; then cat "$$tmp"; exit 1; fi

tidy-check:
	$(GO) mod tidy -diff
	git diff --exit-code -- go.mod go.sum

file-cap:
	@over=$$(find . -name '*.go' -not -path './vendor/*' -not -path './testdata/*' -not -path '*/testdata/*' -exec wc -l {} + | awk '$$1 > 500 && $$2 != "total" {print}'); \
	if [ -n "$$over" ]; then echo "$$over"; echo "FAIL: .go files over 500 lines"; exit 1; fi

dir-cap:
	@over=$$(find . -name '*.go' -not -name '*_test.go' -not -path './vendor/*' -not -path './testdata/*' -not -path '*/testdata/*' -exec dirname {} \; | sort | uniq -c | awk '$$1 > 40 {print}'); \
	if [ -n "$$over" ]; then echo "$$over"; echo "FAIL: directories over 40 non-test .go files"; exit 1; fi

boundary:
	$(GO) test -count=1 -run 'TestNoCoreModuleImports|TestGAEshuPins|TestNoDatabaseDriverOrTreeSitterImports|TestDirectoryCap40NonTestGoFiles|TestFileCap500LinesAndSPDXHeaders' .

apk-floors:
	bash scripts/verify-apk-floors.sh --dockerfile Dockerfile
	bash scripts/verify-apk-floors.sh --dockerfile docker/satellites/ocr/Dockerfile

pre-push: vet lint tidy-check file-cap dir-cap boundary build test

ci: vet lint tidy-check file-cap dir-cap boundary build test race coverage apk-floors
