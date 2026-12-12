-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserBySafeName :one
SELECT * FROM users WHERE safe_name = $1;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ListUsersByIDs :many
SELECT * FROM users WHERE id = ANY(@ids::int[]) ORDER BY id;

-- name: UsernameExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE safe_name = $1);

-- name: EmailExists :one
SELECT EXISTS (SELECT 1 FROM users WHERE lower(email) = lower(@email::text));

-- name: CreateUser :one
INSERT INTO users (name, safe_name, email, pw_bcrypt, privileges, country)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateUserPrivileges :exec
UPDATE users SET privileges = $2, updated_at = now() WHERE id = $1;

-- name: UpdateUserCountry :exec
UPDATE users SET country = $2, updated_at = now() WHERE id = $1;

-- name: UpdateUserSilenceEnd :exec
UPDATE users SET silence_end = $2, updated_at = now() WHERE id = $1;

-- name: UpdateUserPassword :exec
UPDATE users SET pw_bcrypt = $2, updated_at = now() WHERE id = $1;

-- name: CreateImpersonationUser :one
INSERT INTO users (name, safe_name, email, pw_bcrypt, privileges, country, bancho_user_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateImpersonationUser :one
UPDATE users SET name = $2, country = $3, bancho_user_id = $4, updated_at = now()
WHERE id = $1
RETURNING *;

-- name: SearchUsers :many
SELECT * FROM users
WHERE (privileges & 1) = 1
  AND (name ILIKE @pattern OR safe_name ILIKE @pattern)
ORDER BY id ASC
LIMIT @max_rows;

-- name: ToggleOfficialLeaderboard :one
UPDATE users SET hide_official_leaderboard = NOT hide_official_leaderboard, updated_at = now()
WHERE id = $1
RETURNING hide_official_leaderboard;

-- name: ToggleBanchoRank :one
UPDATE users SET use_bancho_rank = NOT use_bancho_rank, updated_at = now()
WHERE id = $1
RETURNING use_bancho_rank;
