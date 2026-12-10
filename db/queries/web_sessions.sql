-- name: CreateWebSession :one
INSERT INTO web_sessions (token_hash, user_id, expires_at)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetWebSession :one
SELECT sqlc.embed(web_sessions), sqlc.embed(users)
FROM web_sessions JOIN users ON users.id = web_sessions.user_id
WHERE web_sessions.token_hash = $1 AND web_sessions.expires_at > now();

-- name: TouchWebSession :exec
-- A NULL expires_at keeps the current expiry.
UPDATE web_sessions SET
    last_seen_at = now(),
    expires_at = COALESCE(sqlc.narg(expires_at)::timestamptz, expires_at)
WHERE token_hash = @token_hash;

-- name: DeleteWebSession :exec
DELETE FROM web_sessions WHERE token_hash = $1;

-- name: DeleteWebSessionsByUser :exec
DELETE FROM web_sessions WHERE user_id = $1;

-- name: DeleteExpiredWebSessions :execrows
DELETE FROM web_sessions WHERE expires_at <= now();

-- name: DeleteOtherWebSessionsByUser :exec
DELETE FROM web_sessions WHERE user_id = $1 AND token_hash <> $2;
