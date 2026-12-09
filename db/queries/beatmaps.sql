-- name: GetBeatmapset :one
SELECT * FROM beatmapsets WHERE id = $1;

-- name: UpsertBeatmapset :exec
INSERT INTO beatmapsets (id, artist, title, creator, status, has_video, last_update)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO UPDATE SET
    artist = EXCLUDED.artist,
    title = EXCLUDED.title,
    creator = EXCLUDED.creator,
    status = EXCLUDED.status,
    has_video = EXCLUDED.has_video,
    last_update = EXCLUDED.last_update;

-- name: GetBeatmapByID :one
SELECT * FROM beatmaps WHERE id = $1;

-- name: GetBeatmapByMD5 :one
SELECT * FROM beatmaps WHERE md5 = $1;

-- name: GetBeatmapByFilename :one
SELECT * FROM beatmaps WHERE filename = $1 ORDER BY last_update DESC LIMIT 1;

-- name: ListBeatmapsBySetID :many
SELECT * FROM beatmaps WHERE set_id = $1 ORDER BY stars, id;

-- name: ListBeatmapsBySetIDs :many
SELECT * FROM beatmaps WHERE set_id = ANY(@set_ids::int[]) ORDER BY set_id, stars, id;

-- name: ListBeatmapsByIDs :many
SELECT * FROM beatmaps WHERE id = ANY(@ids::int[]);

-- name: ListBeatmapsByMD5s :many
SELECT * FROM beatmaps WHERE md5 = ANY(CAST(@md5s::text[] AS bpchar[]));

-- name: ListBeatmapsetsByIDs :many
SELECT * FROM beatmapsets WHERE id = ANY(@ids::int[]);

-- name: ListBeatmapsByFilenames :many
SELECT * FROM beatmaps WHERE filename = ANY(@filenames::text[]);

-- name: UpsertBeatmap :exec
INSERT INTO beatmaps (id, set_id, md5, filename, version, mode, status, cs, od, ar, hp, stars, bpm, length_sec, last_update)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (id) DO UPDATE SET
    set_id = EXCLUDED.set_id,
    md5 = EXCLUDED.md5,
    filename = EXCLUDED.filename,
    version = EXCLUDED.version,
    mode = EXCLUDED.mode,
    status = EXCLUDED.status,
    cs = EXCLUDED.cs,
    od = EXCLUDED.od,
    ar = EXCLUDED.ar,
    hp = EXCLUDED.hp,
    stars = EXCLUDED.stars,
    bpm = EXCLUDED.bpm,
    length_sec = EXCLUDED.length_sec,
    last_update = EXCLUDED.last_update;

-- name: UpdateBeatmapStatus :exec
UPDATE beatmaps SET status = $2 WHERE md5 = $1;

-- name: IncrementBeatmapPlays :exec
UPDATE beatmaps SET
    plays = plays + 1,
    passes = passes + CASE WHEN @passed::bool THEN 1 ELSE 0 END
WHERE md5 = @md5;

-- name: SearchBeatmapsets :many
SELECT * FROM beatmapsets
WHERE title ILIKE @pattern OR artist ILIKE @pattern OR creator ILIKE @pattern
ORDER BY last_update DESC, id DESC
LIMIT @max_rows;
