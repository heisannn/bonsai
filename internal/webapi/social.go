package webapi

import (
	"context"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const maxCommentRunes = 1000

// onlineUserIDs returns the users with a bancho session seen within onlineWindow.
func (s *Server) onlineUserIDs(ctx context.Context) (map[int32]bool, error) {
	users, err := s.q.ListOnlineUsers(ctx, s.now().Add(-onlineWindow))
	if err != nil {
		return nil, err
	}
	out := make(map[int32]bool, len(users))
	for _, u := range users {
		out[u.ID] = true
	}
	return out, nil
}

func (s *Server) relation(u sqlc.User, mutual, online bool) api.UserRelation {
	target := s.userCompact(u)
	target.IsOnline = online
	return api.UserRelation{Mutual: mutual, RelationType: api.Friend, Target: target, TargetId: u.ID}
}

// ListFriends handles GET /api/v2/friends.
func (s *Server) ListFriends(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	ctx := c.Request().Context()
	rows, err := s.q.ListFriendsWithMutual(ctx, viewer.ID)
	if err != nil {
		return err
	}
	online, err := s.onlineUserIDs(ctx)
	if err != nil {
		return err
	}
	out := []api.UserRelation{}
	for _, r := range rows {
		if canSee(viewer, r.User) {
			out = append(out, s.relation(r.User, r.Mutual, online[r.User.ID]))
		}
	}
	return c.JSON(http.StatusOK, out)
}

// AddFriend handles POST /api/v2/friends. Adding an existing friend is a no-op.
func (s *Server) AddFriend(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	var req api.AddFriendRequest
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	if req.TargetId <= 0 || req.TargetId == viewer.ID {
		return badRequest(c, "invalid target_id")
	}
	ctx := c.Request().Context()
	target, err := s.q.GetUserByID(ctx, req.TargetId)
	if isNotFound(err) || err == nil && !canSee(viewer, target) {
		return notFound(c)
	}
	if err != nil {
		return err
	}
	if err := s.q.AddFriend(ctx, sqlc.AddFriendParams{UserID: viewer.ID, FriendID: target.ID}); err != nil {
		return err
	}
	mutual, err := s.q.IsFriend(ctx, sqlc.IsFriendParams{UserID: target.ID, FriendID: viewer.ID})
	if err != nil {
		return err
	}
	online, err := s.isOnline(ctx, target.ID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, s.relation(target, mutual, online))
}

// RemoveFriend handles DELETE /api/v2/friends/{user}. Removing a user who is
// not a friend is a no-op.
func (s *Server) RemoveFriend(c *echo.Context, user api.FriendUserPathParam) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	if err := s.q.RemoveFriend(c.Request().Context(), sqlc.RemoveFriendParams{UserID: viewer.ID, FriendID: user}); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// GetUserFavouriteBeatmapsets handles GET /api/v2/users/{user}/beatmapsets/favourite.
func (s *Server) GetUserFavouriteBeatmapsets(c *echo.Context, ref api.UserPathParam, params api.GetUserFavouriteBeatmapsetsParams) error {
	u, found, err := s.lookupUser(c, ref)
	if err != nil || !found {
		return err
	}
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	limit, offset := page(params.Limit, params.Offset, 100)
	ctx := c.Request().Context()
	rows, err := s.q.ListUserFavouriteBeatmapsets(ctx, sqlc.ListUserFavouriteBeatmapsetsParams{
		UserID: u.ID, MaxRows: limit, RowOffset: offset,
	})
	if err != nil {
		return err
	}
	sets := make([]sqlc.Beatmapset, len(rows))
	for i, r := range rows {
		sets[i] = r.Beatmapset
	}
	out, err := s.beatmapsetsExtended(ctx, sets, viewer)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, out)
}

// ToggleBeatmapsetFavourite handles POST /api/v2/beatmapsets/{beatmapset}/favourites.
func (s *Server) ToggleBeatmapsetFavourite(c *echo.Context, id api.BeatmapsetPathParam) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	var req api.FavouriteRequest
	if err := c.Bind(&req); err != nil || !req.Action.Valid() {
		return badRequest(c, "invalid action")
	}
	ctx := c.Request().Context()
	if _, err := s.q.GetBeatmapset(ctx, id); isNotFound(err) {
		return notFound(c)
	} else if err != nil {
		return err
	}
	if req.Action == api.Favourite {
		_, err = s.q.AddFavourite(ctx, sqlc.AddFavouriteParams{UserID: viewer.ID, SetID: id})
	} else {
		_, err = s.q.RemoveFavourite(ctx, sqlc.RemoveFavouriteParams{UserID: viewer.ID, SetID: id})
	}
	if err != nil {
		return err
	}
	counts, err := s.q.CountFavouritesBySetIDs(ctx, []int32{id})
	if err != nil {
		return err
	}
	out := api.FavouriteStatus{HasFavourited: req.Action == api.Favourite}
	if len(counts) > 0 {
		out.FavouriteCount = counts[0].Favourites
	}
	return c.JSON(http.StatusOK, out)
}

// commentTargets maps a commentable type to its comments.target_type.
var commentTargets = map[api.CommentableType]string{
	api.CommentableTypeBeatmapset: "song",
	api.CommentableTypeBeatmap:    "map",
	api.CommentableTypeScore:      "replay",
}

func commentJSON(cm sqlc.Comment, kind api.CommentableType) api.Comment {
	return api.Comment{
		Id: cm.ID, CommentableId: cm.TargetID, CommentableType: kind,
		CreatedAt: cm.CreatedAt, Message: cm.Comment, UserId: cm.UserID,
	}
}

// ListComments handles GET /api/v2/comments, newest first. Comments by
// restricted users are shown only to staff and to their author.
func (s *Server) ListComments(c *echo.Context, params api.ListCommentsParams) error {
	target, ok := commentTargets[params.CommentableType]
	if !ok || params.CommentableId <= 0 {
		return badRequest(c, "invalid commentable")
	}
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	filter := sqlc.CountWebCommentsParams{TargetType: target, TargetID: params.CommentableId}
	if viewer != nil {
		filter.IncludeRestricted, filter.ViewerID = isStaff(*viewer), viewer.ID
	}
	limit, offset := page(params.Limit, params.Offset, 100)
	ctx := c.Request().Context()
	rows, err := s.q.ListWebComments(ctx, sqlc.ListWebCommentsParams{
		TargetType: filter.TargetType, TargetID: filter.TargetID, IncludeRestricted: filter.IncludeRestricted,
		ViewerID: filter.ViewerID, MaxRows: limit, RowOffset: offset,
	})
	if err != nil {
		return err
	}
	total, err := s.q.CountWebComments(ctx, filter)
	if err != nil {
		return err
	}
	online, err := s.onlineUserIDs(ctx)
	if err != nil {
		return err
	}
	out := api.CommentBundle{Comments: make([]api.Comment, len(rows)), Users: []api.UserCompact{}, Total: total}
	seen := map[int32]bool{}
	for i, r := range rows {
		out.Comments[i] = commentJSON(r.Comment, params.CommentableType)
		if !seen[r.User.ID] {
			seen[r.User.ID] = true
			uc := s.userCompact(r.User)
			uc.IsOnline = online[r.User.ID]
			out.Users = append(out.Users, uc)
		}
	}
	out.HasMore = int(offset)+len(rows) < int(total)
	return c.JSON(http.StatusOK, out)
}

// CreateComment handles POST /api/v2/comments. Restricted and silenced
// users cannot post.
func (s *Server) CreateComment(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	if viewer == nil {
		return unauthorized(c)
	}
	if !auth.Privileges(viewer.Privileges).Has(auth.PrivUnrestricted) {
		return errorJSON(c, http.StatusForbidden, "restricted users cannot comment")
	}
	if viewer.SilenceEnd != nil && viewer.SilenceEnd.After(s.now()) {
		return errorJSON(c, http.StatusForbidden, "silenced users cannot comment")
	}
	var req api.CreateCommentRequest
	if err := c.Bind(&req); err != nil {
		return badRequest(c, "invalid request body")
	}
	target, ok := commentTargets[req.CommentableType]
	if !ok || req.CommentableId <= 0 {
		return badRequest(c, "invalid commentable")
	}
	msg := strings.TrimSpace(req.Message)
	if n := utf8.RuneCountInString(msg); n < 1 || n > maxCommentRunes {
		return badRequest(c, "message must be 1-1000 characters")
	}
	ctx := c.Request().Context()
	exists, err := s.commentableExists(ctx, req.CommentableType, req.CommentableId)
	if err != nil {
		return err
	}
	if !exists {
		return notFound(c)
	}
	cm, err := s.q.CreateComment(ctx, sqlc.CreateCommentParams{
		TargetID: req.CommentableId, TargetType: target, UserID: viewer.ID, Comment: msg,
	})
	if err != nil {
		return err
	}
	online, err := s.isOnline(ctx, viewer.ID)
	if err != nil {
		return err
	}
	author := s.userCompact(*viewer)
	author.IsOnline = online
	return c.JSON(http.StatusCreated, api.CommentBundle{
		Comments: []api.Comment{commentJSON(cm, req.CommentableType)},
		Users:    []api.UserCompact{author},
		Total:    1,
	})
}

func (s *Server) commentableExists(ctx context.Context, kind api.CommentableType, id int64) (bool, error) {
	if kind != api.CommentableTypeScore && id > math.MaxInt32 {
		return false, nil
	}
	var err error
	switch kind {
	case api.CommentableTypeBeatmapset:
		_, err = s.q.GetBeatmapset(ctx, int32(id))
	case api.CommentableTypeBeatmap:
		_, err = s.q.GetBeatmapByID(ctx, int32(id))
	case api.CommentableTypeScore:
		_, err = s.q.GetScore(ctx, id)
	}
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}
