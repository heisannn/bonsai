ALTER TABLE scores
    ADD COLUMN IF NOT EXISTS online_checksum TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS scores_online_checksum_idx
    ON scores (online_checksum)
    WHERE online_checksum <> '';

ALTER TABLE bancho_sessions
    ADD COLUMN IF NOT EXISTS mode SMALLINT NOT NULL DEFAULT 0;
