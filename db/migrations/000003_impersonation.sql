ALTER TABLE users
    ADD COLUMN IF NOT EXISTS bancho_user_id INTEGER;

CREATE INDEX IF NOT EXISTS users_bancho_user_id_idx
    ON users (bancho_user_id)
    WHERE bancho_user_id IS NOT NULL;

ALTER TABLE user_stats
    ADD COLUMN IF NOT EXISTS bancho_rank INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS bancho_user_stats (
    user_id           INTEGER          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mode              SMALLINT         NOT NULL,
    base_pp           DOUBLE PRECISION NOT NULL DEFAULT 0,
    bonus_pp          DOUBLE PRECISION NOT NULL DEFAULT 0,
    base_rank         INTEGER          NOT NULL DEFAULT 0,
    base_accuracy     DOUBLE PRECISION NOT NULL DEFAULT 0,
    base_ranked_score BIGINT           NOT NULL DEFAULT 0,
    base_total_score  BIGINT           NOT NULL DEFAULT 0,
    base_plays        INTEGER          NOT NULL DEFAULT 0,
    base_playtime     INTEGER          NOT NULL DEFAULT 0,
    base_max_combo    INTEGER          NOT NULL DEFAULT 0,
    base_total_hits   INTEGER          NOT NULL DEFAULT 0,
    base_xh_count     INTEGER          NOT NULL DEFAULT 0,
    base_x_count      INTEGER          NOT NULL DEFAULT 0,
    base_sh_count     INTEGER          NOT NULL DEFAULT 0,
    base_s_count      INTEGER          NOT NULL DEFAULT 0,
    base_a_count      INTEGER          NOT NULL DEFAULT 0,
    synced_at         TIMESTAMPTZ      NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, mode)
);

CREATE TABLE IF NOT EXISTS bancho_best_scores (
    user_id         INTEGER          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mode            SMALLINT         NOT NULL,
    bancho_score_id BIGINT           NOT NULL,
    beatmap_id      INTEGER          NOT NULL,
    map_md5         TEXT             NOT NULL DEFAULT '',
    score           BIGINT           NOT NULL DEFAULT 0,
    pp              DOUBLE PRECISION NOT NULL DEFAULT 0,
    accuracy        DOUBLE PRECISION NOT NULL DEFAULT 0, -- percent, 0..100
    max_combo       INTEGER          NOT NULL DEFAULT 0,
    mods            INTEGER          NOT NULL DEFAULT 0,
    n300            INTEGER          NOT NULL DEFAULT 0,
    n100            INTEGER          NOT NULL DEFAULT 0,
    n50             INTEGER          NOT NULL DEFAULT 0,
    nmiss           INTEGER          NOT NULL DEFAULT 0,
    nkatu           INTEGER          NOT NULL DEFAULT 0,
    ngeki           INTEGER          NOT NULL DEFAULT 0,
    grade           TEXT             NOT NULL DEFAULT 'D',
    perfect         BOOLEAN          NOT NULL DEFAULT FALSE,
    played_at       TIMESTAMPTZ      NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, mode, bancho_score_id)
);

CREATE INDEX IF NOT EXISTS bancho_best_scores_user_mode_pp_idx
    ON bancho_best_scores (user_id, mode, pp DESC);

CREATE INDEX IF NOT EXISTS bancho_best_scores_user_map_mode_idx
    ON bancho_best_scores (user_id, map_md5, mode)
    WHERE map_md5 <> '';
