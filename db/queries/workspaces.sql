-- workspaces + membership.

-- name: CreateWorkspace :one
INSERT INTO workspaces (name, type, base_currency, timezone)
VALUES ($1, $2, $3, $4)
RETURNING id, name, type, base_currency, timezone, created_at, updated_at, display_converted;

-- name: AddWorkspaceMember :exec
INSERT INTO workspace_members (workspace_id, user_id, role)
VALUES ($1, $2, $3);

-- name: GetWorkspaceByID :one
SELECT id, name, type, base_currency, timezone, created_at, updated_at, display_converted
FROM workspaces
WHERE id = $1;

-- name: GetUserRole :one
SELECT role
FROM workspace_members
WHERE workspace_id = $1 AND user_id = $2;

-- name: ListWorkspacesForUser :many
SELECT w.id, w.name, w.type, w.base_currency, w.timezone, w.created_at, w.updated_at,
       w.display_converted,
       m.role
FROM workspaces w
JOIN workspace_members m ON m.workspace_id = w.id
WHERE m.user_id = $1
ORDER BY m.created_at;

-- name: GetPersonalWorkspaceForUser :one
SELECT w.id, w.name, w.type, w.base_currency, w.timezone, w.created_at, w.updated_at, w.display_converted
FROM workspaces w
JOIN workspace_members m ON m.workspace_id = w.id
WHERE m.user_id = $1 AND w.type = 'personal'
ORDER BY m.created_at
LIMIT 1;

-- name: UpdateWorkspace :exec
UPDATE workspaces
SET name = $2, base_currency = $3, timezone = $4, display_converted = $5, updated_at = now()
WHERE id = $1;

-- name: CountUsersInWorkspace :one
SELECT count(*)::bigint
FROM workspace_members
WHERE workspace_id = $1;
