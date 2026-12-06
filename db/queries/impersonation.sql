-- name: GetBanchoUserStats :one
SELECT * FROM bancho_user_stats WHERE user_id = $1 AND mode = $2;

-- name: UpsertBanchoUserStats :exec
INSERT INTO bancho_user_stats (
    user_id, mode, base_pp, bonus_pp, base_rank, base_accuracy, base_ranked_score, base_total_score,
    base_plays, base_playtime, base_max_combo, base_total_hits,
    base_xh_count, base_x_count, base_sh_count, base_s_count, base_a_count, synced_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12,
    $13, $14, $15, $16, $17, now()
)
ON CONFLICT (user_id, mode) DO UPDATE SET
    base_pp = EXCLUDED.base_pp,
    bonus_pp = EXCLUDED.bonus_pp,
    base_rank = EXCLUDED.base_rank,
    base_accuracy = EXCLUDED.base_accuracy,
    base_ranked_score = EXCLUDED.base_ranked_score,
    base_total_score = EXCLUDED.base_total_score,
    base_plays = EXCLUDED.base_plays,
    base_playtime = EXCLUDED.base_playtime,
    base_max_combo = EXCLUDED.base_max_combo,
    base_total_hits = EXCLUDED.base_total_hits,
    base_xh_count = EXCLUDED.base_xh_count,
    base_x_count = EXCLUDED.base_x_count,
    base_sh_count = EXCLUDED.base_sh_count,
    base_s_count = EXCLUDED.base_s_count,
    base_a_count = EXCLUDED.base_a_count,
    synced_at = now();

-- name: ListBanchoBestScores :many
SELECT * FROM bancho_best_scores
WHERE user_id = $1 AND mode = $2
ORDER BY pp DESC, score DESC;

-- name: GetBanchoBestScoreByMap :one
SELECT * FROM bancho_best_scores
WHERE user_id = $1 AND map_md5 = $2 AND mode = $3 AND map_md5 <> ''
ORDER BY score DESC
LIMIT 1;

-- name: DeleteBanchoBestScores :exec
DELETE FROM bancho_best_scores WHERE user_id = $1 AND mode = $2;

-- name: InsertBanchoBestScore :exec
INSERT INTO bancho_best_scores (
    user_id, mode, bancho_score_id, beatmap_id, map_md5, score, pp, accuracy, max_combo, mods,
    n300, n100, n50, nmiss, nkatu, ngeki, grade, perfect, played_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
    $11, $12, $13, $14, $15, $16, $17, $18, $19
)
ON CONFLICT (user_id, mode, bancho_score_id) DO UPDATE SET
    beatmap_id = EXCLUDED.beatmap_id,
    map_md5 = EXCLUDED.map_md5,
    score = EXCLUDED.score,
    pp = EXCLUDED.pp,
    accuracy = EXCLUDED.accuracy,
    max_combo = EXCLUDED.max_combo,
    mods = EXCLUDED.mods,
    n300 = EXCLUDED.n300,
    n100 = EXCLUDED.n100,
    n50 = EXCLUDED.n50,
    nmiss = EXCLUDED.nmiss,
    nkatu = EXCLUDED.nkatu,
    ngeki = EXCLUDED.ngeki,
    grade = EXCLUDED.grade,
    perfect = EXCLUDED.perfect,
    played_at = EXCLUDED.played_at;
