-- 回退 0022：装备回到固定枚举 kind，分类去掉 scope。

DROP INDEX IF EXISTS cadence_equipment_category_idx;
DROP INDEX IF EXISTS cadence_category_scope_idx;

ALTER TABLE cadence_equipment ADD COLUMN kind VARCHAR(32) NOT NULL DEFAULT 'other';

UPDATE cadence_equipment e
SET kind = CASE c.name
    WHEN 'Phone' THEN 'phone'
    WHEN 'Laptop' THEN 'laptop'
    WHEN 'Tablet' THEN 'tablet'
    WHEN 'Watch' THEN 'watch'
    WHEN 'Camera' THEN 'camera'
    WHEN 'Audio' THEN 'audio'
    WHEN 'Appliance' THEN 'appliance'
    WHEN 'Furniture' THEN 'furniture'
    ELSE 'other'
END
FROM cadence_category c
WHERE c.id = e.category_id;

ALTER TABLE cadence_equipment
    DROP CONSTRAINT IF EXISTS equipment_category_workspace_fkey;
ALTER TABLE cadence_equipment DROP COLUMN IF EXISTS category_id;

DELETE FROM cadence_category WHERE scope = 'equipment';

ALTER TABLE cadence_category DROP CONSTRAINT IF EXISTS category_scope_check;
DROP INDEX IF EXISTS categories_workspace_name_scope_unique;
CREATE UNIQUE INDEX categories_workspace_name_unique ON cadence_category (workspace_id, name);
ALTER TABLE cadence_category DROP COLUMN IF EXISTS scope;
