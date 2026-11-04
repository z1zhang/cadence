-- subscriptions: workspace-scoped CRUD + period/status transitions.
-- All money as NUMERIC mapped to decimal.Decimal; amounts never float.

-- name: CreateSubscription :one
INSERT INTO subscriptions (
    workspace_id, name, logo_url, website_url, management_url, description,
    category_id, payment_method_id, amount, currency,
    billing_interval, billing_unit,
    start_date, current_period_start, current_period_end, next_billing_date,
    trial_end, auto_renew, cancel_at_period_end,
    status, notes
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10,
    $11, $12,
    $13, $14, $15, $16,
    $17, $18, $19,
    $20, $21
)
RETURNING id, workspace_id, name, logo_url, website_url, management_url, description,
          category_id, payment_method_id, amount, currency,
          billing_interval, billing_unit,
          start_date, current_period_start, current_period_end, next_billing_date,
          trial_end, auto_renew, cancel_at_period_end,
          status, notes, deleted_at, created_at, updated_at;

-- name: GetSubscription :one
SELECT id, workspace_id, name, logo_url, website_url, management_url, description,
       category_id, payment_method_id, amount, currency,
       billing_interval, billing_unit,
       start_date, current_period_start, current_period_end, next_billing_date,
       trial_end, auto_renew, cancel_at_period_end,
       status, notes, deleted_at, created_at, updated_at
FROM subscriptions
WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL;

-- name: ListSubscriptions :many
SELECT id, workspace_id, name, logo_url, website_url, management_url, description,
       category_id, payment_method_id, amount, currency,
       billing_interval, billing_unit,
       start_date, current_period_start, current_period_end, next_billing_date,
       trial_end, auto_renew, cancel_at_period_end,
       status, notes, deleted_at, created_at, updated_at
FROM subscriptions
WHERE workspace_id = $1
  AND deleted_at IS NULL
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('category_id')::uuid IS NULL OR category_id = sqlc.narg('category_id'))
ORDER BY
    CASE WHEN sqlc.arg('sort_by')::text = 'next_billing_date' THEN next_billing_date END ASC NULLS LAST,
    CASE WHEN sqlc.arg('sort_by')::text = 'name' THEN name END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'amount' THEN amount END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'created_at' THEN created_at END ASC,
    CASE WHEN sqlc.arg('sort_by')::text = 'name_desc' THEN name END DESC,
    CASE WHEN sqlc.arg('sort_by')::text = 'amount_desc' THEN amount END DESC,
    CASE WHEN sqlc.arg('sort_by')::text = 'created_at_desc' THEN created_at END DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: CountSubscriptions :one
SELECT count(*)::bigint
FROM subscriptions
WHERE workspace_id = $1
  AND deleted_at IS NULL
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'));

-- name: UpdateSubscription :exec
UPDATE subscriptions SET
    name = sqlc.arg('name'),
    logo_url = sqlc.narg('logo_url'),
    website_url = sqlc.narg('website_url'),
    management_url = sqlc.narg('management_url'),
    description = sqlc.arg('description'),
    category_id = sqlc.narg('category_id'),
    payment_method_id = sqlc.narg('payment_method_id'),
    amount = sqlc.arg('amount'),
    currency = sqlc.arg('currency'),
    billing_interval = sqlc.arg('billing_interval'),
    billing_unit = sqlc.arg('billing_unit'),
    start_date = sqlc.arg('start_date'),
    trial_end = sqlc.narg('trial_end'),
    auto_renew = sqlc.arg('auto_renew'),
    notes = sqlc.arg('notes'),
    updated_at = now()
WHERE id = sqlc.arg('id') AND workspace_id = sqlc.arg('workspace_id');

-- name: SetSubscriptionPeriod :exec
UPDATE subscriptions SET
    current_period_start = sqlc.arg('period_start'),
    current_period_end = sqlc.arg('period_end'),
    next_billing_date = sqlc.arg('next_billing_date'),
    status = sqlc.arg('status'),
    cancel_at_period_end = sqlc.arg('cancel_at_period_end'),
    updated_at = now()
WHERE id = sqlc.arg('id') AND workspace_id = sqlc.arg('workspace_id');

-- name: ArchiveSubscription :exec
UPDATE subscriptions SET
    deleted_at = now(),
    status = 'cancelled',
    updated_at = now()
WHERE id = $1 AND workspace_id = $2 AND deleted_at IS NULL;

-- name: ListActiveSubscriptionIDsDue :many
SELECT id, workspace_id, next_billing_date, current_period_start, current_period_end,
       billing_interval, billing_unit, status, auto_renew, cancel_at_period_end
FROM subscriptions
WHERE deleted_at IS NULL
  AND status IN ('trial', 'active')
  AND next_billing_date IS NOT NULL
  AND next_billing_date <= $1
ORDER BY next_billing_date;
