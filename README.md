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

<!-- TODO: screenshot of the registry and of a pod passport -->

## Quick start

```sh
cp .env.example .env      # then fill it in — see Configuration
make dev                  # docker compose up --build
```

The site listens on `http://127.0.0.1:${APP_PORT:-8080}`.

## Configuration

All secrets live in `.env` and are injected into `config.example.yaml` through
`${VAR}` expansion — nothing sensitive is committed.

| Variable | Notes |
|---|---|
| `SECRET_API_KEY` | **Required in release mode.** The session cookie is only HMAC-signed, so this key is the whole cost of forgery; the server refuses to start below 32 bytes. Generate your own: `openssl rand -base64 32` |
| `RPC_URL`, `RPC_WS_URL`, … | Execution and websocket endpoints |
| `GRAPHQL_URL` | IRIS subgraph endpoint |
| `POSTGRES_*` | Database connection |
| `API_ADDRESS` | Bind address, e.g. `0.0.0.0:8080` |

The full list is in `.env.example`; the schema and every default are in
`config.example.yaml`.

## Healthcheck

`GET /healthz` → `200 ok`. Registered in every mode, including release, where
the JSON `/v1` contract is not exposed. The Docker image ships a `HEALTHCHECK`
against it.

## Development

```sh
make test    # go test ./...
make lint    # go vet ./...
make build   # go build with the build stamp injected
```

Templates and static assets are read from disk in dev and embedded in release,
so view edits show up without a restart while `Mode != release`.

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
