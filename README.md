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

# 4. Create a login user (public registration is disabled)
go run ./cmd/createuser -username admin -password 'change-me-1'

# 5. Run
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
cmd/createuser   create an account + personal workspace from the CLI
internal/<domain>  one package per domain (domain/repository/service/handler
                   for write-heavy domains, single file for reference data)
db/migrations    baseline schema plus versioned follow-up migrations
api/openapi.yaml API contract; `npm run generate` builds the TS client types
web/             React app
pkg/             money + recurrence primitives
deploy/          Docker Compose, image build script, 1Panel app package
```

## Deployment

The single image (`Dockerfile`) applies all pending migrations on boot, then
serves the API and the built SPA. `db/migrations/0001_init.up.sql` is the base
schema; later changes such as `0002_user_login_username` are applied by the
same startup migration step.

- Full stack (app + PostgreSQL): `cd deploy && cp .env.example .env`, fill in
  the values, then `docker compose up -d --build`.
- 1Panel: import `deploy/1panel` as a local app and follow its README.
- Build and push the image: `bash deploy/build.sh v1.0.0`.
