CREATE TABLE users (
    id          SERIAL PRIMARY KEY,
    name        TEXT        NOT NULL,
    safe_name   TEXT        NOT NULL UNIQUE,
    email       TEXT        NOT NULL UNIQUE,
    pw_bcrypt   TEXT        NOT NULL,
    privileges  INTEGER     NOT NULL DEFAULT 1,
    country     CHAR(2)     NOT NULL DEFAULT 'XX',
    silence_end TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE user_stats (
    user_id      INTEGER          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mode         SMALLINT         NOT NULL,
    total_score  BIGINT           NOT NULL DEFAULT 0,
    ranked_score BIGINT           NOT NULL DEFAULT 0,
    pp           INTEGER          NOT NULL DEFAULT 0,
    plays        INTEGER          NOT NULL DEFAULT 0,
    playtime     INTEGER          NOT NULL DEFAULT 0,
    accuracy     DOUBLE PRECISION NOT NULL DEFAULT 0,
    max_combo    INTEGER          NOT NULL DEFAULT 0,
    total_hits   INTEGER          NOT NULL DEFAULT 0,
    replay_views INTEGER          NOT NULL DEFAULT 0,
    xh_count     INTEGER          NOT NULL DEFAULT 0,
    x_count      INTEGER          NOT NULL DEFAULT 0,
    sh_count     INTEGER          NOT NULL DEFAULT 0,
    s_count      INTEGER          NOT NULL DEFAULT 0,
    a_count      INTEGER          NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, mode)
);

CREATE TABLE bancho_sessions (
    token          UUID        PRIMARY KEY,
    user_id        INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_version TEXT        NOT NULL DEFAULT '',
    client_hash    TEXT        NOT NULL DEFAULT '',
    country        CHAR(2)     NOT NULL DEFAULT 'XX',
    latitude       REAL        NOT NULL DEFAULT 0,
    longitude      REAL        NOT NULL DEFAULT 0,
    last_seen_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX bancho_sessions_user_id_idx ON bancho_sessions (user_id);

CREATE TABLE friendships (
    user_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    friend_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, friend_id)
);

CREATE TABLE beatmapsets (
    id          INTEGER     PRIMARY KEY,
    artist      TEXT        NOT NULL,
    title       TEXT        NOT NULL,
    creator     TEXT        NOT NULL,
    status      SMALLINT    NOT NULL DEFAULT 0,
    has_video   BOOLEAN     NOT NULL DEFAULT FALSE,
    last_update TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE beatmaps (
    id          INTEGER     PRIMARY KEY,
    set_id      INTEGER     NOT NULL REFERENCES beatmapsets (id) ON DELETE CASCADE,
    md5         CHAR(32)    NOT NULL UNIQUE,
    filename    TEXT        NOT NULL,
    version     TEXT        NOT NULL,
    mode        SMALLINT    NOT NULL DEFAULT 0,
    status      SMALLINT    NOT NULL DEFAULT 0,
    cs          REAL        NOT NULL DEFAULT 0,
    od          REAL        NOT NULL DEFAULT 0,
    ar          REAL        NOT NULL DEFAULT 0,
    hp          REAL        NOT NULL DEFAULT 0,
    stars       REAL        NOT NULL DEFAULT 0,
    bpm         REAL        NOT NULL DEFAULT 0,
    length_sec  INTEGER     NOT NULL DEFAULT 0,
    plays       INTEGER     NOT NULL DEFAULT 0,
    passes      INTEGER     NOT NULL DEFAULT 0,
    last_update TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX beatmaps_filename_idx ON beatmaps (filename);
CREATE INDEX beatmaps_set_id_idx ON beatmaps (set_id);

CREATE TABLE scores (
    id           BIGSERIAL        PRIMARY KEY,
    map_md5      CHAR(32)         NOT NULL,
    user_id      INTEGER          NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    mode         SMALLINT         NOT NULL,
    score        BIGINT           NOT NULL,
    pp           DOUBLE PRECISION NOT NULL DEFAULT 0,
    accuracy     DOUBLE PRECISION NOT NULL DEFAULT 0,
    max_combo    INTEGER          NOT NULL DEFAULT 0,
    mods         INTEGER          NOT NULL DEFAULT 0,
    n300         INTEGER          NOT NULL DEFAULT 0,
    n100         INTEGER          NOT NULL DEFAULT 0,
    n50          INTEGER          NOT NULL DEFAULT 0,
    nmiss        INTEGER          NOT NULL DEFAULT 0,
    nkatu        INTEGER          NOT NULL DEFAULT 0,
    ngeki        INTEGER          NOT NULL DEFAULT 0,
    grade        TEXT             NOT NULL DEFAULT 'F',
    perfect      BOOLEAN          NOT NULL DEFAULT FALSE,
    passed       BOOLEAN          NOT NULL DEFAULT FALSE,
    status       SMALLINT         NOT NULL DEFAULT 0,
    client_flags INTEGER          NOT NULL DEFAULT 0,
    played_at    TIMESTAMPTZ      NOT NULL DEFAULT now()
);
CREATE INDEX scores_map_mode_status_idx ON scores (map_md5, mode, status);
CREATE INDEX scores_user_map_mode_idx ON scores (user_id, map_md5, mode);

CREATE TABLE favourites (
    user_id    INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    set_id     INTEGER     NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, set_id)
);

CREATE TABLE ratings (
    user_id INTEGER  NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    map_md5 CHAR(32) NOT NULL,
    rating  SMALLINT NOT NULL CHECK (rating BETWEEN 1 AND 10),
    PRIMARY KEY (user_id, map_md5)
);

CREATE TABLE comments (
    id          BIGSERIAL   PRIMARY KEY,
    target_id   BIGINT      NOT NULL,
    target_type TEXT        NOT NULL CHECK (target_type IN ('song', 'map', 'replay')),
    user_id     INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    time_ms     INTEGER     NOT NULL DEFAULT 0,
    comment     TEXT        NOT NULL,
    colour      TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX comments_target_idx ON comments (target_type, target_id);

CREATE TABLE direct_messages (
    id         BIGSERIAL   PRIMARY KEY,
    from_id    INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    to_id      INTEGER     NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    msg        TEXT        NOT NULL,
    read       BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX direct_messages_to_id_read_idx ON direct_messages (to_id, read);

CREATE TABLE channels (
    name       TEXT    PRIMARY KEY,
    topic      TEXT    NOT NULL DEFAULT '',
    auto_join  BOOLEAN NOT NULL DEFAULT FALSE,
    read_priv  INTEGER NOT NULL DEFAULT 1,
    write_priv INTEGER NOT NULL DEFAULT 1
);

INSERT INTO channels (name, topic, auto_join, read_priv, write_priv) VALUES
    ('#osu', 'General discussion.', TRUE, 1, 1),
    ('#announce', 'Exemplary performance and public announcements.', TRUE, 1, 16),
    ('#lobby', 'Multiplayer lobby discussion room.', FALSE, 1, 1)
ON CONFLICT DO NOTHING;
