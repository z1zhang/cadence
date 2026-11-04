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
- [ ] Task 5 remainder: workspace authorization context for business routes
- [ ] Task 6: categories / payment methods API
- [ ] Task 8: subscription domain + API
- [ ] Task 9–10: React app
