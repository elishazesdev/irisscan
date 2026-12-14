# syntax=docker/dockerfile:1
FROM golang:1.27.5-alpine AS build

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

COPY --from=build --chown=app:app /src/views /app/views
COPY --from=build --chown=app:app /src/static /app/static
COPY --from=build --chown=app:app /src/migrations /app/migrations
ARG CONFIG_FILE=config.example.yaml
COPY --from=build --chown=app:app /src/${CONFIG_FILE} /app/config.yaml

USER app

ENV APP_PORT=8080
EXPOSE ${APP_PORT}

HEALTHCHECK --interval=30s --timeout=3s --start-period=60s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${APP_PORT}/healthz" || exit 1

ENTRYPOINT ["/app/irisscan"]

FROM migrate/migrate:v4.18.1 AS migrations
COPY --from=build /src/migrations /migrations
ENTRYPOINT ["migrate", "-path=/migrations"]
