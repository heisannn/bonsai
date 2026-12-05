-- name: CreateComment :one
INSERT INTO comments (target_id, target_type, user_id, time_ms, comment, colour)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListComments :many
SELECT sqlc.embed(comments), users.name AS user_name, users.privileges AS user_privileges
FROM comments JOIN users ON users.id = comments.user_id
WHERE (comments.target_type = 'replay' AND comments.target_id = @score_id::bigint)
   OR (comments.target_type = 'map' AND comments.target_id = @map_id::bigint)
   OR (comments.target_type = 'song' AND comments.target_id = @set_id::bigint)
ORDER BY comments.time_ms, comments.id;
