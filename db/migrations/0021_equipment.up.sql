-- 0021: 装备（装备/固定资产）追踪。
--
-- 一件装备 = 一次购入（价格、日期、币种）+ 使用期内的成本摊销 + 退役/出售时的
-- 回收金额。日均成本不落库：它是 (价格 - 回收) / 持有天数，随日期变化，随时算。

CREATE TABLE cadence_equipment (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id            UUID           NOT NULL REFERENCES cadence_workspace (id) ON DELETE CASCADE,
    name                    VARCHAR(200)   NOT NULL,
    -- phone | laptop | tablet | watch | camera | audio | appliance | furniture | other
    kind                    VARCHAR(32)    NOT NULL DEFAULT 'other',
    brand                   VARCHAR(120)   NOT NULL DEFAULT '',
    model                   VARCHAR(120)   NOT NULL DEFAULT '',
    image_url               TEXT,
    serial_number           VARCHAR(120)   NOT NULL DEFAULT '',
    purchase_date           TIMESTAMPTZ    NOT NULL,
    purchase_price          NUMERIC(20,6)  NOT NULL,
    currency                CHAR(3)        NOT NULL,
    -- 购入当天汇率快照，用于统一折算；没有可用汇率时为空，汇总时跳过该行。
    base_amount             NUMERIC(20,6),
    base_currency           CHAR(3),
    exchange_rate           NUMERIC(20,10),
    -- 预计使用月数：给出后可以算"残值预估"和寿命进度；NULL = 不设预期。
    expected_lifespan_months INTEGER,
    warranty_end            TIMESTAMPTZ,
    vendor                  VARCHAR(160)   NOT NULL DEFAULT '',
    notes                   TEXT           NOT NULL DEFAULT '',
    -- in_use | idle | retired | sold | lost
    status                  VARCHAR(16)    NOT NULL DEFAULT 'in_use',
    -- 离开使用状态的日期（退役/出售/丢失），重新启用时清空。
    retired_at              TIMESTAMPTZ,
    -- 出售/折抵回收的钱；净成本 = 购入价 - 回收金额。
    resale_amount           NUMERIC(20,6),
    created_at              TIMESTAMPTZ    NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ    NOT NULL DEFAULT now(),

    CONSTRAINT equipment_status_check
        CHECK (status IN ('in_use', 'idle', 'retired', 'sold', 'lost')),
    CONSTRAINT equipment_price_check
        CHECK (purchase_price > 0),
    CONSTRAINT equipment_lifespan_check
        CHECK (expected_lifespan_months IS NULL OR expected_lifespan_months > 0),
    CONSTRAINT equipment_resale_check
        CHECK (resale_amount IS NULL OR resale_amount >= 0)
);

CREATE INDEX cadence_equipment_workspace_idx ON cadence_equipment (workspace_id);
CREATE INDEX cadence_equipment_status_idx ON cadence_equipment (workspace_id, status);
