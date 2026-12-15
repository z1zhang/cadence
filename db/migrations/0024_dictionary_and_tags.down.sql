-- revert 0024: drop tag links, restore brands/vendors as text and the
-- separate equipment bundle table, then convert dictionary items back into
-- the two-scope category table.
DROP TABLE IF EXISTS cadence_equipment_tag;
DROP TABLE IF EXISTS cadence_subscription_tag;

-- Restore free-text brand/vendor from the dictionary names before dropping
-- the ID columns.
ALTER TABLE cadence_equipment ADD COLUMN brand VARCHAR(120) NOT NULL DEFAULT '';
ALTER TABLE cadence_equipment ADD COLUMN vendor VARCHAR(160) NOT NULL DEFAULT '';

UPDATE cadence_equipment e
SET brand = d.name
FROM cadence_dictionary_item d
WHERE d.id = e.brand_id
  AND d.workspace_id = e.workspace_id
  AND d.kind = 'brand';

UPDATE cadence_equipment e
SET vendor = d.name
FROM cadence_dictionary_item d
WHERE d.id = e.purchase_channel_id
  AND d.workspace_id = e.workspace_id
  AND d.kind = 'purchase_channel';

ALTER TABLE cadence_equipment DROP CONSTRAINT IF EXISTS equipment_brand_workspace_fkey;
ALTER TABLE cadence_equipment DROP CONSTRAINT IF EXISTS equipment_purchase_channel_workspace_fkey;
DROP INDEX IF EXISTS cadence_equipment_brand_idx;
DROP INDEX IF EXISTS cadence_equipment_purchase_channel_idx;
ALTER TABLE cadence_equipment DROP COLUMN IF EXISTS brand_id;
ALTER TABLE cadence_equipment DROP COLUMN IF EXISTS purchase_channel_id;

-- Recreate the dedicated bundle table and move bundle items back into it.
ALTER TABLE cadence_equipment DROP CONSTRAINT IF EXISTS equipment_bundle_workspace_fkey;

CREATE TABLE cadence_equipment_bundle (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID         NOT NULL REFERENCES cadence_workspace (id) ON DELETE CASCADE,
    name         VARCHAR(120) NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT equipment_bundle_workspace_name_unique UNIQUE (workspace_id, name),
    CONSTRAINT equipment_bundle_id_workspace_unique UNIQUE (id, workspace_id)
);

INSERT INTO cadence_equipment_bundle (id, workspace_id, name, created_at, updated_at)
SELECT id, workspace_id, name, created_at, updated_at
FROM cadence_dictionary_item
WHERE kind = 'equipment_bundle';

ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_bundle_workspace_fkey
        FOREIGN KEY (bundle_id, workspace_id)
        REFERENCES cadence_equipment_bundle (id, workspace_id)
        ON DELETE SET NULL (bundle_id);

ALTER TABLE cadence_equipment DROP CONSTRAINT IF EXISTS equipment_id_workspace_unique;

DELETE FROM cadence_dictionary_item
WHERE kind NOT IN ('subscription_category', 'equipment_category');

ALTER TABLE cadence_dictionary_item DROP CONSTRAINT IF EXISTS dictionary_parent_kind_check;
ALTER TABLE cadence_dictionary_item DROP CONSTRAINT IF EXISTS dictionary_kind_check;

UPDATE cadence_dictionary_item
SET kind = CASE kind
    WHEN 'subscription_category' THEN 'subscription'
    WHEN 'equipment_category' THEN 'equipment'
    ELSE kind
END;

DROP INDEX IF EXISTS dictionary_workspace_kind_name_unique;

ALTER TABLE cadence_dictionary_item RENAME COLUMN kind TO scope;
ALTER TABLE cadence_dictionary_item ALTER COLUMN scope TYPE VARCHAR(16);
ALTER TABLE cadence_dictionary_item ALTER COLUMN name TYPE VARCHAR(100);
ALTER TABLE cadence_dictionary_item RENAME TO cadence_category;

ALTER TABLE cadence_category
    ADD CONSTRAINT category_scope_check
        CHECK (scope IN ('subscription', 'equipment'));

CREATE UNIQUE INDEX categories_workspace_name_scope_unique
    ON cadence_category (workspace_id, name, scope);

ALTER INDEX dictionary_kind_idx RENAME TO cadence_category_scope_idx;
ALTER INDEX dictionary_parent_idx RENAME TO category_parent_idx;
ALTER TABLE cadence_category
    RENAME CONSTRAINT dictionary_parent_workspace_fkey TO category_parent_workspace_fkey;
ALTER TABLE cadence_category
    RENAME CONSTRAINT dictionary_parent_not_self TO category_parent_not_self;
