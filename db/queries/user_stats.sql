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
