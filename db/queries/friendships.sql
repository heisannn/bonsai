-- name: AddFriend :exec
INSERT INTO friendships (user_id, friend_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveFriend :exec
DELETE FROM friendships WHERE user_id = $1 AND friend_id = $2;

-- name: ListFriendIDs :many
SELECT friend_id FROM friendships WHERE user_id = $1 ORDER BY friend_id;

-- name: IsFriend :one
SELECT EXISTS (SELECT 1 FROM friendships WHERE user_id = $1 AND friend_id = $2);

-- name: ListFriendsWithMutual :many
SELECT sqlc.embed(users),
    EXISTS (
        SELECT 1 FROM friendships rev
        WHERE rev.user_id = f.friend_id AND rev.friend_id = f.user_id
    )::bool AS mutual
FROM friendships f JOIN users ON users.id = f.friend_id
WHERE f.user_id = $1
ORDER BY users.id ASC;
