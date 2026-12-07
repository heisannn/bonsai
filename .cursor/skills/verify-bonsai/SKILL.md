---
name: verify-bonsai
description: "Drive and prove bonsai (Go osu! stable private server across c.*/osu.*/b.*/a.*/assets.* HTTP & binary Bancho protocol surfaces) in an isolated Docker Compose stack. Use whenever you need to verify registration, Bancho login/chat/friends, Rijndael-256 score submission, leaderboards, replays, screenshots, avatars, or static assets end to end."
---

# Verify bonsai

`bonsai` is a Go osu! stable private server composed of 5 HTTP services (`bancho`, `osu`, `beatmaps`, `avatars`, `assets`) fronted by Caddy (`deploy/Caddyfile`) and backed by PostgreSQL 19 and Redis 7. Real osu! stable clients route to services by `Host` header (`c.<domain>`, `osu.<domain>`, `b.<domain>`, `a.<domain>`, `assets.<domain>`).

Read [`features/README.md`](./features/README.md) before driving the app, then follow the matching feature file as your recipe.

## Isolation rules

Two instances CAN run side by side using distinct Docker Compose project names and ephemeral host ports.

- **Always** use `control-bonsai launch` (which creates project `bonsai-verify-<run_id>`, isolated Postgres & `/data` volumes, an ephemeral `127.0.0.1:<port>`, and `--env-file /dev/null` with blank `OSU_API_CLIENT_ID`/`OSU_API_CLIENT_SECRET`/`OSU_SESSION_COOKIE` so host `.env` credentials never leak into the verification stack).
- **Never** use the default compose project `bonsai`, port `8080`, or `compose.local.yaml` — the user may have a live local dev stack running there.
- **Never** run `make dev` or `make client-local` during automated verification; those modify `~/Applications/Sikarugir/osu-stable.app/Contents/Info.plist`.

## Launch

Start a fresh isolated instance built from the current checkout (empty Postgres DB + empty `/data` volume; `bancho` and `osu` run embedded SQL migrations automatically under `pg_advisory_xact_lock`, seeding `#osu`, `#announce`, and `#lobby`):

```bash
export BONSAI_VERIFY_RUN_ID="run-$(date +%Y%m%d-%H%M%S)"
.cursor/skills/verify-bonsai/bin/control-bonsai launch --run-id "$BONSAI_VERIFY_RUN_ID"
```

Launch waits until:
1. All 8 containers (`postgres`, `redis`, `bancho`, `osu`, `beatmaps`, `avatars`, `assets`, `proxy`) are up and healthy (`docker compose ... up -d --build --wait`).
2. Every virtual host (`c.localhost`, `osu.localhost`, `b.localhost`, `a.localhost`, `assets.localhost`) returns `200 ok` on `GET /healthz` through Caddy on the ephemeral port.
3. PostgreSQL `schema_migrations` records `000001_init`, `000002_fixes`, and `000003_impersonation`.

Seed deterministic offline fixtures (ranked beatmapset `1001` / beatmap `2001` / md5 `0123456789abcdef0123456789abcdef`, plus optional static avatar/medal files for `a.*` and `assets.*` — clearly marked as verification scaffolding inside the disposable volume):

```bash
.cursor/skills/verify-bonsai/bin/control-bonsai seed --run-id "$BONSAI_VERIFY_RUN_ID" --static-fixtures
```

Teardown (always run, even after a failed run):

```bash
.cursor/skills/verify-bonsai/bin/control-bonsai cleanup --run-id "$BONSAI_VERIFY_RUN_ID"
```

## Doctor

Run this read-only check first and whenever anything looks off:

```bash
.cursor/skills/verify-bonsai/bin/control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID" \
  --out "/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/doctor.json"
```

`doctor` verifies without mutating state:
- All 8 containers in `bonsai-verify-<run_id>` are `running` (and all 7 backend containers report `healthy`).
- All 5 virtual hosts answer `200 ok` on `/healthz` at the recorded ephemeral port (proving the port is owned by our proxy).
- `schema_migrations` contains `000001_init`, `000002_fixes`, and `000003_impersonation`.
- Current `git rev-parse --short HEAD` matches the revision launched.

If `doctor` exits non-zero, do not drive the instance; inspect `docker compose -p "bonsai-verify-$BONSAI_VERIFY_RUN_ID" logs` or relaunch.

## Drive

All user-facing traffic goes through Caddy on `http://127.0.0.1:<port>` with the appropriate `Host: <subdomain>.localhost` header. Use `.cursor/skills/verify-bonsai/bin/control-bonsai` to drive real client flows:

- **Account registration (`osu.localhost`)**: `control-bonsai http --host osu --method POST --path /users --form 'user[username]=Alice' --form 'user[user_email]=alice@example.com' --form 'user[password]=Password123' --form check=0`
- **Bancho login (`c.localhost`)**: `control-bonsai bancho-login --user Alice --password Password123` (computes password MD5, sends 3-line osu! login body with `User-Agent: osu!`, decodes S→C binary packets).
- **Bancho packet exchange (`c.localhost`)**: `control-bonsai bancho-poll --token <cho-token> --send 'channel_join:#osu' --send 'public_msg:#osu:hello'`
- **Encrypted score submission (`osu.localhost`)**: `control-bonsai submit-score --user Alice --password Password123 --map-md5 0123456789abcdef0123456789abcdef --score 123456 --grade S` (encrypts with real Rijndael-256-CBC + attaches >=24-byte replay).
- **HTTP `/web/*`, `b.*`, `a.*`, `assets.*`**: `control-bonsai http --host <c|osu|b|a|assets> --method <GET|POST> --path <path>`
- **DB side-effect inspection**: `control-bonsai sql "SELECT id, name, safe_name FROM users;"`

## Evidence

Save all proof artifacts under `/tmp/bonsai-verify-evidence/<run_id>/<feature-id>/` using `--out` on `control-bonsai` commands.

Proof standards:
- **Real user path only**: exercise HTTP endpoints through Caddy with real Bancho binary frames and real Rijndael-256-CBC encrypted score submissions, not internal Go helpers or direct container ports.
- **Action and resulting state**: capture both the mutating request/response (e.g., registration, login, score submission, DM) AND a second user-facing read (e.g., `GET /online`, `GET /web/osu-osz2-getscores.php`, `GET /web/osu-getreplay.php`, recipient `bancho-poll`).
- **Verify side effects**: confirm PostgreSQL rows (`users`, `bancho_sessions`, `scores`, `user_stats`, `friendships`, `favourites`, `ratings`, `comments`, `direct_messages`) via `control-bonsai sql` and `/data` files (`/data/replays/<score_id>.osr`, `/data/screenshots/<name>`) alongside HTTP responses.
- **Offline boundary**: `control-bonsai` disables external osu! API/session credentials (`OSU_API_CLIENT_ID`, `OSU_API_CLIENT_SECRET`, `OSU_SESSION_COOKIE`) so local leaderboards and `/d/{id}` mirror redirects are deterministic. For redirect endpoints (`b.*`, `a.*` numeric fallback, `/d/{id}`, `/web/maps/*`, `/difficulty-rating`), assert the `301`/`302`/`307` status and `Location` header without following external redirects. Note that ranked score submission still attempts to fetch `/data/osu/<beatmap_id>.osu` from `osu.ppy.sh` when absent (logging a WARN on dummy-MD5 mismatch and storing `pp=0` while succeeding).

## Cleanup

Tear down only the verification stack you launched:

```bash
.cursor/skills/verify-bonsai/bin/control-bonsai cleanup --run-id "$BONSAI_VERIFY_RUN_ID"
```

- Uses `docker compose -p bonsai-verify-<run_id> -f compose.yaml down -v --remove-orphans` (never kills by process name).
- Removes scratch state at `/tmp/bonsai-verify-run/<run_id>`.
- **Preserves** all proof artifacts in `/tmp/bonsai-verify-evidence/<run_id>/`. Verify the evidence directory still exists after cleanup.

## Helpers

Executable script: [`.cursor/skills/verify-bonsai/bin/control-bonsai`](./bin/control-bonsai) (Python 3 stdlib only, zero external packages).

| Command | Purpose |
| --- | --- |
| `control-bonsai launch [--run-id ID] [--port PORT] [--no-build]` | Build and start isolated compose stack, wait for `/healthz` on all 5 hosts and DB migrations |
| `control-bonsai doctor --run-id ID [--out FILE]` | Read-only check of containers, proxy `/healthz`, DB migrations, and git revision |
| `control-bonsai seed --run-id ID [--static-fixtures]` | Insert seeded ranked beatmapset `1001` / beatmap `2001` and optional avatar/medal fixtures |
| `control-bonsai http --run-id ID --host SUB --method M --path P [--header K:V] [--form K=V] [--file K=@PATH] [--data RAW] [--out FILE]` | Send HTTP request via Caddy with `Host: <SUB>.localhost` |
| `control-bonsai bancho-login --run-id ID --user U --password P [--raw-md5] [--version b20250101] [--country JP] [--out FILE]` | Authenticate on `c.localhost`, print `cho-token` and decoded S→C packets |
| `control-bonsai bancho-poll --run-id ID --token UUID [--send SPEC ...] [--out FILE]` | Send C→S packets (`ping`, `request_status_update`, `channel_join:#ch`, `channel_part:#ch`, `public_msg:#ch:text`, `private_msg:user:text`, `friend_add:uid`, `friend_remove:uid`, `change_action:a:m:mods:md5:id:info`, `logout`) and decode S→C packets |
| `control-bonsai submit-score --run-id ID --user U --password P --map-md5 MD5 [--score N] [--grade G] [--failed] [--replay-bytes N] [--out FILE]` | Encrypt score with Rijndael-256-CBC and submit multipart form + replay to `/web/osu-submit-modular-selector.php` |
| `control-bonsai sql --run-id ID [--out FILE] "SQL"` | Query the isolated Postgres container via `psql` |
| `control-bonsai cleanup --run-id ID` | Tear down isolated containers/volumes and scratch dir while preserving evidence |
