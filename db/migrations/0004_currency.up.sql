-- Workspace currency configuration (plan §4.7, Task 13 v1 scope):
-- the set of currencies the workspace records subscriptions in, plus
-- manually maintained rates against the workspace base currency.
--
-- These rates feed DISPLAY conversion only. Payment records keep their
-- own frozen exchange_rate snapshot (v1.1 §4.7: snapshots are never
-- back-filled from this table).

ALTER TABLE workspaces
    ADD COLUMN display_converted BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE workspace_currencies (
    workspace_id UUID         NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    code         CHAR(3)      NOT NULL,
    rate_to_base NUMERIC(20, 12) NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, code),
    CHECK (code ~ '^[A-Z]{3}$'),
    CHECK (rate_to_base > 0)
);
