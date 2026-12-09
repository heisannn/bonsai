-- name: CreateUserStats :exec
INSERT INTO user_stats (user_id, mode)
SELECT @user_id::int, m FROM unnest(@modes::smallint[]) AS m
ON CONFLICT DO NOTHING;

-- name: GetUserStats :one
SELECT * FROM user_stats WHERE user_id = $1 AND mode = $2;

-- name: ListUserStats :many
SELECT * FROM user_stats WHERE user_id = $1 ORDER BY mode;

-- name: UpdateUserStats :exec
UPDATE user_stats SET
    total_score = $3,
    ranked_score = $4,
    pp = $5,
    plays = $6,
    playtime = $7,
    accuracy = $8,
    max_combo = $9,
    total_hits = $10,
    xh_count = $11,
    x_count = $12,
    sh_count = $13,
    s_count = $14,
    a_count = $15,
    bancho_rank = $16
WHERE user_id = $1 AND mode = $2;

-- name: IncrementReplayViews :exec
UPDATE user_stats SET replay_views = replay_views + 1 WHERE user_id = $1 AND mode = $2;

-- name: GetGlobalRank :one
-- Rank among unrestricted local users by pp; 0 when the user has no pp.
SELECT CASE WHEN s.pp = 0 THEN 0 ELSE (
    SELECT count(*) + 1 FROM user_stats o JOIN users u ON u.id = o.user_id
    WHERE o.mode = s.mode AND o.pp > s.pp AND (u.privileges & 1) = 1 AND u.bancho_user_id IS NULL
) END::int AS rank
FROM user_stats s WHERE s.user_id = $1 AND s.mode = $2;

-- name: ListUserStatsForRecalc :many
SELECT sqlc.embed(user_stats), sqlc.embed(users)
FROM user_stats JOIN users ON users.id = user_stats.user_id
WHERE (sqlc.narg(user_id)::int IS NULL OR user_stats.user_id = sqlc.narg(user_id)::int)
  AND (sqlc.narg(mode)::smallint IS NULL OR user_stats.mode = sqlc.narg(mode)::smallint)
ORDER BY user_stats.user_id, user_stats.mode;

-- name: UpdateUserStatsPP :exec
-- Touches only the pp-derived columns, so it never races counters a live
-- submission is updating.
UPDATE user_stats SET pp = $3, accuracy = $4, bancho_rank = $5
WHERE user_id = $1 AND mode = $2;

-- name: ListLeaderboardByPP :many
-- Unrestricted local users with pp, best first; walks user_stats_mode_pp_idx.
SELECT sqlc.embed(user_stats), sqlc.embed(users)
FROM user_stats JOIN users ON users.id = user_stats.user_id
WHERE user_stats.mode = @mode
  AND user_stats.pp > 0
  AND (users.privileges & 1) = 1
  AND users.bancho_user_id IS NULL
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text)
ORDER BY user_stats.pp DESC, user_stats.user_id ASC
LIMIT @max_rows OFFSET @row_offset;

-- name: CountLeaderboardByPP :one
SELECT count(*)
FROM user_stats JOIN users ON users.id = user_stats.user_id
WHERE user_stats.mode = @mode
  AND user_stats.pp > 0
  AND (users.privileges & 1) = 1
  AND users.bancho_user_id IS NULL
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text);

-- name: ListLeaderboardByScore :many
-- Unrestricted local users with ranked score, best first; walks
-- user_stats_mode_ranked_score_idx.
SELECT sqlc.embed(user_stats), sqlc.embed(users)
FROM user_stats JOIN users ON users.id = user_stats.user_id
WHERE user_stats.mode = @mode
  AND user_stats.ranked_score > 0
  AND (users.privileges & 1) = 1
  AND users.bancho_user_id IS NULL
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text)
ORDER BY user_stats.ranked_score DESC, user_stats.user_id ASC
LIMIT @max_rows OFFSET @row_offset;

-- name: CountLeaderboardByScore :one
SELECT count(*)
FROM user_stats JOIN users ON users.id = user_stats.user_id
WHERE user_stats.mode = @mode
  AND user_stats.ranked_score > 0
  AND (users.privileges & 1) = 1
  AND users.bancho_user_id IS NULL
  AND (sqlc.narg(country)::text IS NULL OR users.country = sqlc.narg(country)::text);

-- name: GetCountryRank :one
-- Rank among unrestricted local users of the same country by pp; 0 when the user has no pp.
SELECT CASE WHEN s.pp = 0 THEN 0 ELSE (
    SELECT count(*) + 1 FROM user_stats o JOIN users u ON u.id = o.user_id
    WHERE o.mode = s.mode AND o.pp > s.pp AND (u.privileges & 1) = 1 AND u.bancho_user_id IS NULL
      AND u.country = su.country
) END::int AS rank
FROM user_stats s JOIN users su ON su.id = s.user_id
WHERE s.user_id = $1 AND s.mode = $2;

-- name: GetServerStats :one
SELECT
    count(*) AS registered_users,
    (SELECT count(*) FROM scores) AS total_scores,
    (SELECT count(DISTINCT user_id) FROM bancho_sessions WHERE last_seen_at >= @since) AS online_users
FROM users
WHERE (privileges & 1) = 1 AND bancho_user_id IS NULL;
