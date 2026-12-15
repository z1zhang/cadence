-- 0024: one typed dictionary table for categories, brands, purchase
-- channels, equipment bundles and tags, plus tag links for subscriptions
-- and equipment.

-- 1. Categories become typed dictionary items.
ALTER TABLE cadence_category RENAME TO cadence_dictionary_item;
ALTER TABLE cadence_dictionary_item RENAME COLUMN scope TO kind;
ALTER TABLE cadence_dictionary_item ALTER COLUMN name TYPE VARCHAR(160);
ALTER TABLE cadence_dictionary_item ALTER COLUMN kind TYPE VARCHAR(32);

ALTER TABLE cadence_dictionary_item DROP CONSTRAINT category_scope_check;

UPDATE cadence_dictionary_item
SET kind = CASE kind
    WHEN 'subscription' THEN 'subscription_category'
    WHEN 'equipment' THEN 'equipment_category'
    ELSE kind
END;

ALTER TABLE cadence_dictionary_item
    ADD CONSTRAINT dictionary_kind_check
        CHECK (kind IN (
            'subscription_category', 'equipment_category',
            'brand', 'purchase_channel', 'equipment_bundle', 'tag'
        ));

-- Only category kinds may be nested (two levels max; the service enforces
-- the second-level rule).
ALTER TABLE cadence_dictionary_item
    ADD CONSTRAINT dictionary_parent_kind_check
        CHECK (parent_id IS NULL OR kind IN ('subscription_category', 'equipment_category'));

DROP INDEX categories_workspace_name_scope_unique;
CREATE UNIQUE INDEX dictionary_workspace_kind_name_unique
    ON cadence_dictionary_item (workspace_id, kind, name);

ALTER INDEX cadence_category_scope_idx RENAME TO dictionary_kind_idx;
ALTER INDEX category_parent_idx RENAME TO dictionary_parent_idx;
ALTER TABLE cadence_dictionary_item
    RENAME CONSTRAINT category_parent_workspace_fkey TO dictionary_parent_workspace_fkey;
ALTER TABLE cadence_dictionary_item
    RENAME CONSTRAINT category_parent_not_self TO dictionary_parent_not_self;

-- 2. Existing equipment bundles become dictionary items of kind
-- equipment_bundle; their UUIDs survive so equipment.bundle_id stays valid.
INSERT INTO cadence_dictionary_item
    (id, workspace_id, kind, name, sort_order, is_system, created_at, updated_at)
SELECT id, workspace_id, 'equipment_bundle', name, 0, false, created_at, updated_at
FROM cadence_equipment_bundle
ON CONFLICT DO NOTHING;

ALTER TABLE cadence_equipment DROP CONSTRAINT equipment_bundle_workspace_fkey;
DROP TABLE cadence_equipment_bundle;

ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_bundle_workspace_fkey
        FOREIGN KEY (bundle_id, workspace_id)
        REFERENCES cadence_dictionary_item (id, workspace_id)
        ON DELETE SET NULL (bundle_id);

-- Composite FKs for tag links need an explicit (id, workspace_id) key.
ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_id_workspace_unique UNIQUE (id, workspace_id);

-- 3. Brands and purchase channels move from free text to dictionary IDs.
ALTER TABLE cadence_equipment
    ADD COLUMN brand_id UUID,
    ADD COLUMN purchase_channel_id UUID;

ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_brand_workspace_fkey
        FOREIGN KEY (brand_id, workspace_id)
        REFERENCES cadence_dictionary_item (id, workspace_id)
        ON DELETE SET NULL (brand_id);
ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_purchase_channel_workspace_fkey
        FOREIGN KEY (purchase_channel_id, workspace_id)
        REFERENCES cadence_dictionary_item (id, workspace_id)
        ON DELETE SET NULL (purchase_channel_id);

-- Default purchase channels for every existing workspace.
INSERT INTO cadence_dictionary_item
    (id, workspace_id, kind, name, sort_order, is_system)
SELECT gen_random_uuid(), w.id, 'purchase_channel', d.name, d.sort_order, true
FROM cadence_workspace w
CROSS JOIN (VALUES
    ('京东', 0), ('淘宝', 1), ('拼多多', 2), ('抖音', 3), ('闲鱼', 4), ('官网', 5)
) AS d(name, sort_order)
ON CONFLICT (workspace_id, kind, name) DO NOTHING;

INSERT INTO cadence_dictionary_item
    (id, workspace_id, kind, name, sort_order, is_system)
SELECT gen_random_uuid(), e.workspace_id, 'brand', btrim(e.brand), 0, false
FROM (
    SELECT DISTINCT workspace_id, btrim(brand) AS brand
    FROM cadence_equipment
    WHERE btrim(brand) <> ''
) e
ON CONFLICT (workspace_id, kind, name) DO NOTHING;

INSERT INTO cadence_dictionary_item
    (id, workspace_id, kind, name, sort_order, is_system)
SELECT gen_random_uuid(), e.workspace_id, 'purchase_channel', btrim(e.vendor), 0, false
FROM (
    SELECT DISTINCT workspace_id, btrim(vendor) AS vendor
    FROM cadence_equipment
    WHERE btrim(vendor) <> ''
) e
ON CONFLICT (workspace_id, kind, name) DO NOTHING;

UPDATE cadence_equipment e
SET brand_id = d.id
FROM cadence_dictionary_item d
WHERE d.workspace_id = e.workspace_id
  AND d.kind = 'brand'
  AND d.name = btrim(e.brand)
  AND btrim(e.brand) <> '';

UPDATE cadence_equipment e
SET purchase_channel_id = d.id
FROM cadence_dictionary_item d
WHERE d.workspace_id = e.workspace_id
  AND d.kind = 'purchase_channel'
  AND d.name = btrim(e.vendor)
  AND btrim(e.vendor) <> '';

ALTER TABLE cadence_equipment DROP COLUMN brand;
ALTER TABLE cadence_equipment DROP COLUMN vendor;

CREATE INDEX cadence_equipment_brand_idx ON cadence_equipment (brand_id);
CREATE INDEX cadence_equipment_purchase_channel_idx ON cadence_equipment (purchase_channel_id);

-- 4. Tags: one shared dictionary kind, two asset join tables.
CREATE TABLE cadence_subscription_tag (
    subscription_id UUID NOT NULL,
    tag_id          UUID NOT NULL,
    workspace_id    UUID NOT NULL,
    PRIMARY KEY (subscription_id, tag_id),
    CONSTRAINT subscription_tag_subscription_workspace_fkey
        FOREIGN KEY (subscription_id, workspace_id)
        REFERENCES cadence_subscription (id, workspace_id) ON DELETE CASCADE,
    CONSTRAINT subscription_tag_tag_workspace_fkey
        FOREIGN KEY (tag_id, workspace_id)
        REFERENCES cadence_dictionary_item (id, workspace_id) ON DELETE CASCADE
);
CREATE INDEX cadence_subscription_tag_tag_idx
    ON cadence_subscription_tag (tag_id, workspace_id);

CREATE TABLE cadence_equipment_tag (
    equipment_id UUID NOT NULL,
    tag_id       UUID NOT NULL,
    workspace_id UUID NOT NULL,
    PRIMARY KEY (equipment_id, tag_id),
    CONSTRAINT equipment_tag_equipment_workspace_fkey
        FOREIGN KEY (equipment_id, workspace_id)
        REFERENCES cadence_equipment (id, workspace_id) ON DELETE CASCADE,
    CONSTRAINT equipment_tag_tag_workspace_fkey
        FOREIGN KEY (tag_id, workspace_id)
        REFERENCES cadence_dictionary_item (id, workspace_id) ON DELETE CASCADE
);
CREATE INDEX cadence_equipment_tag_tag_idx
    ON cadence_equipment_tag (tag_id, workspace_id);
