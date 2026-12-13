-- Feature catalog: a queryable inventory of what this system actually
-- exposes, stored as data so feature sprawl can be reviewed with SQL
-- instead of reading handlers.
--
-- It is documentation data, not application state:
--   * one row per user-facing capability (not per module);
--   * api_endpoints lists every route serving that capability, and
--     endpoint_count is derived from it so the two can never drift;
--   * background_jobs names the worker loops that make the capability
--     work (reminder-worker = internal/reminder, exchange-scheduler =
--     internal/exchange); an empty array means the feature is purely
--     request/response.
--
-- Update this migration's rows (or add a follow-up migration) whenever a
-- route is added, moved or removed, otherwise the catalog lies.

CREATE TABLE feature_catalog (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    module          TEXT        NOT NULL,
    feature         TEXT        NOT NULL,
    summary         TEXT        NOT NULL DEFAULT '',
    api_endpoints   JSONB       NOT NULL DEFAULT '[]'::jsonb,
    endpoint_count  INTEGER     GENERATED ALWAYS AS (jsonb_array_length(api_endpoints)) STORED,
    background_jobs JSONB       NOT NULL DEFAULT '[]'::jsonb,
    notes           TEXT        NOT NULL DEFAULT '',
    sort_order      INTEGER     NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT feature_catalog_module_feature_key UNIQUE (module, feature),
    CONSTRAINT feature_catalog_endpoints_is_array CHECK (jsonb_typeof(api_endpoints) = 'array'),
    CONSTRAINT feature_catalog_jobs_is_array CHECK (jsonb_typeof(background_jobs) = 'array')
);

CREATE INDEX feature_catalog_module_idx ON feature_catalog (module, sort_order);

-- Per-module roll-up: how much surface each domain actually carries.
CREATE VIEW feature_catalog_summary AS
SELECT module,
       count(*)                                                   AS features,
       sum(endpoint_count)                                        AS endpoints,
       count(*) FILTER (WHERE jsonb_array_length(background_jobs) > 0) AS features_with_jobs
FROM feature_catalog
GROUP BY module
ORDER BY endpoints DESC, module;

INSERT INTO feature_catalog
    (module, feature, summary, api_endpoints, background_jobs, notes, sort_order)
VALUES
    ('identity', '账号与会话', '注册、登录、登出、会话查询、改密码',
     '["POST /auth/register","POST /auth/login","POST /auth/logout","GET /auth/session","POST /auth/change-password"]',
     '[]',
     '改密码会吊销其它会话；登录有按 IP 的限流。', 10),

    ('workspace', '工作区信息', '读取与修改当前工作区（名称、基础币种、时区、显示换算开关）',
     '["GET /workspaces/current","PATCH /workspaces/current"]',
     '[]',
     '个人版只有 personal 类型，没有多工作区切换端点。', 20),

    ('category', '分类管理', '分类的增删改查，含系统预置分类',
     '["GET /categories","POST /categories","PATCH /categories/{id}","DELETE /categories/{id}"]',
     '[]',
     '没有单条 GET；系统分类与自定义分类共用同一套端点。', 30),

    ('paymentmethod', '付款方式管理', '付款方式的增删改查，含系统预置项',
     '["GET /payment-methods","POST /payment-methods","PATCH /payment-methods/{id}","DELETE /payment-methods/{id}"]',
     '[]',
     '没有单条 GET；被付款引用时删除会把引用置空。', 40),

    ('subscription', '订阅增删改查', '订阅列表（筛选/搜索/排序/分页）、创建、详情、修改、删除',
     '["GET /subscriptions","POST /subscriptions","GET /subscriptions/{id}","PATCH /subscriptions/{id}","DELETE /subscriptions/{id}"]',
     '[]',
     '删除是软删除；列表筛选与搜索在服务端。', 50),

    ('subscription', '订阅状态机', '暂停/恢复、取消/撤销取消、归档/恢复、手动续费',
     '["POST /subscriptions/{id}/pause","POST /subscriptions/{id}/resume","POST /subscriptions/{id}/cancel","POST /subscriptions/{id}/uncancel","POST /subscriptions/{id}/archive","POST /subscriptions/{id}/restore","POST /subscriptions/{id}/renew"]',
     '["reminder-worker"]',
     '7 个动作端点共享一个状态机；worker 也会改状态（到期 expired、自动推进周期）。', 60),

    ('payment', '记账与退款', '记账、退款、作废、元数据修改、列表与详情',
     '["GET /payments","POST /payments","POST /payments/refunds","GET /payments/{id}","PATCH /payments/{id}","DELETE /payments/{id}"]',
     '[]',
     '金额/币种/付款日不可变；DELETE 语义是作废而不是删除。', 70),

    ('currency', '币种与汇率', '配置币种、手动录入带日期的汇率、查询最新/指定日期汇率',
     '["GET /currencies","POST /currencies","DELETE /currencies/{code}","GET /exchange-rates","GET /exchange-rates/rate","POST /exchange-rates"]',
     '["exchange-scheduler"]',
     '汇率有手动录入与外部同步两条写入路径，同一 (base,quote,date) 只增不改。', 80),

    ('datasource', '数据源管理', '第三方驱动目录、增删改查、连接测试、启停、手动同步',
     '["GET /data-sources","GET /data-sources/providers","POST /data-sources","GET /data-sources/{id}","PATCH /data-sources/{id}","DELETE /data-sources/{id}","POST /data-sources/{id}/test","POST /data-sources/{id}/enable","POST /data-sources/{id}/disable","POST /data-sources/{id}/sync"]',
     '["exchange-scheduler"]',
     '端点最多的模块（10 个）；同类数据源同时只允许启用一个，凭据加密存储。', 90),

    ('datasource', '图标搜索', '经启用的图标源搜索图标，结果按工作区+驱动+关键字缓存',
     '["GET /icons/search"]',
     '[]',
     '没有独立的图标写操作，结果只用于订阅 logo。', 100),

    ('notification', '站内通知', '通知列表、标记单条已读、全部已读',
     '["GET /notifications","POST /notifications/read-all","POST /notifications/{id}/read"]',
     '["reminder-worker"]',
     '通知只由 worker 生成，没有创建端点。', 110),

    ('notification', '提醒规则', '每个工作区 4 条默认规则（30/7/1/0 天），可单独启用/停用',
     '["GET /reminder-rules","PATCH /reminder-rules/{id}"]',
     '["reminder-worker"]',
     '只能改 enabled，不能增删规则或改天数。', 120),

    ('importexport', '导入导出', '整工作区 JSON 导出；导入支持先预览再应用',
     '["GET /import-export/export","POST /import-export/import"]',
     '[]',
     '只有 JSON，没有 CSV；导入在单事务内执行。', 130),

    ('analytics', '仪表盘统计', '实际支出、预测、分类/币种分布、即将到期计数',
     '["GET /analytics/overview"]',
     '["reminder-worker"]',
     '一个端点承担全部图表数据；Actual 与 Forecast 物理隔离。', 140);
