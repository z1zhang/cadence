-- Exchange rate history (plan §4.7, Task 13; v1.1: insert-only).
--
-- ONE rate concept for the whole app:
--   - display conversion reads the latest rate <= today for the pair;
--   - payment snapshots read the latest rate <= paid_at;
--   - updates are always NEW dated rows — existing rows are never
--     modified (history is immutable);
--   - source is 'manual' or 'frankfurter' (the optional single free
--     source, v1.1 decision).
--
-- workspace_currencies is now purely the configured currency SET; its
-- single current-rate column is folded into this table as today's row.

CREATE TABLE exchange_rates (
    id             UUID        NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    workspace_id   UUID        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    base_currency  CHAR(3)     NOT NULL,
    quote_currency CHAR(3)     NOT NULL,
    rate           NUMERIC(20, 12) NOT NULL,
    rate_date      DATE        NOT NULL,
    source         VARCHAR(20) NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, base_currency, quote_currency, rate_date),
    CHECK (rate > 0),
    CHECK (source IN ('manual', 'frankfurter'))
);

CREATE INDEX idx_exchange_rates_lookup
    ON exchange_rates(workspace_id, base_currency, quote_currency, rate_date DESC);

-- Fold the existing display rates in as today's manual rows.
INSERT INTO exchange_rates (workspace_id, base_currency, quote_currency, rate, rate_date, source)
SELECT c.workspace_id, w.base_currency, c.code, c.rate_to_base, CURRENT_DATE, 'manual'
FROM workspace_currencies c
JOIN workspaces w ON w.id = c.workspace_id
ON CONFLICT DO NOTHING;

ALTER TABLE workspace_currencies DROP COLUMN rate_to_base;
