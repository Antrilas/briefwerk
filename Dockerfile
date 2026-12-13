# syntax=docker/dockerfile:1

# --- Weboberfläche (Svelte) -------------------------------------------------
FROM --platform=$BUILDPLATFORM node:26-alpine AS ui
WORKDIR /src/web/ui
COPY web/ui/package.json web/ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ui/ ./
RUN npm run build

# --- Go-Programm (statisch, ohne CGO) -------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/static/app ./web/static/app
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/briefwerk ./cmd/briefwerk \
 && mkdir -p /out/data

# --- Typst-CLI (statisch gelinkt, musl) -----------------------------------
FROM --platform=$BUILDPLATFORM alpine:3.25 AS typst
ARG TARGETARCH
# Typst-Version bewusst fest: neue Versionen können das Layout verändern.
ARG TYPST_VERSION=0.15.1
ARG TYPST_SHA256_AMD64=a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c
ARG TYPST_SHA256_ARM64=5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee
RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) arch=x86_64;  sha=$TYPST_SHA256_AMD64 ;; \
      arm64) arch=aarch64; sha=$TYPST_SHA256_ARM64 ;; \
      *) echo "Architektur $TARGETARCH nicht unterstützt" >&2; exit 1 ;; \
    esac; \
    wget -q -O /tmp/typst.tar.xz "https://github.com/typst/typst/releases/download/v${TYPST_VERSION}/typst-${arch}-unknown-linux-musl.tar.xz"; \
    echo "$sha  /tmp/typst.tar.xz" | sha256sum -c -; \
    tar -xJf /tmp/typst.tar.xz -C /tmp --strip-components=1; \
    install -m 0755 /tmp/typst /typst

# --- Laufzeit ------------------------------------------------------------
FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.title="Briefwerk" \
      org.opencontainers.image.description="DIN-5008-Briefe als PDF/A – mit Adressbuch, Vorlagen und Serienbrief" \
      org.opencontainers.image.licenses="MIT"
COPY --from=build /out/briefwerk /app/briefwerk
COPY --from=typst /typst /app/typst
COPY --from=build --chown=65532:65532 /out/data /data
ENV BRIEFWERK_ADDR=:8080 \
    BRIEFWERK_DATA=/data \
    BRIEFWERK_TYPST=/app/typst \
    TZ=Europe/Berlin \
    GOMEMLIMIT=48MiB
VOLUME /data
EXPOSE 8080
USER 65532:65532
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 CMD ["/app/briefwerk", "healthcheck"]
ENTRYPOINT ["/app/briefwerk"]
CMD ["serve"]
