-- Uploaded icons. Small images live in the database (single-node personal
-- edition, no object storage): the row keeps the bytes plus what the API
-- needs to serve them back with the right content type.
--
-- Rows are workspace-scoped and deleted with the workspace. The API caps
-- uploads at 256 KiB and 2048×2048 for raster images; SVG is passed
-- through as-is (it scales losslessly).

CREATE TABLE asset (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID         NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    mime         VARCHAR(100) NOT NULL,
    size         INTEGER      NOT NULL,
    width        INTEGER      NOT NULL DEFAULT 0,
    height       INTEGER      NOT NULL DEFAULT 0,
    bytes        BYTEA        NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now()
);

CREATE INDEX asset_workspace_idx ON asset (workspace_id);
