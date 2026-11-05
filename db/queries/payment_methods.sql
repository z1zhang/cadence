-- payment_methods: workspace-scoped CRUD. Only display metadata —
-- never card numbers or credentials (plan §4.6).

-- name: CreatePaymentMethod :one
INSERT INTO payment_methods (workspace_id, name, description, sort_order, is_system)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, workspace_id, name, description, sort_order, is_system, created_at, updated_at;

-- name: ListPaymentMethods :many
SELECT id, workspace_id, name, description, sort_order, is_system, created_at, updated_at
FROM payment_methods
WHERE workspace_id = $1
ORDER BY sort_order, name;

-- name: GetPaymentMethod :one
SELECT id, workspace_id, name, description, sort_order, is_system, created_at, updated_at
FROM payment_methods
WHERE id = $1 AND workspace_id = $2;

-- name: UpdatePaymentMethod :exec
UPDATE payment_methods
SET name = $3, description = $4, sort_order = $5, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: DeletePaymentMethod :execrows
DELETE FROM payment_methods
WHERE id = $1 AND workspace_id = $2;

-- name: GetPaymentMethodByName :one
SELECT id, workspace_id, name, description, sort_order, is_system, created_at, updated_at
FROM payment_methods
WHERE workspace_id = $1 AND name = $2;
