# Score submission and leaderboards

Score submission and leaderboards let a logged-in player submit an encrypted play with a replay file, view their ranked placement on the beatmap leaderboard, download the stored replay, and refresh their Bancho stats.

## Sub-features

- `score-submit-pass` decrypts a Rijndael-256-CBC score payload, stores the score row and `.osr` replay, updates `user_stats`, and returns the `chartId:beatmap` / `chartId:overall` ranking chart.
- `score-submit-dedup` rejects a duplicate `online_checksum` with `error: no` without inserting a second score.
- `leaderboard-fetch` returns the beatmap header, personal best line, and ranked leaderboard rows from `/web/osu-osz2-getscores.php`.
- `replay-download` serves the exact `.osr` bytes from `/web/osu-getreplay.php?c=<score_id>`.
- `bancho-stats-refresh` returns updated `total_score`, `ranked_score`, and `play_count` on `REQUEST_STATUS_UPDATE`.

## How to get to it (user POV)

- Finish a beatmap in the osu! client (`POST /web/osu-submit-modular-selector.php` on `osu.localhost`).
- Select the beatmap in song select to load the leaderboard (`GET /web/osu-osz2-getscores.php` on `osu.localhost`).
- Click a score on the leaderboard to watch its replay (`GET /web/osu-getreplay.php` on `osu.localhost`).
- Return to the main menu or song select (`REQUEST_STATUS_UPDATE` packet ID 3 on `c.localhost`).

## Driving it with control-bonsai

Preconditions:

- Isolated bonsai stack is healthy (`control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` passes).
- Seeded beatmap exists (`control-bonsai seed --run-id "$BONSAI_VERIFY_RUN_ID"` -> `md5=0123456789abcdef0123456789abcdef`, `id=2001`, `set_id=1001`, `status=2`).
- User `Alice` (password `Password123`, MD5 `42f749ade7f9e195bf475f37a44cafcb`) is registered and logged into Bancho (`TOKEN_A`).
- `EV="/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/score-submission-and-leaderboards"`.

- **Submit passing score.** Run `control-bonsai submit-score --run-id "$BONSAI_VERIFY_RUN_ID" --user Alice --password Password123 --map-md5 0123456789abcdef0123456789abcdef --score 250000 --n300 100 --n100 5 --max-combo 105 --perfect --grade S --checksum verifyscore001 --out "$EV/submit-pass.json"`. Status is `200`, body contains `beatmapId:2001`, `chartId:beatmap`, `onlineScoreId:<id>`, and `chartId:overall`.
- **Confirm duplicate checksum rejection.** Re-submit with the same `--checksum verifyscore001` (`--out "$EV/submit-dup.json"`). Status is `200` and body is `error: no` (confirm in DB below that only 1 row exists, since failed plays also return `error: no`).
- **Verify DB score and stats.** Run `control-bonsai sql --run-id "$BONSAI_VERIFY_RUN_ID" --out "$EV/db-score.json" "SELECT id, score, grade, status, passed FROM scores WHERE online_checksum='verifyscore001';"` (returns 1 row with `score=250000`, `status=2`, `passed=t`). Also query `user_stats` for `mode=0` (`ranked_score=250000`, `plays=1`).
- **Fetch leaderboard.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-osz2-getscores.php?s=0&vv=4&v=1&c=0123456789abcdef0123456789abcdef&f=Test&m=0&i=1001&mods=0&h=&a=0&us=Alice&ha=42f749ade7f9e195bf475f37a44cafcb" --out "$EV/leaderboard.json"`. Status is `200`; first line starts with `2|false|2001|1001|1|0|` and score lines contain `|Alice|250000|105|`.
- **Download replay.** Using `SCORE_ID` from `onlineScoreId`, run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-getreplay.php?c=$SCORE_ID&m=0&u=Alice&h=42f749ade7f9e195bf475f37a44cafcb" --out "$EV/replay.json"`. Status is `200`, `content-type` is `application/octet-stream`, and `body_bytes` is `64`.
- **Refresh Bancho stats.** Run `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send request_status_update --out "$EV/bancho-stats.json"`. Returned `USER_STATS` packet shows `ranked_score: 250000`, `total_score: 250000`, and `play_count: 1`.

## Gotchas

- Replays shorter than 24 bytes (`minReplaySize`) automatically restrict the player account! Always send `--replay-bytes >= 24` unless specifically testing anti-cheat restriction.
- Score submission uses Rijndael-256-CBC (32-byte block size), not AES-128. Always use `control-bonsai submit-score`.
- If the player is not logged into Bancho, `/web/osu-submit-modular-selector.php` returns `200` with an empty body instead of `401`.
- If the beatmap MD5 is not seeded in Postgres and `OSU_API_CLIENT_ID`/`OSU_API_CLIENT_SECRET` are unset, `osu` queries the configured mirror (`/md5/<md5>`) before returning `error: beatmap`.
- Ranked score submission computes pp from `/data/osu/<beatmap_id>.osu`, falling back to `osu.ppy.sh/osu/<beatmap_id>` when missing. With the seeded dummy MD5, pp calculation logs a WARN (`pp: score not calculated`) and stores `pp=0` while the submission still succeeds (and overall `user_stats.pp` receives bonus pp).
- When `OSU_API_CLIENT_ID`/`OSU_API_CLIENT_SECRET` are set, `GET /web/osu-osz2-getscores.php` fetches official Bancho leaderboards instead of local rows for `v=1` (`control-bonsai` blanks these env vars so local leaderboards are tested deterministically).
