-- name: UpsertRating :exec
INSERT INTO ratings (user_id, map_md5, rating) VALUES ($1, $2, $3)
ON CONFLICT (user_id, map_md5) DO UPDATE SET rating = EXCLUDED.rating;

-- name: HasRated :one
SELECT EXISTS (SELECT 1 FROM ratings WHERE user_id = $1 AND map_md5 = $2);

-- name: GetAverageRating :one
SELECT COALESCE(avg(rating), 0)::double precision AS average FROM ratings WHERE map_md5 = $1;
