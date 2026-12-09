-- name: AddFavourite :execrows
INSERT INTO favourites (user_id, set_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListFavouriteSetIDs :many
SELECT set_id FROM favourites WHERE user_id = $1 ORDER BY created_at;

-- name: CountBeatmapsetFavourites :one
SELECT count(*) FROM favourites WHERE set_id = $1;
