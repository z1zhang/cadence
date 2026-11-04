# Architecture

Modular Monolith (plan §5): one Go process serves the REST API and (later)
background jobs. PostgreSQL is the only datastore. No Redis, no
microservices, no message broker in the Personal Edition.

```
Browser ── React SPA ── REST /api/v1 ── Go (Chi)
                                          │
        identity / workspace / subscription / payment / analytics / reminder
        (each: domain → service → repository → handler)
                                          │
                                    PostgreSQL
```

## Module layering convention (plan §7)

Every domain module follows the same four files:



Shared plumbing lives in  (field errors,
DB error mapping, UUID/date/query parsing) — modules never
re-implement it. analytics/importexport use typed query services but
keep nested report maps (documented deviation: report shapes are
per-endpoint aggregates).

## Request pipeline

```
Request → RequestID → RealIP → logging → Recoverer
        → /healthz (public)
        → /api/v1/*
            → CSRF check (X-Requested-With on writes)
            → session cookie auth (opaque token, SHA-256 hash in DB)
            → handler → service (business rules, transactions) → repository (sqlc)
```

## Key decisions (v1.1 supplement, see the plan for full text)

| Area | Decision |
|---|---|
| Cycle anchor | clamping without anchor reset; occurrences computed from the anchor |
| Refunds | `payment_records.record_type` charge/refund + `parent_payment_id` |
| Payment immutability | amount/currency/paid_at/exchange_rate immutable; notes/methods patchable |
| Money type | shopspring/decimal, `NUMERIC(20,6)`, strings on the wire |
| FX | manual + optional single source; snapshots never rewritten |
| Reminders idempotency | unique `(workspace_id, subscription_id, period_end, rule_offset_days)` |
| CSRF | SameSite=Lax + custom header (no double-submit token) |
| Rate limiting | in-process fixed window (single replica; documented limitation) |
| Cross-workspace safety | composite FKs + explicit workspace_id in every query + integration tests |

## Status (Phase 1)

- [x] Task 0–3: repo, infra, migrations, sqlc, migrate cmd
- [x] Task 7 core: pkg/recurrence + pkg/money (full table-driven tests)
- [x] Task 4+5: auth (register/login/logout/change-password), session
      middleware, CSRF, rate limiting, personal workspace bootstrap
- [x] Task 5: workspace authorization context (X-Workspace-ID verified
      server-side; personal workspace auto-resolved)
- [x] Task 6: categories / payment methods API (partial-patch CRUD)
- [x] Task 8: subscription domain + API (period math via recurrence,
      anchor_date column for manual resets, pause/resume/cancel/renew,
      list filter/sort/paginate)
- [x] Task 9–10 (core): React app — Vite + TS strict, Tailwind v4,
      TanStack Router/Query, RHF + Zod, openapi-fetch with types
      generated from api/openapi.yaml (hand-written minimal shadcn-style
      component set; full shadcn/ui CLI adoption deferred); auth pages,
      app shell with route guard, subscription list/new/detail with
      status transitions. `npm run build` (tsc + vite) verified;
      end-to-end smoke: register -> create (period clamp) -> pause/
      resume -> list -> 401 unauth.
- [ ] Task 10 remainder: categories / payment-methods pages, edit form
- [x] Task 11: payment records — migration 0003 (charge/refund,
      parent_payment_id, exchange snapshot, composite FKs incl.
      self-reference, RESTRICT on subscription), immutable financial
      core (metadata-only PATCH), void semantics (charges with
      confirmed refunds refused), refund ≤ refundable remainder,
      cross-currency charges require a manual rate (v1). OpenAPI
      /payments added; 4 integration test groups green.
- [x] Task 12: dashboard + analytics (frontend page + strict
      Actual/Forecast API)
- [x] Task 15 (partial): JSON full-workspace export
- [x] Task 16 (files only, deployment to be user-verified): Dockerfile
      (3-stage: Go + Vite + alpine runtime, runs migrations on start,
      serves the SPA via SUBTRACK_WEB_DIST), compose.yaml, .dockerignore
- [ ] Remaining for v1.0: currency rate source (Task 13), reminder
      worker (Task 14), JSON import + CSV (Task 15 rest), categories/
      payment-methods pages + subscription edit form (Task 10 rest),
      server-side error i18n
