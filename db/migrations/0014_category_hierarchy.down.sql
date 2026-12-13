DROP INDEX IF EXISTS category_parent_idx;

ALTER TABLE category
    DROP CONSTRAINT IF EXISTS category_parent_not_self,
    DROP CONSTRAINT IF EXISTS category_parent_workspace_fkey;

ALTER TABLE category DROP COLUMN IF EXISTS parent_id;
