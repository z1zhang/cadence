-- Reverse of 0008. The old exchange_rate.source CHECK is intentionally
-- not restored: rows written with new driver names would violate it.
DROP TABLE IF EXISTS icon_search_cache;

ALTER TABLE subscription DROP COLUMN IF EXISTS logo_slug;
ALTER TABLE subscription DROP COLUMN IF EXISTS logo_provider;

ALTER TABLE exchange_rate DROP COLUMN IF EXISTS updated_at;

DROP TABLE IF EXISTS data_source;