-- name: ListChannels :many
SELECT * FROM channels ORDER BY name;

-- name: GetChannel :one
SELECT * FROM channels WHERE name = $1;
