# Bancho chat and social

Bancho chat and social let logged-in players join channels, broadcast public messages, send online and offline direct messages, mark messages read, and add or remove friends.

## Sub-features

- `chat-public` joins `#osu` and delivers a public message from one online player to another online member.
- `chat-dm-online` delivers a direct message immediately to an online recipient's Bancho poll queue.
- `chat-dm-offline` persists a direct message sent to an offline user and delivers it on their next login (automatically marking unread rows read; `/web/osu-markasread.php?u=...&h=...&channel=<sender>` also marks a specific sender's unread DMs read).
- `social-friends` persists `FRIEND_ADD` and `FRIEND_REMOVE` packets and reflects the friend list in `/web/osu-getfriends.php`.

## How to get to it (user POV)

- Join a channel and send chat in the osu! chat overlay (`CHANNEL_JOIN` 63, `SEND_PUBLIC_MESSAGE` 1, `CHANNEL_PART` 78 on `c.localhost`).
- Send a PM to another player (`SEND_PRIVATE_MESSAGE` 25 on `c.localhost`) and open the PM tab (`GET /web/osu-markasread.php` on `osu.localhost`).
- Add/remove a friend in the osu! user panel (`FRIEND_ADD` 73, `FRIEND_REMOVE` 74 on `c.localhost`) and fetch friends (`GET /web/osu-getfriends.php` on `osu.localhost`).

## Driving it with control-bonsai

Preconditions:

- Isolated bonsai stack is healthy (`control-bonsai doctor --run-id "$BONSAI_VERIFY_RUN_ID"` passes).
- Two users `Alice` and `Bob` are registered (password `Password123`, MD5 `42f749ade7f9e195bf475f37a44cafcb`) and logged in with tokens `TOKEN_A` and `TOKEN_B`.
- `EV="/tmp/bonsai-verify-evidence/$BONSAI_VERIFY_RUN_ID/bancho-chat-and-social"`.

- **Public channel message.** Send a message from `Alice` to `#osu` and poll as `Bob`. Run `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send 'channel_join:#osu' --send 'public_msg:#osu:hello everyone' --out "$EV/public-send.json"` and `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_B" --send ping --out "$EV/public-recv.json"`. `Alice` receives `CHANNEL_JOIN_SUCCESS` for `#osu`; `Bob` receives `SEND_MESSAGE` with `sender: "Alice"`, `recipient: "#osu"`, `text: "hello everyone"`.
- **Online direct message.** Send a PM from `Alice` to `Bob` and poll as `Bob`. Run `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send 'private_msg:Bob:hi bob' --out "$EV/dm-online-send.json"` and `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_B" --send ping --out "$EV/dm-online-recv.json"`. `Bob` receives `SEND_MESSAGE` with `sender: "Alice"`, `recipient: "Bob"`, `text: "hi bob"`.
- **Offline direct message.** Log `Bob` out (wait 2s after login, send `logout`), send a PM from `Alice` to `Bob`: `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send 'private_msg:Bob:offline note' --out "$EV/dm-offline-send.json"`. Verify DB persistence with `control-bonsai sql --run-id "$BONSAI_VERIFY_RUN_ID" --out "$EV/db-dm.json" "SELECT from_id, to_id, msg, read FROM direct_messages;"` (`read` is `f`). Log `Bob` back in (`control-bonsai bancho-login --run-id "$BONSAI_VERIFY_RUN_ID" --user Bob --password Password123 --out "$EV/bob-relogin.json"`). Login packets include `SEND_MESSAGE` with `Unread messages` and `[...] offline note`, and `direct_messages.read` flips to `t`.
- **Add and verify friend.** Using `Bob`'s user ID `BOB_ID`, run `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send "friend_add:$BOB_ID" --out "$EV/friend-add.json"` and `control-bonsai http --run-id "$BONSAI_VERIFY_RUN_ID" --host osu --method GET --path "/web/osu-getfriends.php?u=Alice&h=42f749ade7f9e195bf475f37a44cafcb" --out "$EV/get-friends.json"`. Status is `200` and body contains `BOB_ID`.
- **Remove friend.** Run `control-bonsai bancho-poll --run-id "$BONSAI_VERIFY_RUN_ID" --token "$TOKEN_A" --send "friend_remove:$BOB_ID" --out "$EV/friend-remove.json"` and re-fetch `/web/osu-getfriends.php`. Body is empty and `friendships` has 0 rows for `Alice`.

## Gotchas

- `SEND_PUBLIC_MESSAGE` is not echoed back to the sender; always poll with a second logged-in user to observe delivery.
- `#announce` requires `write_priv = 16`; normal users can read it but cannot post to it.
- `/web/osu-getfriends.php` and `/web/osu-markasread.php` check that the user's latest `bancho_sessions.last_seen_at` is within 5 minutes (`SessionTTL`), returning `401` otherwise.
- Bancho login automatically marks all unread DMs read on delivery, so calling `/web/osu-markasread.php?u=...&h=...&channel=<sender>` after a normal login returns `200` as a no-op.
