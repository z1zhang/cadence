-- Best-effort reverse: invert provider rows again. The division is not
-- exactly reversible in numeric terms, but the direction is what matters
-- and the next sync overwrites the same (workspace, base, quote, date).

UPDATE exchange_rate
SET rate = 1 / rate,
    updated_at = now()
WHERE source <> 'manual'
  AND rate > 0;
