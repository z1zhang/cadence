-- users: identity queries.

-- name: CreateUser :one
INSERT INTO users (email, password_hash, display_name)
VALUES ($1, $2, $3)
RETURNING id, email, display_name, created_at, updated_at;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, display_name, created_at, updated_at
FROM users
WHERE lower(email) = lower($1);

-- name: GetUserByID :one
SELECT id, email, password_hash, display_name, created_at, updated_at
FROM users
WHERE id = $1;

-- name: UpdateUserPassword :exec
UPDATE users
SET password_hash = $2, updated_at = now()
WHERE id = $1;

-- name: UpdateUserProfile :exec
UPDATE users
SET display_name = $2, updated_at = now()
WHERE id = $1;

-- name: UserEmailExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = lower($1));
