# SubTrack

Personal subscription management: track digital services and recurring
spending — what you subscribe to, what it really costs, what renews next.

- **Stack**: Go (Chi, pgx, sqlc, golang-migrate) · PostgreSQL · React + TypeScript
- **Architecture**: Modular Monolith, Workspace-first, API-first
- **Stage**: Phase 1 in progress (Personal Edition)

## Quick start (dev)

Prerequisites: Go 1.26+, Node 22+, a PostgreSQL 13+ server.

```sh
# 1. One-time: create the dedicated role + database (needs admin creds)
ADMIN_DATABASE_URL=postgres://postgres:<pw>@<host>:5432/postgres \
SUBTRACK_DB_PASSWORD=<random-hex> \
  go run ./scripts/bootstrap

# 2. Configure (gitignored)
echo "SUBTRACK_DATABASE_URL=postgres://subtrack:<pw>@<host>:5432/subtrack?sslmode=disable" > .env

# 3. Migrate
go run ./cmd/migrate up

# 4. Run
go run ./cmd/api          # listens on :8080, GET /healthz
```

## Commands

```sh
make test          # unit tests
make test-integration  # needs SUBTRACK_DATABASE_URL (real PostgreSQL)
make lint          # golangci-lint
make build         # binaries into bin/
sqlc generate      # after editing db/queries/*.sql
```

See [docs/](docs/) and `SubTrack-Development-Plan.md` (the authoritative
product/engineering plan, v1.1).
