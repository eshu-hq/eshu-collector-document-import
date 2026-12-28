# Seed image for the document-import OCR satellite collector.
#
# Layout:
#   /usr/local/bin/collector                          caller (canonical SDK path)
#   /usr/local/bin/eshu-collector-document-import     symlink (legacy ENTRYPOINT path)
#   /collector                                        symlink (chart-default seed init command)
#   /manifest.yaml                                    component manifest copy
#   /usr/bin/tesseract, /usr/share/tessdata/...      pinned engine (unchanged satellite runtime)
#
# All four EXPECT_* build args are required; values come from
# specs/satellite-pins/ocr.<arch>.json.

# caller: pure-Go (CGO_ENABLED=0) statically linked document-import caller.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:e48d0fb2a2d1aa6959b08cc4424ac6ec0f166af3812b6beec13b56dfc401c674 AS caller
ARG TARGETARCH
ARG ESHU_VERSION=dev
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build \
    -trimpath \
    -buildvcs=false \
    -ldflags="-s -w -buildid= -X github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo.Version=${ESHU_VERSION}" \
    -o /go-bin/collector \
    ./cmd/collector-document-import

# runtime: pinned engine plus the seed vehicle. The apk floors below are the
# fail-closed drift guard scripts/verify-apk-floors.sh checks with
# --dockerfile; the exact pins live in specs/satellite-pins/ocr.<arch>.json
# and the RUN digest gate enforces them. This stage MUST stay last.
FROM alpine:3.21@sha256:48b0309ca019d89d40f670aa1bc06e426dc0931948452e8491e3d65087abc07d AS runtime
ARG EXPECT_BINARY_SHA256
ARG EXPECT_LIBS_SHA256
ARG EXPECT_MODEL_SHA256
ARG EXPECT_ENGINE_VERSION
RUN apk add --no-cache \
        "tesseract-ocr>=5.5.0-r0" "tesseract-ocr-data-eng>=5.5.0-r0" \
        "leptonica>=1.84.1-r0" "libwebp>=1.4.0-r0" "libwebpmux>=1.4.0-r0" \
        "libsharpyuv>=1.4.0-r0" "musl>=1.2.5-r12" "libgcc>=14.2.0-r4" \
        "libgomp>=14.2.0-r4" "libstdc++>=14.2.0-r4" "giflib>=5.2.2-r2" \
        "libjpeg-turbo>=3.0.4-r0" "libpng>=1.6.59-r0" "tiff>=4.7.2-r0" \
        "zlib>=1.4-r0" "zstd-libs>=1.6.0-r1" \
        "musl-utils>=1.2.5-r12" \
        "busybox>=1.37.0-r15" "busybox-binsh>=1.37.0-r15" "ssl_client>=1.37.0-r15" \
        "libssl3>=3.3.7-r2" "libcrypto3>=3.3.7-r2"
# Seed vehicle: one binary, three paths.
COPY --from=caller --chmod=755 /go-bin/collector /usr/local/bin/collector
RUN ln -s /usr/local/bin/collector /usr/local/bin/eshu-collector-document-import \
    && ln -s /usr/local/bin/collector /collector
# Installed manifest for the seed subcommand and inspection.
COPY manifest.yaml /manifest.yaml
# Build-time digest gate over the binary, the runtime shared-object set,
# and the model.
RUN set -eu; \
    [ -n "${EXPECT_BINARY_SHA256:-}" ] || { echo "GATE FAIL: EXPECT_BINARY_SHA256 build arg is required (see specs/satellite-pins/ocr.<arch>.json)" >&2; exit 1; }; \
    [ -n "${EXPECT_LIBS_SHA256:-}" ] || { echo "GATE FAIL: EXPECT_LIBS_SHA256 build arg is required (see specs/satellite-pins/ocr.<arch>.json)" >&2; exit 1; }; \
    [ -n "${EXPECT_MODEL_SHA256:-}" ] || { echo "GATE FAIL: EXPECT_MODEL_SHA256 build arg is required (see specs/satellite-pins/ocr.<arch>.json)" >&2; exit 1; }; \
    [ -n "${EXPECT_ENGINE_VERSION:-}" ] || { echo "GATE FAIL: EXPECT_ENGINE_VERSION build arg is required (see specs/satellite-pins/ocr.<arch>.json)" >&2; exit 1; }; \
    got="$(sha256sum /usr/bin/tesseract | awk '{print $1}')"; \
    [ "${got}" = "${EXPECT_BINARY_SHA256}" ] || { echo "GATE FAIL: tesseract sha256:${got} != pinned ${EXPECT_BINARY_SHA256}; re-record specs/satellite-pins" >&2; exit 1; }; \
    got="$(sha256sum /usr/share/tessdata/eng.traineddata | awk '{print $1}')"; \
    [ "${got}" = "${EXPECT_MODEL_SHA256}" ] || { echo "GATE FAIL: eng.traineddata sha256:${got} != pinned ${EXPECT_MODEL_SHA256}; re-record specs/satellite-pins" >&2; exit 1; }; \
    reported="$(tesseract --version 2>/dev/null | head -n 1)"; \
    [ "${reported}" = "tesseract ${EXPECT_ENGINE_VERSION}" ] || { echo "GATE FAIL: binary reports '${reported}', configured '${EXPECT_ENGINE_VERSION}'" >&2; exit 1; }; \
    linked="$(ldd /usr/bin/tesseract | awk '{ if ($2 == "=>") print $3; else print $1 }' | xargs -n1 readlink -f | LC_ALL=C sort -u)"; \
    [ -n "${linked}" ] || { echo "GATE FAIL: ldd resolved no libraries for /usr/bin/tesseract" >&2; exit 1; }; \
    extra="$(apk info -L libssl3 libcrypto3 2>/dev/null | grep -E '\.so(\.[0-9]+)*$' | xargs -n1 readlink -f | LC_ALL=C sort -u)"; \
    [ -n "${extra}" ] || { echo "GATE FAIL: apk listed no shared objects for the floored-but-unlinked packages (libssl3 libcrypto3)" >&2; exit 1; }; \
    libs="$(printf '%s\n%s\n' "${linked}" "${extra}" | LC_ALL=C sort -u | xargs sha256sum | awk '{print $2" "$1}' | LC_ALL=C sort)"; \
    printf 'pinned runtime libraries:\n%s\n' "${libs}"; \
    got="$(printf '%s\n' "${libs}" | sha256sum | awk '{print $1}')"; \
    [ "${got}" = "${EXPECT_LIBS_SHA256}" ] || { echo "GATE FAIL: library set sha256:${got} != pinned ${EXPECT_LIBS_SHA256}; re-record specs/satellite-pins" >&2; exit 1; }; \
    echo "GATE PASS: ocr satellite pins hold (binary, ${EXPECT_ENGINE_VERSION}, model, $(printf '%s\n' "${libs}" | wc -l) libraries)"
LABEL org.opencontainers.image.source="https://github.com/eshu-hq/eshu-collector-document-import"
USER 65532:65532
WORKDIR /data
ENTRYPOINT ["/usr/local/bin/collector"]
