-- payments: charge/refund records. Immutable financial fields are
-- never updated — corrections void and recreate (v1.1).

-- name: CreatePayment :one
INSERT INTO payment_records (
    workspace_id, subscription_id, record_type, parent_payment_id,
    amount, currency, paid_at, payment_method_id, transaction_id,
    billing_period_start, billing_period_end,
    status, notes, base_amount, base_currency, exchange_rate
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7, $8, $9,
    $10, $11,
    $12, $13, $14, $15, $16
)
RETURNING *;

-- name: GetPayment :one
SELECT * FROM payment_records
WHERE id = $1 AND workspace_id = $2 AND status <> 'voided';

-- name: GetPaymentIncludingVoided :one
SELECT * FROM payment_records
WHERE id = $1 AND workspace_id = $2;

-- name: ListPayments :many
SELECT * FROM payment_records
WHERE workspace_id = $1
  AND status <> 'voided'
  AND (sqlc.narg('subscription_id')::uuid IS NULL OR subscription_id = sqlc.narg('subscription_id'))
  AND (sqlc.narg('record_type')::text IS NULL OR record_type = sqlc.narg('record_type'))
ORDER BY paid_at DESC, created_at DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: CountPayments :one
SELECT count(*)::bigint
FROM payment_records
WHERE workspace_id = $1
  AND status <> 'voided'
  AND (sqlc.narg('subscription_id')::uuid IS NULL OR subscription_id = sqlc.narg('subscription_id'))
  AND (sqlc.narg('record_type')::text IS NULL OR record_type = sqlc.narg('record_type'));

-- name: UpdatePaymentMetadata :exec
-- Only non-financial fields; amount/currency/paid_at/rates are
-- immutable by design (v1.1) and simply have no update path.
UPDATE payment_records SET
    notes = sqlc.arg('notes'),
    transaction_id = sqlc.narg('transaction_id'),
    payment_method_id = sqlc.narg('payment_method_id'),
    billing_period_start = sqlc.narg('billing_period_start'),
    billing_period_end = sqlc.narg('billing_period_end'),
    updated_at = now()
WHERE id = sqlc.arg('id')
  AND workspace_id = sqlc.arg('workspace_id')
  AND status = 'confirmed';

-- name: VoidPayment :execrows
UPDATE payment_records SET
    status = 'voided',
    voided_at = now(),
    updated_at = now()
WHERE id = $1 AND workspace_id = $2 AND status = 'confirmed';

-- name: SumConfirmedRefundsForParent :one
SELECT COALESCE(SUM(amount), 0)::numeric
FROM payment_records
WHERE parent_payment_id = $1
  AND workspace_id = $2
  AND status = 'confirmed'
  AND record_type = 'refund';

-- name: CountConfirmedRefundsForParent :one
SELECT count(*)::bigint
FROM payment_records
WHERE parent_payment_id = $1
  AND workspace_id = $2
  AND status = 'confirmed'
  AND record_type = 'refund';

-- name: GetPaymentForUpdate :one
-- Row lock for refund/void invariant checks: the caller holds the
-- charge row while validating refundable balance / dependent refunds,
-- so concurrent writers serialize on the lock instead of racing.
SELECT * FROM payment_records
WHERE id = $1 AND workspace_id = $2 AND status <> 'voided'
FOR UPDATE;
