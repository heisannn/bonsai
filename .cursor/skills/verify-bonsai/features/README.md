# bonsai verification map

This directory is the maintained source for verifying the user-facing behavior of bonsai. Read the index before driving the app, then use the matching feature file as the recipe.

## Baseline preconditions

- Launch an isolated bonsai stack with `control-bonsai launch --run-id "$BONSAI_VERIFY_RUN_ID"`.
- Run `control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` and require `ok: true`, all 8 containers running, all 5 virtual hosts answering `200 ok` on `/healthz`, all 3 migrations (`000001_init`, `000002_fixes`, `000003_impersonation`) applied, and matching git revision.
- Run `control-bonsai seed --run-id "$BONSAI_VERIFY_RUN_ID" --static-fixtures` when a feature needs the seeded ranked beatmap (`set_id=1001`, `id=2001`, `md5=0123456789abcdef0123456789abcdef`) or static avatar/medal fixtures.
- Never drive the user's default `bonsai` stack on port `8080` or touch `osu-stable.app`.

## Driving conventions

- Start every recipe from a healthy isolated run (`BONSAI_VERIFY_RUN_ID` exported, `.cursor/skills/verify-bonsai/bin` on `PATH` or invoked by relative path).
- Route all traffic through Caddy on `http://127.0.0.1:<port>` with the matching `Host: <subdomain>.localhost` header via `control-bonsai`.
- Keep quoted arguments, usernames, MD5 hashes, and flags unchanged.
- Remember that `/web/*` authenticated endpoints require an active Bancho session (`bancho-login` first); offline users receive `401` (or empty `200` on score submission).
- Always run `control-bonsai cleanup --run-id "$BONSAI_VERIFY_RUN_ID"` after verification; cleanup tears down containers and volumes but preserves `/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/`.

## Proof and skip reporting

- Capture both the mutating action and a second user-facing read showing the resulting state.
- Save request/response JSON and DB query outputs under `/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/<feature>/`.
- Verify PostgreSQL rows (`control-bonsai sql`) and `/data` side effects alongside HTTP/Bancho responses.
- Record the feature ID and entry point used with every artifact.
- Report an unreachable path with the attempted command and unmet precondition; never report a skipped entry point as verified through another path.

## Feature entry contract

Each feature file starts with an H1 title and one paragraph describing the user-visible behavior. It then uses exactly four H2 sections in this order.

1. `Sub-features` lists short IDs with one line for each behavior.
2. `How to get to it (user POV)` lists every user entry point.
3. `Driving it with control-bonsai` starts with `Preconditions:` and uses labeled bullets that pair each user action with an exact command and observable result.
4. `Gotchas` lists traps that can waste or invalidate a verification run.

Keep implementation details out of the map. Name only user paths, stable handles, required state, commands, and observable proof.

## Features

- [Account registration and Bancho login](./account-and-bancho-login.md) covers in-game registration, validation, Bancho login/logout, diagnostic status pages, and session persistence.
- [Bancho chat and social](./bancho-chat-and-social.md) covers public channel messages, online and offline direct messages, mark-as-read, and friend management.
- [Score submission and leaderboards](./score-submission-and-leaderboards.md) covers Rijndael-256-CBC score submission, replay persistence/retrieval, leaderboard ranking, and Bancho stats refresh.
- [Beatmaps, favourites, and ratings](./beatmaps-favourites-and-ratings.md) covers beatmap info lookup, ratings, favourites, timeline comments, and official/mirror redirects.
- [Screenshots, avatars, and static assets](./screenshots-avatars-and-assets.md) covers screenshot upload/fetch, avatar fallback lookup, and static medal/asset serving.
