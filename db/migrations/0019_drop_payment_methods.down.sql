-- 恢复付款方式（仅结构，不含历史数据）。
-- 约束名与 0009/0011 的 up 保持一致，保证继续 down 时能找到它们。

CREATE TABLE IF NOT EXISTS payment_method (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID         NOT NULL REFERENCES workspace ON DELETE CASCADE,
    name         VARCHAR(100) NOT NULL,
    icon         VARCHAR(100) NOT NULL DEFAULT '',
    sort_order   INTEGER      NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, name),
    UNIQUE (id, workspace_id)
);

ALTER TABLE subscription ADD COLUMN IF NOT EXISTS payment_method_id UUID;
ALTER TABLE subscription
    ADD CONSTRAINT subscription_payment_method_workspace_fkey
        FOREIGN KEY (payment_method_id, workspace_id) REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL (payment_method_id);

ALTER TABLE payment_record ADD COLUMN IF NOT EXISTS payment_method_id UUID;
ALTER TABLE payment_record
    ADD CONSTRAINT payment_record_payment_method_workspace_fkey
        FOREIGN KEY (payment_method_id, workspace_id) REFERENCES payment_method (id, workspace_id)
        ON DELETE SET NULL (payment_method_id);
