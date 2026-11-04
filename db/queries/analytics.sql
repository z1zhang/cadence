-- analytics: statistics queries (plan §4.1, §4.9).
--
-- ACTUAL figures come ONLY from confirmed payment records, using the
-- frozen exchange snapshots (base_amount) — never from subscription
-- prices. FORECAST figures are computed in Go from live subscriptions
-- via pkg/recurrence; they never touch this file.

-- name: CountLiveSubscriptions :one
SELECT count(*)::bigint
FROM subscriptions
WHERE workspace_id = $1
  AND deleted_at IS NULL
  AND status IN ('trial', 'active');

-- name: ListLiveSubscriptionCosts :many
SELECT id, workspace_id, name, amount, currency, billing_interval, billing_unit,
       start_date, anchor_date, current_period_start, current_period_end,
       next_billing_date, auto_renew, cancel_at_period_end, status
FROM subscriptions
WHERE workspace_id = $1
  AND deleted_at IS NULL
  AND status IN ('trial', 'active');

-- name: CountExpiringBetween :one
SELECT count(*)::bigint
FROM subscriptions
WHERE workspace_id = $1
  AND deleted_at IS NULL
  AND status IN ('trial', 'active')
  AND current_period_end IS NOT NULL
  AND current_period_end >= $2
  AND current_period_end < $3;

-- name: TotalSpent :one
-- Actual, base currency, from frozen snapshots only.
SELECT COALESCE(SUM(
    CASE WHEN record_type = 'charge'
         THEN COALESCE(base_amount, amount)
         ELSE -COALESCE(base_amount, amount) END
), 0)::numeric AS total
FROM payment_records
WHERE workspace_id = $1
  AND status = 'confirmed';

-- name: ActualByMonth :many
-- Actual spending grouped by the charge's paid_at month; refunds count
-- against the month they were paid (v1.1).
SELECT date_trunc('month', paid_at)::date AS month,
       COALESCE(SUM(
           CASE WHEN record_type = 'charge'
                THEN COALESCE(base_amount, amount)
                ELSE -COALESCE(base_amount, amount) END
       ), 0)::numeric AS total
FROM payment_records
WHERE workspace_id = $1
  AND status = 'confirmed'
  AND paid_at >= $2
GROUP BY 1
ORDER BY 1;

-- name: ActualByCategory :many
-- Actual net spending per category (base currency, snapshots).
SELECT COALESCE(c.name, 'Uncategorized') AS category,
       COALESCE(SUM(
           CASE WHEN pr.record_type = 'charge'
                THEN COALESCE(pr.base_amount, pr.amount)
                ELSE -COALESCE(pr.base_amount, pr.amount) END
       ), 0)::numeric AS total
FROM payment_records pr
LEFT JOIN subscriptions s ON s.id = pr.subscription_id
LEFT JOIN categories c ON c.id = s.category_id
WHERE pr.workspace_id = $1
  AND pr.status = 'confirmed'
GROUP BY 1
ORDER BY 2 DESC;

-- name: ActualByCurrency :many
-- Actual net spending in the ORIGINAL payment currencies.
SELECT pr.currency AS currency,
       COALESCE(SUM(
           CASE WHEN pr.record_type = 'charge' THEN pr.amount ELSE -pr.amount END
       ), 0)::numeric AS total
FROM payment_records pr
WHERE pr.workspace_id = $1
  AND pr.status = 'confirmed'
GROUP BY 1
ORDER BY 2 DESC;
