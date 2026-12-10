package webapi

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/bancho"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

func (f *fakeDB) favouriteCount(setID int32) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int32
	for _, fav := range f.favourites {
		if fav[1] == setID {
			n++
		}
	}
	return n
}

func (f *fakeDB) ListOnlineUsers(_ context.Context, _ time.Time) ([]sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.User
	for _, id := range slices.Sorted(slices.Values(f.online)) {
		out = append(out, f.users[id])
	}
	return out, nil
}

func (f *fakeDB) ListUsersByIDs(_ context.Context, ids []int32) ([]sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.User
	for _, id := range ids {
		if u, ok := f.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeDB) ListFriendsWithMutual(_ context.Context, userID int32) ([]sqlc.ListFriendsWithMutualRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListFriendsWithMutualRow
	for _, id := range slices.Sorted(slices.Values(f.friends[userID])) {
		out = append(out, sqlc.ListFriendsWithMutualRow{User: f.users[id], Mutual: slices.Contains(f.friends[id], userID)})
	}
	return out, nil
}

func (f *fakeDB) AddFriend(_ context.Context, p sqlc.AddFriendParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.friends[p.UserID], p.FriendID) {
		f.friends[p.UserID] = append(f.friends[p.UserID], p.FriendID)
	}
	return nil
}

func (f *fakeDB) RemoveFriend(_ context.Context, p sqlc.RemoveFriendParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.friends[p.UserID] = slices.DeleteFunc(f.friends[p.UserID], func(id int32) bool { return id == p.FriendID })
	return nil
}

func (f *fakeDB) IsFriend(_ context.Context, p sqlc.IsFriendParams) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.friends[p.UserID], p.FriendID), nil
}

func (f *fakeDB) AddFavourite(_ context.Context, p sqlc.AddFavouriteParams) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := [2]int32{p.UserID, p.SetID}
	if slices.Contains(f.favourites, key) {
		return 0, nil
	}
	f.favourites = append(f.favourites, key)
	return 1, nil
}

func (f *fakeDB) RemoveFavourite(_ context.Context, p sqlc.RemoveFavouriteParams) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.favourites)
	f.favourites = slices.DeleteFunc(f.favourites, func(k [2]int32) bool { return k == [2]int32{p.UserID, p.SetID} })
	return int64(before - len(f.favourites)), nil
}

func (f *fakeDB) ListFavouritedSetIDsIn(_ context.Context, p sqlc.ListFavouritedSetIDsInParams) ([]int32, error) {
	f.count("ListFavouritedSetIDsIn")
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int32
	for _, k := range f.favourites {
		if k[0] == p.UserID && slices.Contains(p.SetIds, k[1]) {
			out = append(out, k[1])
		}
	}
	return out, nil
}

func (f *fakeDB) ListUserFavouriteBeatmapsets(_ context.Context, p sqlc.ListUserFavouriteBeatmapsetsParams) ([]sqlc.ListUserFavouriteBeatmapsetsRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListUserFavouriteBeatmapsetsRow
	for _, k := range slices.Backward(f.favourites) {
		if k[0] == p.UserID {
			out = append(out, sqlc.ListUserFavouriteBeatmapsetsRow{Beatmapset: f.sets[k[1]]})
		}
	}
	return page2(out, p.RowOffset, p.MaxRows), nil
}

func (f *fakeDB) UpdateUserPassword(_ context.Context, p sqlc.UpdateUserPasswordParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[p.ID]
	u.PwBcrypt = p.PwBcrypt
	f.users[p.ID] = u
	return nil
}

func (f *fakeDB) DeleteOtherWebSessionsByUser(_ context.Context, p sqlc.DeleteOtherWebSessionsByUserParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, ws := range f.sessions {
		if ws.UserID == p.UserID && k != string(p.TokenHash) {
			delete(f.sessions, k)
		}
	}
	return nil
}

func (f *fakeDB) GetScore(_ context.Context, id int64) (sqlc.Score, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, sc := range f.scores {
		if sc.ID == id {
			return sc, nil
		}
	}
	return sqlc.Score{}, pgx.ErrNoRows
}

func (f *fakeDB) CreateComment(_ context.Context, p sqlc.CreateCommentParams) (sqlc.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cm := sqlc.Comment{
		ID: int64(len(f.comments) + 1), TargetID: p.TargetID, TargetType: p.TargetType, UserID: p.UserID,
		TimeMs: p.TimeMs, Comment: p.Comment, Colour: p.Colour,
		CreatedAt: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(len(f.comments)) * time.Minute),
	}
	f.comments = append(f.comments, cm)
	return cm, nil
}

func (f *fakeDB) webComments(targetType string, targetID int64, includeRestricted bool, viewerID int32) []sqlc.ListWebCommentsRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []sqlc.ListWebCommentsRow
	for _, cm := range f.comments {
		u := f.users[cm.UserID]
		visible := auth.Privileges(u.Privileges).Has(auth.PrivUnrestricted) || includeRestricted || u.ID == viewerID
		if cm.TargetType == targetType && cm.TargetID == targetID && visible {
			out = append(out, sqlc.ListWebCommentsRow{Comment: cm, User: u})
		}
	}
	slices.SortFunc(out, func(a, b sqlc.ListWebCommentsRow) int {
		return cmp.Or(b.Comment.CreatedAt.Compare(a.Comment.CreatedAt), cmp.Compare(b.Comment.ID, a.Comment.ID))
	})
	return out
}

func (f *fakeDB) ListWebComments(_ context.Context, p sqlc.ListWebCommentsParams) ([]sqlc.ListWebCommentsRow, error) {
	return page2(f.webComments(p.TargetType, p.TargetID, p.IncludeRestricted, p.ViewerID), p.RowOffset, p.MaxRows), nil
}

func (f *fakeDB) CountWebComments(_ context.Context, p sqlc.CountWebCommentsParams) (int32, error) {
	return int32(len(f.webComments(p.TargetType, p.TargetID, p.IncludeRestricted, p.ViewerID))), nil
}

type fakeBancho struct {
	state bancho.StateSnapshot
	err   error
}

func (b fakeBancho) FetchState(context.Context) (bancho.StateSnapshot, error) {
	return b.state, b.err
}
