-- workspace_currencies: the workspace's configured currency set.
-- Rates live in exchange_rates (dated, insert-only).

-- name: ListWorkspaceCurrencies :many
SELECT workspace_id, code, created_at, updated_at
FROM workspace_currencies
WHERE workspace_id = $1
ORDER BY code;

-- name: AddWorkspaceCurrency :execrows
INSERT INTO workspace_currencies (workspace_id, code)
VALUES ($1, $2)
ON CONFLICT (workspace_id, code) DO NOTHING;

-- name: DeleteWorkspaceCurrency :execrows
DELETE FROM workspace_currencies
WHERE workspace_id = $1 AND code = $2;

-- name: ListWorkspaceCurrenciesWithBase :many
-- Per workspace: the base currency plus every configured quote code —
-- the frankfurter refresh iterates these.
SELECT w.id AS workspace_id, w.base_currency, c.code AS quote_currency
FROM workspaces w
LEFT JOIN workspace_currencies c ON c.workspace_id = w.id
ORDER BY w.id, c.code;
