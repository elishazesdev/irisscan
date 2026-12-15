.PHONY: up dev db down logs test lint build css

# Build stamp for internal/buildinfo (GET /v1/status).
# BUILT_AT is the commit time, not `date`: a stable value keeps the Docker
# build cache warm across rebuilds.
VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo dev)
GIT_SHA ?= $(shell git rev-parse --short=7 HEAD 2>/dev/null || echo unknown)
BUILT_AT ?= $(shell git log -1 --format=%cI 2>/dev/null || date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS = -X github.com/elishazesdev/irisscan/internal/buildinfo.Version=$(VERSION) \
	-X github.com/elishazesdev/irisscan/internal/buildinfo.GitSHA=$(GIT_SHA) \
	-X github.com/elishazesdev/irisscan/internal/buildinfo.BuiltAt=$(BUILT_AT)

# Public preset: local Docker deploy (works from a clean clone).
up:
	VERSION=$(VERSION) GIT_SHA=$(GIT_SHA) BUILT_AT=$(BUILT_AT) docker compose up -d --build

# Maintainer-only: layers the private compose.dev.yaml overlay (ENV=dev,
# config.dev.yaml, live views/static mounts) on top of compose.yaml.
dev:
	VERSION=$(VERSION) GIT_SHA=$(GIT_SHA) BUILT_AT=$(BUILT_AT) docker compose -f compose.yaml -f compose.dev.yaml up --build

db:
	docker compose up -d postgres

down:
	docker compose down

down-reset:
	docker compose down -v

logs:
	docker compose logs -f app

test:
	go test ./...

lint:
	go vet ./...

build:
	go build -ldflags "$(LDFLAGS)" ./...

css:
	./tailwindcss -i static/css/input.css -o static/app.css
