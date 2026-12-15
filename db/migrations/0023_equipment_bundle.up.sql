-- 0023: equipment bundles and zero-price gifts.
-- A bundle is a named group of independently tracked items bought together;
-- prices are split across the members (a gift accessory may be 0).
CREATE TABLE cadence_equipment_bundle (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID         NOT NULL REFERENCES cadence_workspace (id) ON DELETE CASCADE,
    name         VARCHAR(120) NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),

    CONSTRAINT equipment_bundle_workspace_name_unique UNIQUE (workspace_id, name),
    CONSTRAINT equipment_bundle_id_workspace_unique UNIQUE (id, workspace_id)
);

ALTER TABLE cadence_equipment ADD COLUMN bundle_id UUID;

ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_bundle_workspace_fkey
        FOREIGN KEY (bundle_id, workspace_id)
        REFERENCES cadence_equipment_bundle (id, workspace_id)
        ON DELETE SET NULL (bundle_id);

CREATE INDEX cadence_equipment_bundle_idx ON cadence_equipment (bundle_id);

-- Gifts and bundled accessories may be recorded at 0.
ALTER TABLE cadence_equipment DROP CONSTRAINT equipment_price_check;
ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_price_check CHECK (purchase_price >= 0);
