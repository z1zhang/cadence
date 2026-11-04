-- sessions: opaque cookie-token sessions. The cookie holds a random
-- token; the database stores only its SHA-256 hash.

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, expires_at, ip, user_agent)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, user_id, created_at, expires_at;

-- name: GetValidSessionByTokenHash :one
SELECT s.id, s.user_id, s.token_hash, s.created_at, s.expires_at,
       u.email, u.display_name
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.expires_at > now();

-- name: TouchSession :exec
UPDATE sessions
SET last_seen_at = now(), ip = $2, user_agent = $3
WHERE id = $1;

-- name: RevokeSession :exec
UPDATE sessions
SET revoked_at = now()
WHERE id = $1 AND user_id = $2;

-- name: RevokeAllUserSessions :execrows
UPDATE sessions
SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at < now() OR revoked_at < now() - interval '30 days';
