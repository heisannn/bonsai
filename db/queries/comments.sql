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

-- name: ListWebComments :many
SELECT sqlc.embed(comments), sqlc.embed(users)
FROM comments JOIN users ON users.id = comments.user_id
WHERE comments.target_type = @target_type AND comments.target_id = @target_id
  AND ((users.privileges & 1) = 1 OR @include_restricted::bool OR users.id = @viewer_id::int)
ORDER BY comments.created_at DESC, comments.id DESC
LIMIT @max_rows OFFSET @row_offset;

-- name: CountWebComments :one
SELECT count(*)::int
FROM comments JOIN users ON users.id = comments.user_id
WHERE comments.target_type = @target_type AND comments.target_id = @target_id
  AND ((users.privileges & 1) = 1 OR @include_restricted::bool OR users.id = @viewer_id::int);
