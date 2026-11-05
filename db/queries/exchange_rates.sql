-- exchange_rates: dated, insert-only rate history (plan §4.7 v1.1).

-- name: ListLatestExchangeRates :many
-- Latest row per quote currency against the workspace base.
SELECT DISTINCT ON (quote_currency)
       workspace_id, base_currency, quote_currency, rate, rate_date, source, created_at
FROM exchange_rates
WHERE workspace_id = $1
ORDER BY quote_currency, rate_date DESC;

-- name: LatestExchangeRateOnOrBefore :one
-- The rate a snapshot taken at "on" would freeze. No rows -> pgx.ErrNoRows.
SELECT workspace_id, base_currency, quote_currency, rate, rate_date, source, created_at
FROM exchange_rates
WHERE workspace_id = $1
  AND base_currency = $2
  AND quote_currency = $3
  AND rate_date <= $4
ORDER BY rate_date DESC
LIMIT 1;

-- name: CreateExchangeRate :one
-- Manual entry: a plain INSERT so a same-day duplicate surfaces as a
-- unique violation (409) the caller can explain.
INSERT INTO exchange_rates (workspace_id, base_currency, quote_currency, rate, rate_date, source)
VALUES ($1, $2, $3, $4, $5, 'manual')
RETURNING workspace_id, base_currency, quote_currency, rate, rate_date, source, created_at;

-- name: InsertExchangeRateIgnoreConflict :exec
-- Machine refreshes (frankfurter): re-fetching a day is a no-op.
INSERT INTO exchange_rates (workspace_id, base_currency, quote_currency, rate, rate_date, source)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, base_currency, quote_currency, rate_date) DO NOTHING;
