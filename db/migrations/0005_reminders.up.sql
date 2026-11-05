-- Reminders (plan §4.8 + v1.1 idempotency decision):
-- per-workspace lead-day rules and the append-only notification log.
--
-- Idempotency: UNIQUE (workspace_id, subscription_id, period_end,
-- rule_offset_days) + ON CONFLICT DO NOTHING — the database guarantees
-- one notification per subscription/period/rule. period_end (not the
-- reminder date) is the key, so a manual next-billing-date reset opens
-- a new period and may legitimately remind again.

CREATE TABLE reminder_rules (
    id           UUID        NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    workspace_id UUID        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    offset_days  INTEGER     NOT NULL,
    enabled      BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, offset_days),
    CHECK (offset_days BETWEEN 0 AND 60)
);

CREATE TABLE notification_logs (
    id               UUID        NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    workspace_id     UUID        NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    subscription_id  UUID        NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
    period_end       TIMESTAMPTZ NOT NULL,
    rule_offset_days INTEGER     NOT NULL,
    -- Snapshot: the notification reads the same even if the price
    -- changes afterwards.
    amount           NUMERIC     NOT NULL,
    currency         CHAR(3)     NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    read_at          TIMESTAMPTZ,
    UNIQUE (workspace_id, subscription_id, period_end, rule_offset_days)
);

CREATE INDEX idx_notification_logs_workspace_read
    ON notification_logs(workspace_id, created_at DESC);
CREATE INDEX idx_notification_logs_subscription
    ON notification_logs(subscription_id);

-- Backfill the default rules (30/7/1/0 days) for existing workspaces;
-- CreateRegistration seeds them for new ones.
INSERT INTO reminder_rules (workspace_id, offset_days)
SELECT w.id, d.offset_days
FROM workspaces w
CROSS JOIN (VALUES (30), (7), (1), (0)) AS d(offset_days)
ON CONFLICT DO NOTHING;
