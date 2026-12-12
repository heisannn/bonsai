-- Score status: 0 = failed, 1 = submitted, 2 = best for (user, map, mode).

-- name: CreateScore :one
INSERT INTO scores (
    map_md5, user_id, mode, score, pp, accuracy, max_combo, mods,
    n300, n100, n50, nmiss, nkatu, ngeki, grade, perfect, passed, status, client_flags,
    online_checksum, pp_calculated
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19,
    $20, $21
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

-- name: ListWebMapLeaderboard :many
-- ListMapLeaderboard for api.*: impersonation users are left out, as in
-- ListUserFirstPlaceScores and the rankings, and paging happens in SQL.
SELECT sqlc.embed(scores), sqlc.embed(users)
FROM scores JOIN users ON users.id = scores.user_id
WHERE scores.map_md5 = @map_md5
  AND scores.mode = @mode
  AND scores.status = 2
  AND users.bancho_user_id IS NULL
  AND ((users.privileges & 1) = 1 OR users.id = @viewer_id::int)
  AND (sqlc.narg(mods)::int IS NULL OR scores.mods = sqlc.narg(mods)::int)
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text)
  AND (NOT @friends_only::bool
       OR scores.user_id = @viewer_id::int
       OR scores.user_id IN (SELECT friend_id FROM friendships WHERE friendships.user_id = @viewer_id::int))
ORDER BY CASE WHEN @order_by_pp::bool THEN scores.pp ELSE scores.score::double precision END DESC, scores.id
LIMIT @max_rows OFFSET @row_offset;

-- name: GetWebScoreRank :one
-- GetScoreRank among the scores ListWebMapLeaderboard shows.
SELECT (count(*) + 1)::int AS rank
FROM scores o JOIN users u ON u.id = o.user_id
WHERE o.map_md5 = @map_md5 AND o.mode = @mode AND o.status = 2 AND (u.privileges & 1) = 1
  AND u.bancho_user_id IS NULL
  AND CASE WHEN @order_by_pp::bool THEN o.pp > @pp::double precision ELSE o.score > @score::bigint END;

-- name: ListUserPPScores :many
-- Stable scores use the same total and legacy score. Preserve each mod
-- group's pp and score winners before limiting the pool for bonus pp.
-- Dry runs need every pass to simulate pp changes before choosing winners.
WITH candidates AS (
    SELECT s.id, s.map_md5, s.pp, s.score,
           -- NC implies DT and PF implies SD in stable mod bitmasks.
           s.mods | ((s.mods & 512) >> 3) | ((s.mods & 16384) >> 9) AS mod_set
    FROM scores s JOIN beatmaps b ON b.md5 = s.map_md5
    WHERE s.user_id = @user_id AND s.mode = @mode AND s.passed
      AND b.status IN (2, 3) AND (s.pp_calculated OR @all_passes::bool)
), ranked AS (
    SELECT id,
           row_number() OVER (PARTITION BY map_md5, mod_set ORDER BY pp DESC, id) AS pp_rank,
           row_number() OVER (PARTITION BY map_md5, mod_set ORDER BY score DESC, id) AS score_rank
    FROM candidates
)
SELECT scores.* FROM ranked JOIN scores ON scores.id = ranked.id
WHERE @all_passes::bool OR ranked.pp_rank = 1 OR ranked.score_rank = 1
ORDER BY scores.pp DESC, scores.id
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
UPDATE scores SET pp = $2, pp_calculated = $3 WHERE id = $1;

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

-- name: ListUserBestScoresWithMaps :many
-- Select the highest pp per map before paginating the profile.
WITH best AS (
    SELECT DISTINCT ON (s.map_md5) s.id
    FROM scores s
    WHERE s.user_id = @user_id AND s.mode = @mode AND s.passed AND s.pp_calculated
    ORDER BY s.map_md5, s.pp DESC, s.id
)
SELECT sqlc.embed(scores), sqlc.embed(beatmaps)
FROM best JOIN scores ON scores.id = best.id
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
WHERE beatmaps.status IN (2, 3)
ORDER BY scores.pp DESC, scores.id
LIMIT @max_rows OFFSET @row_offset;

-- name: ListUserRecentScores :many
SELECT sqlc.embed(scores), sqlc.embed(beatmaps), sqlc.embed(beatmapsets)
FROM scores
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
JOIN beatmapsets ON beatmapsets.id = beatmaps.set_id
WHERE scores.user_id = @user_id
  AND scores.mode = @mode
  AND (@include_fails::bool OR scores.passed)
ORDER BY scores.played_at DESC, scores.id DESC
LIMIT @max_rows OFFSET @row_offset;

-- name: ListUserFirstPlaceScores :many
-- Best scores that no unrestricted local user beats on a leaderboard map; ties
-- go to the earlier (smaller id) score. Impersonation users are excluded.
SELECT sqlc.embed(scores), sqlc.embed(beatmaps), sqlc.embed(beatmapsets)
FROM scores
JOIN users su ON su.id = scores.user_id
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
JOIN beatmapsets ON beatmapsets.id = beatmaps.set_id
WHERE scores.user_id = @user_id
  AND su.bancho_user_id IS NULL
  AND scores.mode = @mode
  AND scores.status = 2
  AND beatmaps.status IN (2, 3, 5)
  AND NOT EXISTS (
    SELECT 1 FROM scores o JOIN users u ON u.id = o.user_id
    WHERE o.map_md5 = scores.map_md5
      AND o.mode = scores.mode
      AND o.status = 2
      AND o.id <> scores.id
      AND (u.privileges & 1) = 1
      AND u.bancho_user_id IS NULL
      AND CASE WHEN @order_by_pp::bool
               THEN o.pp > scores.pp OR (o.pp = scores.pp AND o.id < scores.id)
               ELSE o.score > scores.score OR (o.score = scores.score AND o.id < scores.id) END
  )
ORDER BY scores.played_at DESC, scores.id DESC
LIMIT @max_rows OFFSET @row_offset;

-- name: GetScoreWithDetails :one
SELECT sqlc.embed(scores), sqlc.embed(users), sqlc.embed(beatmaps), sqlc.embed(beatmapsets)
FROM scores
JOIN users ON users.id = scores.user_id
JOIN beatmaps ON beatmaps.md5 = scores.map_md5
JOIN beatmapsets ON beatmapsets.id = beatmaps.set_id
WHERE scores.id = $1;

-- name: GetLatestPlay :one
-- A beatmap update can replace the MD5 without removing historical plays.
SELECT sqlc.embed(scores), coalesce(b.id, 0)::int AS beatmap_id,
       coalesce(b.version, '')::text AS version, coalesce(bs.artist, '')::text AS artist,
       coalesce(bs.title, '')::text AS title
FROM scores
LEFT JOIN beatmaps b ON b.md5 = scores.map_md5
LEFT JOIN beatmapsets bs ON bs.id = b.set_id
WHERE scores.user_id = @user_id AND scores.mode = @mode
ORDER BY scores.played_at DESC, scores.id DESC
LIMIT 1;
