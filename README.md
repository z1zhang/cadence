# Cadence · 月律

Personal lifecycle ledger: track digital subscriptions and physical
equipment — what you pay, what renews next, and what a phone or laptop
really costs you per day.

- **Stack**: Go 1.26 (Chi, pgx, GORM, golang-migrate) · PostgreSQL · React 19 + TypeScript
- **Architecture**: modular monolith, workspace-first, API-first
- **Name**: Cadence (English) · 月律 (Chinese); identifiers use lowercase `cadence`

## Quick start (dev)

Prerequisites: Go 1.26+, Node 22+, a PostgreSQL 13+ server.

```sh
# 1. One-time: create the dedicated role + database (needs admin creds)
ADMIN_DATABASE_URL=postgres://postgres:<pw>@<host>:5432/postgres \
CADENCE_DB_PASSWORD=<random-hex> \
  go run ./scripts/bootstrap

# 2. Configure (gitignored; the legacy SUBTRACK_* prefix still works)
echo "CADENCE_DATABASE_URL=postgres://cadence:<pw>@<host>:5432/cadence?sslmode=disable" > .env

# 3. Migrate
go run ./cmd/migrate up

# 4. Run
go run ./cmd/api          # listens on :8080, GET /healthz
```

The frontend lives in `web/` (Vite dev server proxies `/api` to `:8080`):

```sh
cd web && npm install && npm run dev
```

## Commands

```sh
make test              # unit tests
make test-integration  # needs CADENCE_DATABASE_URL (real PostgreSQL)
make lint              # golangci-lint
make build             # binaries into bin/
make generate          # regenerate frontend types from api/openapi.yaml
```

## Layout

```
cmd/api          HTTP server (mounts every domain module)
cmd/worker       background loops only (reminders, billing, rate sync)
cmd/migrate      migration runner
internal/<domain>  one package per domain (domain/repository/service/handler
                   for write-heavy domains, single file for reference data)
db/migrations    schema source of truth (golang-migrate)
api/openapi.yaml API contract; `npm run generate` builds the TS client types
web/             React app
pkg/             money + recurrence primitives
```

## Deployment

Single image (`Dockerfile`) runs migrations on boot, then serves the API and
the built SPA. `compose.yaml` brings up the app plus PostgreSQL:
`docker compose up -d --build`.
