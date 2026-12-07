# Beatmaps, favourites, and ratings

Beatmaps, favourites, and ratings let a logged-in player look up local beatmap statuses and personal grades, rate a ranked beatmap, manage favourite beatmapsets, post and read timeline comments, and follow download/thumbnail redirects.

## Sub-features

- `beatmap-info` maps local `.osu` filenames to beatmap IDs, statuses, and personal grades via `POST /web/osu-getbeatmapinfo.php`.
- `beatmap-rate` checks rating eligibility (`ok` for status ≥ 2: ranked, approved, qualified, or loved), submits a 1-10 rating, and returns `alreadyvoted\n<avg>` on submit and subsequent checks.
- `beatmap-favourites` adds a beatmapset to favourites (`Added favourite!`), handles duplicates (`You've already favourited this beatmap!`), and lists saved set IDs.
- `beatmap-comments` posts and reads timeline comments for `song`, `map`, and `replay` targets.
- `beatmap-redirects` returns `301` on `b.localhost` to `https://b.ppy.sh/...` and `301` on `osu.localhost/d/{set_id}` to the configured mirror.

## How to get to it (user POV)

- Refresh beatmap metadata in song select (`POST /web/osu-getbeatmapinfo.php` on `osu.localhost`).
- Rate a map on the results screen (`GET /web/osu-rate.php` on `osu.localhost`).
- Click the heart icon on a beatmapset (`GET /web/osu-addfavourite.php` and `GET /web/osu-getfavourites.php` on `osu.localhost`).
- Post or view timeline comments (`POST /web/osu-comment.php` on `osu.localhost`).
- Load beatmap thumbnails/previews (`GET /thumb/{id}.jpg` on `b.localhost`) or download a beatmapset (`GET /d/{id}` on `osu.localhost`).

## Driving it with control-bonsai

Preconditions:

- Isolated bonsai stack is healthy (`control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` passes).
- Seeded beatmap exists (`control-bonsai seed --run-id "$BONSAI_VERIFY_RUN_ID"` -> `set_id=1001`, `id=2001`, `md5=0123456789abcdef0123456789abcdef`, filename `Test Artist - Test Song (Test Mapper) [Normal].osu`).
- User `Alice` (password `Password123`, MD5 `42f749ade7f9e195bf475f37a44cafcb`) is registered and logged into Bancho.
- `EV="/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/beatmaps-favourites-and-ratings"`.

- **Query beatmap info.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path "/web/osu-getbeatmapinfo.php?u=Alice&h=42f749ade7f9e195bf475f37a44cafcb" --data '{"Filenames":["Test Artist - Test Song (Test Mapper) [Normal].osu"],"Ids":[]}' --out "$EV/beatmap-info.json"`. Status is `200` and body starts with `0|2001|1001|0123456789abcdef0123456789abcdef|1|`.
- **Check and submit rating.** Check eligibility: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-rate.php?u=Alice&p=42f749ade7f9e195bf475f37a44cafcb&c=0123456789abcdef0123456789abcdef" --out "$EV/rate-check.json"` (body is `ok`). Submit rating 9: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-rate.php?u=Alice&p=42f749ade7f9e195bf475f37a44cafcb&c=0123456789abcdef0123456789abcdef&v=9" --out "$EV/rate-submit.json"` (body is `alreadyvoted\n9.0`).
- **Add and list favourites.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-addfavourite.php?u=Alice&h=42f749ade7f9e195bf475f37a44cafcb&a=1001" --out "$EV/fav-add.json"` (`Added favourite!`), then `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-getfavourites.php?u=Alice&h=42f749ade7f9e195bf475f37a44cafcb" --out "$EV/fav-list.json"` (body is `1001`).
- **Post and read comment.** Post: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /web/osu-comment.php --form u=Alice --form p=42f749ade7f9e195bf475f37a44cafcb --form b=2001 --form s=1001 --form r=0 --form a=post --form target=map --form starttime=1500 --form 'comment=Nice map!' --out "$EV/comment-post.json"` (status `200`). Read back: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /web/osu-comment.php --form u=Alice --form p=42f749ade7f9e195bf475f37a44cafcb --form b=2001 --form s=1001 --form r=0 --form a=get --out "$EV/comment-get.json"` (body contains `1500.0\tmap\t\tNice map!`).
- **Verify redirects.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host b --method GET --path "/thumb/1001l.jpg?ignored=1" --out "$EV/b-redirect.json"` (`301`, `location: https://b.ppy.sh/thumb/1001l.jpg`) and `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/d/1001n" --out "$EV/d-redirect.json"` (`301`, `location: https://catboy.best/d/1001?n=0`).

## Gotchas

- `osu-rate.php` uses query param `p` (not `h`) for the password MD5, and returns `401` with body `auth fail` on bad auth.
- `b.localhost` strips query strings on redirect (`Location` has no `?ignored=1`).
- `control-bonsai http` does not follow redirects, so external hosts (`b.ppy.sh`, `catboy.best`) are never contacted by the client. For `/d/{id}`, `301` to `catboy.best` requires `OSU_SESSION_COOKIE` to be unset (`control-bonsai` enforces this); if set, `osu` contacts `osu.ppy.sh` server-side and returns `302`.
- All `/web/*` endpoints require a Bancho session whose `last_seen_at` is within 5 minutes (`SessionTTL`); send `bancho-poll --send ping` if a run stays idle longer.
