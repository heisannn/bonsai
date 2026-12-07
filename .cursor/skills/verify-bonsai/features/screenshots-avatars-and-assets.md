# Screenshots, avatars, and static assets

Screenshots, avatars, and static assets let a logged-in player upload and retrieve in-game screenshots, fetch player avatars with default fallback, and load static medal images while blocking directory listings.

## Sub-features

- `screenshot-upload-and-fetch` validates PNG/JFIF magic bytes on `POST /web/osu-screenshot.php`, stores the file in `/data/screenshots/`, and serves it back on `GET /ss/{id}.{ext}`.
- `screenshot-reject-invalid` rejects non-image uploads with `400 Invalid file type`.
- `avatar-fallback` redirects unknown positive numeric IDs on `a.localhost/{id}` (`302` to `https://a.ppy.sh/{id}` when `OFFICIAL_AVATARS_URL` is set, the default) and serves `default.jpg` (`200 image/jpeg`) for non-numeric IDs (e.g. `/nobody`), `/0`, or local Postgres users without `bancho_user_id` or a custom avatar file.
- `assets-medals-and-dir-guard` serves `assets.localhost/medals/client/osu-skill-pass-1.png` (`200 image/png`), redirects `/medals/client` (`301` to `/medals/client/`), and forbids directory listing on `/medals/client/` (`403`).

## How to get to it (user POV)

- Press `Shift+F12` in osu! to upload a screenshot (`POST /web/osu-screenshot.php` on `osu.localhost`) and open the returned URL (`GET /ss/{name}` on `osu.localhost`).
- Display a user's avatar in chat or leaderboards (`GET /{user_id}` on `a.localhost`).
- Display a medal icon after unlocking an achievement (`GET /medals/client/{file}` on `assets.localhost`).

## Driving it with control-bonsai

Preconditions:

- Isolated bonsai stack is healthy (`control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` passes).
- Static fixtures are seeded (`control-bonsai seed --run-id "$BONSAI_VERIFY_RUN_ID" --static-fixtures`).
- User `Alice` (password `Password123`, MD5 `42f749ade7f9e195bf475f37a44cafcb`) is registered and logged into Bancho.
- `EV="/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/screenshots-avatars-and-assets"`.

- **Upload valid PNG screenshot.** Create a valid 1x1 PNG in `/tmp/bonsai-verify-run/$BONSAI_VERIFY_RUN_ID/sample.png` and run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /web/osu-screenshot.php --form u=Alice --form p=42f749ade7f9e195bf475f37a44cafcb --file "ss=@/tmp/bonsai-verify-run/$BONSAI_VERIFY_RUN_ID/sample.png" --out "$EV/ss-upload.json"`. Status is `200` and body is `<id>.png`.
- **Fetch uploaded screenshot.** Using `SS_NAME` from the upload body, run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/ss/$SS_NAME" --out "$EV/ss-get.json"`. Status is `200`, `content-type` is `image/png`, and `body_bytes` matches the uploaded PNG size.
- **Reject non-image upload.** Upload a plain text file to `/web/osu-screenshot.php` (`--out "$EV/ss-bad.json"`). Status is `400` and body is `Invalid file type`.
- **Fetch avatar fallbacks.** Verify local `default.jpg` fallback: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host a --method GET --path /nobody --out "$EV/avatar-default.json"` (or `/1` for local user `Alice`). Status is `200` and `content-type` is `image/jpeg`. Verify official avatar redirect for an unknown positive numeric ID: `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host a --method GET --path /99999 --out "$EV/avatar-official.json"`. Status is `302` and `location` is `https://a.ppy.sh/99999`.
- **Fetch medal asset and check directory guards.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client/osu-skill-pass-1.png --out "$EV/asset-medal.json"` (`200`, `image/png`), `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client --out "$EV/asset-dir-noslash.json"` (`301`, `location: /medals/client/`), and `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client/ --out "$EV/asset-dir-slash.json"` (`403`).

## Gotchas

- `osu-screenshot.php` checks PNG magic + `IEND` trailer or JFIF JPEG magic (`FF D8 FF E0 ... JFIF\0`); Exif-only JPEGs (`FF D8 FF E1`) are rejected.
- Without `--static-fixtures`, an empty `/data` volume has no `default.jpg` or medal PNGs, so `a.localhost/nobody` (or local user IDs) and `assets.localhost` return `404`, while unknown positive numeric IDs on `a.localhost` still `302`-redirect to `https://a.ppy.sh/{id}`.
- `avatars` and `assets` mount `bonsai_data` read-only (`:ro`); fixtures are written via the `osu` container.
