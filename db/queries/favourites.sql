-- name: AddFavourite :execrows
INSERT INTO favourites (user_id, set_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListFavouriteSetIDs :many
SELECT set_id FROM favourites WHERE user_id = $1 ORDER BY created_at;

-- name: CountFavouritesBySetIDs :many
SELECT set_id, count(*)::int AS favourites
FROM favourites WHERE set_id = ANY(@set_ids::int[])
GROUP BY set_id;
