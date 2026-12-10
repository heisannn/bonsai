-- name: CreateSession :one
INSERT INTO bancho_sessions (token, user_id, client_version, client_hash, country, latitude, longitude)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSession :one
SELECT * FROM bancho_sessions WHERE token = $1;

-- name: GetLatestSessionByUser :one
SELECT * FROM bancho_sessions WHERE user_id = $1 ORDER BY last_seen_at DESC LIMIT 1;

-- name: TouchSession :execrows
UPDATE bancho_sessions SET last_seen_at = now() WHERE token = $1;

-- name: UpdateSessionMode :exec
UPDATE bancho_sessions SET mode = $2, last_seen_at = now() WHERE token = $1;

-- name: DeleteSession :exec
DELETE FROM bancho_sessions WHERE token = $1;

-- name: DeleteSessionsByUser :exec
DELETE FROM bancho_sessions WHERE user_id = $1;

-- name: DeleteStaleSessions :execrows
DELETE FROM bancho_sessions WHERE last_seen_at < @before;

-- name: ListOnlineSessions :many
SELECT sqlc.embed(bancho_sessions), sqlc.embed(users)
FROM bancho_sessions JOIN users ON users.id = bancho_sessions.user_id
WHERE bancho_sessions.last_seen_at >= @since
ORDER BY bancho_sessions.created_at;

-- name: ListOnlineUsers :many
SELECT users.* FROM users
WHERE EXISTS (
    SELECT 1 FROM bancho_sessions
    WHERE bancho_sessions.user_id = users.id AND bancho_sessions.last_seen_at > @since
)
ORDER BY users.id ASC;
