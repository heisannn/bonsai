-- name: CreateDirectMessage :one
INSERT INTO direct_messages (from_id, to_id, msg) VALUES ($1, $2, $3) RETURNING *;

-- name: ListUnreadDirectMessages :many
SELECT sqlc.embed(direct_messages), users.name AS from_name
FROM direct_messages JOIN users ON users.id = direct_messages.from_id
WHERE direct_messages.to_id = $1 AND NOT direct_messages.read
ORDER BY direct_messages.id;

-- name: MarkDirectMessagesRead :exec
UPDATE direct_messages SET read = TRUE WHERE to_id = $1 AND from_id = $2 AND NOT read;

-- name: MarkAllDirectMessagesRead :exec
UPDATE direct_messages SET read = TRUE WHERE to_id = $1 AND NOT read;
