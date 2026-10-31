# syntax=docker/dockerfile:1.7
# Multi-stage, multi-arch build: docker buildx build --platform linux/amd64,linux/arm64 -f deploy/Dockerfile .

# ---- Stage 1: React frontend (built once on the build host's native arch) ----
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
# vite.config.ts writes to ../internal/httpapi/web/dist
RUN npm run build

# ---- Stage 2: Go server + CLI, cross-compiled (modernc sqlite is pure Go, no cgo) ----
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS gobuild
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=frontend /src/internal/httpapi/web/dist/ internal/httpapi/web/dist/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/spend ./cmd/spend && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go install -trimpath -ldflags="-s -w" github.com/benbjohnson/litestream/cmd/litestream@v0.5.17 && \
    (cp /go/bin/${TARGETOS}_${TARGETARCH}/litestream /out/litestream 2>/dev/null || cp /go/bin/litestream /out/litestream)

# ---- Runtime: Python 3.12 slim + uv for the PDF parsers, plus the Go binaries ----
FROM python:3.12-slim-bookworm AS runtime
COPY --from=ghcr.io/astral-sh/uv:0.8.24 /uv /usr/local/bin/uv

ENV UV_FROZEN=1 \
    UV_NO_DEV=1 \
    UV_PYTHON_DOWNLOADS=never \
    UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy \
    UV_CACHE_DIR=/tmp/uv-cache \
    PYTHONDONTWRITEBYTECODE=1

RUN groupadd --system --gid 1000 app && \
    useradd --system --uid 1000 --gid app --home-dir /app --shell /usr/sbin/nologin app

WORKDIR /app
# Server resolves the parsers relative to its working directory (./parsers).
COPY parsers/pyproject.toml parsers/uv.lock parsers/README.md parsers/
RUN uv sync --directory parsers --no-install-project
COPY parsers/src parsers/src
RUN uv sync --directory parsers && rm -rf /tmp/uv-cache

COPY --from=gobuild /out/server /out/spend /out/litestream /usr/local/bin/
COPY deploy/litestream.yml /etc/litestream.yml
COPY --chmod=0755 deploy/entrypoint.sh /usr/local/bin/entrypoint.sh

RUN mkdir -p /data && chown -R app:app /data /app/parsers

ENV ENV=production \
    HOST=0.0.0.0 \
    PORT=8080 \
    DB_PATH=/data/spending.db

USER app
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
    CMD ["python", "-c", "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8080/healthz', timeout=2).status == 200 else 1)"]

ENTRYPOINT ["entrypoint.sh"]
