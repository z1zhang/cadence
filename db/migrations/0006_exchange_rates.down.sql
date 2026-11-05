-- Lossy down: rate history cannot be re-collapsed into a single column;
-- the latest rate per configured currency is kept.
ALTER TABLE workspace_currencies ADD COLUMN rate_to_base NUMERIC(20, 12) NOT NULL DEFAULT 1;

UPDATE workspace_currencies c
SET rate_to_base = r.rate
FROM (
    SELECT DISTINCT ON (workspace_id, quote_currency) workspace_id, quote_currency, rate
    FROM exchange_rates
    ORDER BY workspace_id, quote_currency, rate_date DESC
) r
WHERE r.workspace_id = c.workspace_id AND r.quote_currency = c.code;

DROP TABLE IF EXISTS exchange_rates;
