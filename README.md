# IRIS SCAN

[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](./LICENSE)

> **Unofficial.** An independent, read-only explorer for the IRIS protocol.
> Not built, run or endorsed by the IRIS team.

IRIS SCAN indexes IRIS loan events into PostgreSQL and serves them as a
server-rendered site: a live pod registry, a full loan passport per pod, and
the ledger journal behind every posting.

- **Read-only.** The service never signs, never writes to the chain and never
  touches user funds. It only reads logs and serves HTML/JSON.
- **No JS framework.** Go templates + htmx + Tailwind, streamed over SSE.

## Quick start

Requirements: Docker with Compose v2

```sh
cp .env.example .env        # 1. copy the documented template
# 2. edit .env — exactly three values are required:
#      RPC_URL           your Ethereum mainnet JSON-RPC endpoint
#      SECRET_API_KEY    openssl rand -base64 32
#      POSTGRES_PASSWORD letters/digits/hyphens
docker compose up -d --build # 3. build and start
```

The site listens on `http://127.0.0.1:8080` (`APP_PORT` in `.env`).

Verify and follow along:

```sh
docker compose ps           # app: healthy, migrations: exited (0)
docker compose logs -f app  # contract verification + backfill progress
```

> **First run note:** on an empty database the indexer backfills from the IRIS
> deployment block (26348673). With a free/public RPC this takes a while and
> may hit rate limits; the site serves whatever is indexed so far.

### What each file does

| File | Role |
|---|---|
| `.env` (from `.env.example`) | All secrets and per-machine values. Gitignored. |
| `config.example.yaml` | The full application schema, committed, heavily commented. Baked into the image; every `${VAR}` in it is expanded from `.env` at startup. |
| `compose.yaml` | The deploy itself: postgres → migrations → app. |
| `Dockerfile` | Multi-stage build: binary, migrations image, runtime. |

Rules of thumb:

- edited `.env` → `docker compose up -d` (recreates the container)
- edited `config.example.yaml` → `docker compose up -d --build` (it is baked
  into the image)
- never put secrets in `config.example.yaml` — it is committed; use `${VAR}`

## Configuration

All secrets live in `.env` and are injected into `config.example.yaml`
through `${VAR}` expansion — nothing sensitive is committed. Every variable
is documented inline in [`.env.example`](./.env.example); every config field
is documented inline in [`config.example.yaml`](./config.example.yaml).

| Variable | Notes |
|---|---|
| `RPC_URL` (+ `RPC_URL_2`, `RPC_WS_URL`) | Execution/websocket endpoints. At least one `https` RPC is required; the app verifies contract code against it at startup. |
| `SECRET_API_KEY` | **Required in release mode.** The session cookie is only HMAC-signed, so this key is the whole cost of forgery; the server refuses to start below 32 bytes. Generate your own: `openssl rand -base64 32` |
| `GRAPHQL_URL` | IRIS subgraph endpoint (a public default is provided). |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DATABASE` | Database credentials; Compose derives the connection URL from them automatically. |
| `APP_PORT` | Site port — host and container side at once. |
| `ENV` | `prod` (release) or `dev` (verbose, live template reload). |

## Healthcheck

`GET /healthz` → `200 ok`. Registered in every mode, including release, where
the JSON `/v1` contract is not exposed. The Docker image ships a `HEALTHCHECK`
against it, on `${APP_PORT}`.

## Development

```sh
make test    # go test ./...
make lint    # go vet ./...
make build   # go build with the build stamp injected
make css     # rebuild static/app.css with the bundled Tailwind binary
```

Templates and static assets are read from disk in dev and embedded in release,
so view edits show up without a restart while `Mode != release`.

Local containerized development uses `make dev`, which layers the private
`compose.dev.yaml` overlay (forces `ENV=dev`, mounts `./config.dev.yaml`,
`./views`, `./static` for live reload) on top of `compose.yaml`. Those two
overlay files are part of the maintainer's checkout, not of this repository.

## Project layout

```
cmd/irisscan/    entrypoint, config wiring, healthcheck CLI
internal/api/    HTTP layer: pages, HTMX partials, SSE stream, JSON /v1
internal/indexer/  event decoding and the pods snapshot reducer
internal/analytics/  ledger replay, pod card, journal
internal/balance/  accounting engine, valuation, IRIS math
internal/storage/  PostgreSQL
migrations/       SQL schema
views/            Go templates
static/           CSS, JS, icons
```

## License

Copyright (C) 2026 elishazesdev.

This project is licensed under the **GNU Affero General Public License v3.0 (`AGPL-3.0-only`)** — see the [LICENSE](./LICENSE) file for details.

You may use, study, modify and share it, commercially included. The condition
is that a modified version stays under AGPL-3.0 — and, per §13, that applies
to a modified instance you offer as a network service too: whoever runs it
must give their users the source. An unmodified instance needs nothing.
