-- categories: workspace-scoped CRUD.

-- name: CreateCategory :one
INSERT INTO categories (workspace_id, name, icon, color, sort_order, is_system)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, name, icon, color, sort_order, is_system, created_at, updated_at;

-- name: ListCategories :many
SELECT id, workspace_id, name, icon, color, sort_order, is_system, created_at, updated_at
FROM categories
WHERE workspace_id = $1
ORDER BY sort_order, name;

-- name: GetCategory :one
SELECT id, workspace_id, name, icon, color, sort_order, is_system, created_at, updated_at
FROM categories
WHERE id = $1 AND workspace_id = $2;

-- name: UpdateCategory :exec
UPDATE categories
SET name = $3, icon = $4, color = $5, sort_order = $6, updated_at = now()
WHERE id = $1 AND workspace_id = $2;

-- name: DeleteCategory :execrows
DELETE FROM categories
WHERE id = $1 AND workspace_id = $2;

-- name: CountCategories :one
SELECT count(*)::bigint
FROM categories
WHERE workspace_id = $1;

-- name: GetCategoryByName :one
SELECT id, workspace_id, name, icon, color, sort_order, is_system, created_at, updated_at
FROM categories
WHERE workspace_id = $1 AND name = $2;
