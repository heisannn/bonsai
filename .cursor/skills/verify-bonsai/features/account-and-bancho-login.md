# Account registration and Bancho login

Account registration and Bancho login let a new osu! stable player validate and create an account in-game, authenticate into Bancho to receive protocol/presence/channel packets, appear on the server status pages, and cleanly log out.

## Sub-features

- `account-check` validates registration inputs (`check=1`) without creating a user row.
- `account-register` creates a user account and 12 mode stats rows (`check=0`) and rejects duplicate usernames.
- `bancho-login` authenticates with username + password MD5, returns a UUID `cho-token`, and emits `PROTOCOL_VERSION` (19), `USER_ID`, `PRIVILEGES`, `NOTIFICATION`, auto-joined channels (`#announce`, `#osu`), `USER_PRESENCE`, and `USER_STATS`.
- `bancho-login-reject` returns `cho-token: incorrect-credentials` and `USER_ID: -1` for wrong credentials while keeping HTTP 200.
- `bancho-status-pages` shows the online player count on `GET /` and lists logged-in players as `(id): <safe_name>` on `GET /online`.
- `bancho-logout` removes the session after the 1-second logout grace window so subsequent polls receive `NOTIFICATION` + `RESTART`.

## How to get to it (user POV)

- Submit the in-game registration form (`POST /users` on `osu.localhost`) with `check=1` (live validation) and `check=0` (create account).
- Connect from the osu! client login screen (`POST /` on `c.localhost` with `User-Agent: osu!` and no `osu-token`).
- Open the Bancho diagnostic status pages in a browser (`GET /` and `GET /online` on `c.localhost`).
- Close or log out of the osu! client (`LOGOUT` packet ID 2 on `POST /` with `osu-token`).

## Driving it with control-bonsai

Preconditions:

- Isolated bonsai stack is healthy (`control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` passes).
- No user named `Alice` exists in `users`.
- `EV="/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/account-and-bancho-login"`.

- **Pre-check registration.** Validate `Alice` without saving. Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /users --form 'user[username]=Alice' --form 'user[user_email]=alice@example.com' --form 'user[password]=Password123' --form check=1 --out "$EV/register-check.json"`. Status is `200`, body is `ok`, and `control-bonsai sql --run-id "$BONSAI_VERIFY_RUN_ID" "SELECT count(*) FROM users WHERE safe_name='alice';"` returns `0`.
- **Create account.** Submit with `check=0`. Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /users --form 'user[username]=Alice' --form 'user[user_email]=alice@example.com' --form 'user[password]=Password123' --form check=0 --out "$EV/register-create.json"`. Status is `200` and body is `ok`.
- **Verify DB creation.** Run `control-bonsai sql --run-id "$BONSAI_VERIFY_RUN_ID" --out "$EV/db-user.json" "SELECT u.id, u.name, u.safe_name, count(s.mode) FROM users u JOIN user_stats s ON s.user_id=u.id WHERE u.safe_name='alice' GROUP BY u.id;"`. One row is returned with `12` stats modes.
- **Reject duplicate registration.** Re-submit `Alice` with `check=0`. Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method POST --path /users --form 'user[username]=Alice' --form 'user[user_email]=alice2@example.com' --form 'user[password]=Password123' --form check=0 --out "$EV/register-dup.json"`. Status is `400` and JSON body contains `form_error.user.username`.
- **Reject wrong Bancho password.** Attempt login with a bad password. Run `control-bonsai bancho-login --run-id "$BONSAI_VERIFY_RUN_ID" --user Alice --password WrongPassword1 --out "$EV/login-bad.json"`. Status is `200`, `cho_token` is `incorrect-credentials`, and packets include `USER_ID` with `user_id: -1`.
- **Log in to Bancho.** Authenticate `Alice`. Run `control-bonsai bancho-login --run-id "$BONSAI_VERIFY_RUN_ID" --user Alice --password Password123 --out "$EV/login-ok.json"`. Status is `200`, `cho_token` is a UUID, and packets include `PROTOCOL_VERSION` (`19`), `USER_ID` (`> 0`), `PRIVILEGES`, `CHANNEL_INFO` for `#announce` and `#osu`, `CHANNEL_INFO_END`, `USER_PRESENCE`, and `USER_STATS`.
- **Confirm online presence on status pages.** Run `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host c --method GET --path / --out "$EV/status.json"` (`200`, shows `1 online players` without individual names) and `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host c --method GET --path /online --out "$EV/online.json"` (`200`, HTML body contains `(1): alice`). Also run `control-bonsai sql --run-id "$BONSAI_VERIFY_RUN_ID" --out "$EV/db-session.json" "SELECT token, user_id, country FROM bancho_sessions;"` to confirm the session row matches `cho_token`.
- **Log out cleanly.** Wait 2 seconds (past the 1-second logout grace window), then send `LOGOUT` with `TOKEN=<cho_token>`: run `sleep 2 && control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN" --send logout --out "$EV/logout.json"`, followed by `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN" --send ping --out "$EV/poll-after-logout.json"`. The second poll returns `NOTIFICATION` and `RESTART`, and `GET /online` no longer lists `alice`.

## Gotchas

- `POST /` on `c.localhost` requires `User-Agent: osu!`; any other User-Agent returns `422`.
- Passwords must be 8–32 characters, have at least 4 unique characters, and not be on the forbidden list (`password`, `12345678`, etc.), or `/users` returns `400`.
- Usernames starting with `bancho_` are reserved for Bancho impersonation mode (`400 Disallowed username` on `/users`). Live Bancho impersonation sync requires `OSU_API_CLIENT_ID`/`OSU_API_CLIENT_SECRET` (disabled by `control-bonsai` for offline runs).
- Bancho ignores `LOGOUT` packets received within 1 second of login (`logoutGrace`). Wait at least 2 seconds before sending `logout`.
- Logging in a second time with the same account within 10 seconds of the last poll returns `cho-token: user-already-logged-in` instead of replacing the session.
