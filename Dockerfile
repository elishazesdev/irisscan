# syntax=docker/dockerfile:1
FROM golang:1.27.5-alpine AS build

# Build stamp injected into internal/buildinfo (page footer + /v1/status).
# .git is dockerignored, so the host must pass them — see compose.yaml.
ARG VERSION=dev
ARG GIT_SHA=unknown
ARG BUILT_AT=unknown

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build \
        -trimpath \
        -ldflags="-s -w \
            -X github.com/elishazesdev/irisscan/internal/buildinfo.Version=${VERSION} \
            -X github.com/elishazesdev/irisscan/internal/buildinfo.GitSHA=${GIT_SHA} \
            -X github.com/elishazesdev/irisscan/internal/buildinfo.BuiltAt=${BUILT_AT}" \
        -o /out/irisscan ./cmd/irisscan

FROM alpine:3.25 AS runtime

ARG VERSION=dev
LABEL org.opencontainers.image.version="$VERSION"

RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S app \
 && adduser -S -D -H -G app app

WORKDIR /app

COPY --from=build --chown=app:app /out/irisscan /app/irisscan
# AGPL-3.0 §5: the license text ships with the binary.
COPY --from=build --chown=app:app /src/LICENSE /app/LICENSE

USER app

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/irisscan"]
