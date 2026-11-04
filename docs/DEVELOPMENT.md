# Development

## Layout

```
cmd/api          HTTP server entrypoint
cmd/migrate      migration runner (up | down | version)
scripts/bootstrap  one-time role/database provisioning
internal/platform config, logger, httpserver, database, security
internal/identity user accounts, sessions, personal workspace bootstrap
internal/db/generated  sqlc output (DO NOT EDIT)
pkg/money       decimal money, ISO 4217, minor-unit rounding
pkg/recurrence  billing cycle math (single source of truth)
db/migrations   versioned SQL (golang-migrate format)
db/queries      sqlc query definitions
```

## Conventions

- **Money**: `decimal.Decimal` everywhere; floats are forbidden
  (plan §4.7). API payloads carry amounts as strings.
- **Cycle math**: only `pkg/recurrence` may add months/years to dates.
  Anchors clamp at month-end and never drift (Jan 31 → Feb 28 → Mar 31).
- **Workspace isolation**: every business row carries `workspace_id`;
  composite FKs prevent cross-workspace references at the DB level.
- **Errors**: domain errors are `pkg/errors` values carrying an HTTP
  status; handlers never invent status codes.
- **Migrations**: versioned files only; never hand-edit a dev database.

## Testing

- Unit: `go test ./...`
- Integration (real PostgreSQL): set `SUBTRACK_DATABASE_URL`, then
  `go test -tags=integration ./internal/...`. Tests create and drop
  ephemeral scratch databases; they never touch dev data.
- The dev database used for this project lives at 192.168.1.202
  (role `subtrack`, database `subtrack`); credentials in `.env`.

## Frontend (web/)

```sh
cd web
npm install        # once
npm run generate   # types from ../api/openapi.yaml -> src/api/schema.d.ts
npm run dev        # vite dev server on :5173, /api proxied to :8080
npm run build      # tsc -b && vite build -> dist/
```

Run the Go API on :8080 first (`go run ./cmd/api`). API types are
GENERATED — never edit `src/api/schema.d.ts`; edit `api/openapi.yaml`
and re-run `npm run generate`.
