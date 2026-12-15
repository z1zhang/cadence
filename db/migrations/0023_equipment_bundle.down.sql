-- 0023 rollback: drop bundle membership and restore strict positive prices.
-- Any existing 0-price rows must be adjusted before this down migration runs
-- if the old price check has to be restored.
DROP INDEX IF EXISTS cadence_equipment_bundle_idx;

ALTER TABLE cadence_equipment
    DROP CONSTRAINT IF EXISTS equipment_bundle_workspace_fkey;
ALTER TABLE cadence_equipment DROP COLUMN IF EXISTS bundle_id;

DROP TABLE IF EXISTS cadence_equipment_bundle;

ALTER TABLE cadence_equipment DROP CONSTRAINT IF EXISTS equipment_price_check;
ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_price_check CHECK (purchase_price > 0);
