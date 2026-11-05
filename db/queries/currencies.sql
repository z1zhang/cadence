-- workspace_currencies: the workspace's configured currency set with
-- manual rates to the workspace base currency (display conversion only).

-- name: ListWorkspaceCurrencies :many
SELECT workspace_id, code, rate_to_base, created_at, updated_at
FROM workspace_currencies
WHERE workspace_id = $1
ORDER BY code;

-- name: UpsertWorkspaceCurrency :one
INSERT INTO workspace_currencies (workspace_id, code, rate_to_base)
VALUES ($1, $2, $3)
ON CONFLICT (workspace_id, code) DO UPDATE
SET rate_to_base = EXCLUDED.rate_to_base, updated_at = NOW()
RETURNING workspace_id, code, rate_to_base, created_at, updated_at;

-- name: DeleteWorkspaceCurrency :execrows
DELETE FROM workspace_currencies
WHERE workspace_id = $1 AND code = $2;
