-- notifications + reminder rules (plan §4.8).

-- name: ListNotifications :many
SELECT n.id, n.workspace_id, n.subscription_id, n.period_end, n.rule_offset_days,
       n.amount, n.currency, n.created_at, n.read_at,
       s.name AS subscription_name
FROM notification_logs n
JOIN subscriptions s ON s.id = n.subscription_id AND s.deleted_at IS NULL
WHERE n.workspace_id = $1
ORDER BY n.created_at DESC
LIMIT $2;

-- name: CountUnreadNotifications :one
SELECT count(*)::bigint
FROM notification_logs n
JOIN subscriptions s ON s.id = n.subscription_id AND s.deleted_at IS NULL
WHERE n.workspace_id = $1 AND n.read_at IS NULL;

-- name: MarkNotificationRead :execrows
UPDATE notification_logs
SET read_at = now()
WHERE id = $1 AND workspace_id = $2 AND read_at IS NULL;

-- name: MarkAllNotificationsRead :execrows
UPDATE notification_logs
SET read_at = now()
WHERE workspace_id = $1 AND read_at IS NULL;

-- name: ListReminderRules :many
SELECT id, workspace_id, offset_days, enabled, created_at, updated_at
FROM reminder_rules
WHERE workspace_id = $1
ORDER BY offset_days DESC;

-- name: SetReminderRuleEnabled :execrows
UPDATE reminder_rules
SET enabled = $3, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: CreateReminderRule :one
INSERT INTO reminder_rules (workspace_id, offset_days)
VALUES ($1, $2)
ON CONFLICT (workspace_id, offset_days) DO UPDATE
SET enabled = TRUE, updated_at = now()
RETURNING id, workspace_id, offset_days, enabled, created_at, updated_at;

-- name: CreateDueNotifications :execrows
-- Set-based, idempotent (ON CONFLICT DO NOTHING on the natural key):
-- one notification per enabled rule whose lead window has opened for
-- a still-live period.
INSERT INTO notification_logs (workspace_id, subscription_id, period_end,
                               rule_offset_days, amount, currency)
SELECT s.workspace_id, s.id, s.current_period_end, r.offset_days, s.amount, s.currency
FROM subscriptions s
JOIN reminder_rules r
  ON r.workspace_id = s.workspace_id AND r.enabled
WHERE s.deleted_at IS NULL
  AND s.status IN ('trial', 'active')
  AND s.current_period_end IS NOT NULL
  AND s.current_period_end > now()
  AND s.current_period_end <= now() + make_interval(days => r.offset_days)
ON CONFLICT DO NOTHING;
