# Screenshots, avatars, and static assets

Screenshots, avatars, and static assets let a logged-in player upload and retrieve in-game screenshots, fetch player avatars with default fallback, and load static medal images while blocking directory listings.

## Sub-features

- `screenshot-upload-and-fetch` validates PNG/JFIF magic bytes on `POST /web/osu-screenshot.php`, stores the file in `/data/screenshots/`, and serves it back on `GET /ss/{id}.{ext}`.
- `screenshot-reject-invalid` rejects non-image uploads with `400 Invalid file type`.
- `avatar-fallback` serves `default.jpg` with `200` on `a.localhost/{unknown_user_id}` when no per-user avatar exists.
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
- **Fetch default avatar fallback.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host a --method GET --path /99999 --out "$EV/avatar-default.json"`. Status is `200` and `content-type` is `image/jpeg`.
- **Fetch medal asset and check directory guards.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client/osu-skill-pass-1.png --out "$EV/asset-medal.json"` (`200`, `image/png`), `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client --out "$EV/asset-dir-noslash.json"` (`301`, `location: /medals/client/`), and `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host assets --method GET --path /medals/client/ --out "$EV/asset-dir-slash.json"` (`403`).

## Gotchas

- `osu-screenshot.php` checks PNG magic + `IEND` trailer or JFIF JPEG magic (`FF D8 FF E0 ... JFIF\0`); Exif-only JPEGs (`FF D8 FF E1`) are rejected.
- Without `--static-fixtures`, an empty `/data` volume has no `default.jpg` or medal PNGs, so `a.localhost` and `assets.localhost` return `404` as expected.
- `avatars` and `assets` mount `bonsai_data` read-only (`:ro`); fixtures are written via the `osu` container.
