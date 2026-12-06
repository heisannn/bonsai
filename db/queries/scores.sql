-- Score status: 0 = failed, 1 = submitted, 2 = best for (user, map, mode).

-- name: CreateScore :one
INSERT INTO scores (
    map_md5, user_id, mode, score, pp, accuracy, max_combo, mods,
    n300, n100, n50, nmiss, nkatu, ngeki, grade, perfect, passed, status, client_flags,
    online_checksum
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
    $20
)
RETURNING *;

-- name: GetScore :one
SELECT * FROM scores WHERE id = $1;

-- name: ScoreExistsByChecksum :one
SELECT EXISTS(
    SELECT 1 FROM scores
    WHERE online_checksum = $1 AND online_checksum <> ''
);

-- name: GetBestScore :one
SELECT * FROM scores
WHERE user_id = $1 AND map_md5 = $2 AND mode = $3 AND status = 2
ORDER BY id DESC LIMIT 1;

-- name: DemoteBestScores :exec
UPDATE scores SET status = 1
WHERE user_id = $1 AND map_md5 = $2 AND mode = $3 AND status = 2;

-- name: UpdateScoreStatus :exec
UPDATE scores SET status = $2 WHERE id = $1;

-- name: ListMapLeaderboard :many
-- Best scores on a map. Nullable filters are skipped when NULL; friends_only keeps
-- the viewer and their friends.
SELECT sqlc.embed(scores), users.name AS user_name, users.country AS user_country
FROM scores JOIN users ON users.id = scores.user_id
WHERE scores.map_md5 = @map_md5
  AND scores.mode = @mode
  AND scores.status = 2
  AND ((users.privileges & 1) = 1 OR users.id = @viewer_id::int)
  AND (sqlc.narg(mods)::int IS NULL OR scores.mods = sqlc.narg(mods)::int)
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text)
  AND (NOT @friends_only::bool
       OR scores.user_id = @viewer_id::int
       OR scores.user_id IN (SELECT friend_id FROM friendships WHERE friendships.user_id = @viewer_id::int))
ORDER BY CASE WHEN @order_by_pp::bool THEN scores.pp ELSE scores.score::double precision END DESC, scores.id
LIMIT @max_rows;

-- name: CountMapLeaderboard :one
SELECT count(*) FROM scores JOIN users ON users.id = scores.user_id
WHERE scores.map_md5 = @map_md5 AND scores.mode = @mode AND scores.status = 2
  AND ((users.privileges & 1) = 1 OR users.id = @viewer_id::int);

-- name: GetScoreRank :one
-- 1-based position of a score among unrestricted best scores on the same map.
SELECT (count(*) + 1)::int AS rank
FROM scores o JOIN users u ON u.id = o.user_id
WHERE o.map_md5 = @map_md5 AND o.mode = @mode AND o.status = 2 AND (u.privileges & 1) = 1
  AND CASE WHEN @order_by_pp::bool THEN o.pp > @pp::double precision ELSE o.score > @score::bigint END;

-- name: ListUserBestScores :many
SELECT scores.* FROM scores
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
WHERE scores.user_id = $1
  AND scores.mode = $2
  AND scores.status = 2
  AND beatmaps.status IN (2, 3)
ORDER BY scores.pp DESC
LIMIT @max_rows;

-- name: ListScoresForRecalc :many
-- Passing scores on leaderboard maps, grouped by map for pp recalculation.
SELECT sqlc.embed(scores), sqlc.embed(beatmaps)
FROM scores JOIN beatmaps ON beatmaps.md5 = scores.map_md5
WHERE scores.passed
  AND beatmaps.status IN (2, 3, 5)
  AND (NOT @only_zero::bool OR scores.pp = 0)
  AND (sqlc.narg(user_id)::int IS NULL OR scores.user_id = sqlc.narg(user_id)::int)
  AND (sqlc.narg(mode)::smallint IS NULL OR scores.mode = sqlc.narg(mode)::smallint)
ORDER BY scores.map_md5, scores.id;

-- name: UpdateScorePP :exec
UPDATE scores SET pp = $2 WHERE id = $1;

-- name: ListScoresForBestRecalc :many
-- Passing scores on leaderboard maps in pp-ordered modes (relax, autopilot),
-- grouped by (user, map, mode).
SELECT scores.* FROM scores
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
WHERE scores.passed
  AND scores.mode >= 4
  AND beatmaps.status IN (2, 3, 5)
  AND (sqlc.narg(user_id)::int IS NULL OR scores.user_id = sqlc.narg(user_id)::int)
  AND (sqlc.narg(mode)::smallint IS NULL OR scores.mode = sqlc.narg(mode)::smallint)
ORDER BY scores.user_id, scores.map_md5, scores.mode, scores.id;
