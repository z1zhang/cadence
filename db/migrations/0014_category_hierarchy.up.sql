-- Two-level categories: a category may have a parent, one level deep.
-- Example: 基础设施 → 域名 / ECS / OSS.
--
-- Deleting a parent must not delete its children: the composite FK nulls
-- only parent_id (a bare SET NULL would try to null workspace_id too,
-- which is NOT NULL — the same trap migrations 0009 and 0011 fixed).

ALTER TABLE category ADD COLUMN parent_id UUID;

ALTER TABLE category
    ADD CONSTRAINT category_parent_workspace_fkey
        FOREIGN KEY (parent_id, workspace_id)
        REFERENCES category (id, workspace_id)
        ON DELETE SET NULL (parent_id);

-- Self-parenting is nonsense; deeper nesting is rejected in the service
-- layer (a parent must itself be top-level).
ALTER TABLE category
    ADD CONSTRAINT category_parent_not_self
        CHECK (parent_id IS NULL OR parent_id <> id);

CREATE INDEX category_parent_idx ON category (workspace_id, parent_id);
