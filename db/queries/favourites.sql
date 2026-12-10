-- name: AddFavourite :execrows
INSERT INTO favourites (user_id, set_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: ListFavouriteSetIDs :many
SELECT set_id FROM favourites WHERE user_id = $1 ORDER BY created_at;

-- name: CountFavouritesBySetIDs :many
SELECT set_id, count(*)::int AS favourites
FROM favourites WHERE set_id = ANY(@set_ids::int[])
GROUP BY set_id;

-- name: RemoveFavourite :execrows
DELETE FROM favourites WHERE user_id = $1 AND set_id = $2;

-- name: HasFavourited :one
SELECT EXISTS (SELECT 1 FROM favourites WHERE user_id = $1 AND set_id = $2);

-- name: ListFavouritedSetIDsIn :many
SELECT set_id FROM favourites WHERE user_id = $1 AND set_id = ANY(@set_ids::int[]);

-- name: ListUserFavouriteBeatmapsets :many
SELECT sqlc.embed(beatmapsets)
FROM favourites JOIN beatmapsets ON beatmapsets.id = favourites.set_id
WHERE favourites.user_id = $1
ORDER BY favourites.created_at DESC, beatmapsets.id DESC
LIMIT @max_rows OFFSET @row_offset;
