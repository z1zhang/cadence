-- 0022: 分类统一到一张表，用 scope 区分用途。
--
-- 订阅分类（scope=subscription）沿用现有的两级树；装备分类
-- （scope=equipment）是扁平列表，可以在同一个「分类」页面里维护。
-- 装备的固定枚举 kind 换成真正的外键 category_id。
--
-- 名称的唯一键必须带上 scope，否则装备默认分类里的 "Other" 会和订阅
-- 默认分类的 "Other" 冲突。原先是唯一索引（不是表约束），改名重建。

ALTER TABLE cadence_category
    ADD COLUMN scope VARCHAR(16) NOT NULL DEFAULT 'subscription';

DROP INDEX IF EXISTS categories_workspace_name_unique;
CREATE UNIQUE INDEX categories_workspace_name_scope_unique
    ON cadence_category (workspace_id, name, scope);

ALTER TABLE cadence_category
    ADD CONSTRAINT category_scope_check
        CHECK (scope IN ('subscription', 'equipment'));

-- 给已经存在的每个工作区补一套默认装备分类（可改名/删除）。
INSERT INTO cadence_category (workspace_id, name, icon, sort_order, is_system, scope)
SELECT w.id, d.name, d.icon, d.sort_order, true, 'equipment'
FROM cadence_workspace w
CROSS JOIN (VALUES
    ('Phone', 'smartphone', 0),
    ('Laptop', 'laptop', 1),
    ('Tablet', 'tablet', 2),
    ('Camera', 'camera', 3),
    ('Audio', 'headphones', 4),
    ('Appliance', 'plug', 5),
    ('Other', 'package', 6)
) AS d(name, icon, sort_order)
WHERE NOT EXISTS (
    SELECT 1 FROM cadence_category c
    WHERE c.workspace_id = w.id AND c.scope = 'equipment'
);

ALTER TABLE cadence_equipment ADD COLUMN category_id UUID;

ALTER TABLE cadence_equipment
    ADD CONSTRAINT equipment_category_workspace_fkey
        FOREIGN KEY (category_id, workspace_id)
        REFERENCES cadence_category (id, workspace_id)
        ON DELETE SET NULL (category_id);

-- 旧的 kind 枚举映射到刚补的默认分类。
UPDATE cadence_equipment e
SET category_id = c.id
FROM cadence_category c
WHERE c.workspace_id = e.workspace_id
  AND c.scope = 'equipment'
  AND c.name = CASE e.kind
      WHEN 'phone' THEN 'Phone'
      WHEN 'laptop' THEN 'Laptop'
      WHEN 'tablet' THEN 'Tablet'
      WHEN 'camera' THEN 'Camera'
      WHEN 'audio' THEN 'Audio'
      WHEN 'appliance' THEN 'Appliance'
      ELSE 'Other'
  END;

ALTER TABLE cadence_equipment DROP COLUMN kind;

CREATE INDEX cadence_category_scope_idx ON cadence_category (workspace_id, scope);
CREATE INDEX cadence_equipment_category_idx ON cadence_equipment (category_id);
