CREATE TABLE IF NOT EXISTS web_sessions (
    token_hash   BYTEA       PRIMARY KEY, -- SHA-256 of the opaque session token
    user_id      INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at   TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS web_sessions_user_id_idx ON web_sessions (user_id);
CREATE INDEX IF NOT EXISTS web_sessions_expires_at_idx ON web_sessions (expires_at);

CREATE INDEX IF NOT EXISTS scores_user_mode_played_at_idx
    ON scores (user_id, mode, played_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS user_stats_mode_pp_idx ON user_stats (mode, pp DESC);
CREATE INDEX IF NOT EXISTS user_stats_mode_ranked_score_idx ON user_stats (mode, ranked_score DESC);
