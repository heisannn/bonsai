package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/bancho"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const (
	banchoStateTimeout  = 2 * time.Second
	maxBanchoStateBytes = 4 << 20
)

type banchoStateFetcher interface {
	FetchState(ctx context.Context) (bancho.StateSnapshot, error)
}

type httpBanchoState struct {
	url    string
	client *http.Client
}

func newHTTPBanchoState(baseURL string) httpBanchoState {
	return httpBanchoState{
		url:    strings.TrimRight(baseURL, "/") + "/internal/state",
		client: &http.Client{Timeout: banchoStateTimeout},
	}
}

func (h httpBanchoState) FetchState(ctx context.Context) (bancho.StateSnapshot, error) {
	var st bancho.StateSnapshot
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return st, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return st, fmt.Errorf("bancho state: status %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, maxBanchoStateBytes)).Decode(&st)
	return st, err
}

// actionNames maps the osu! client's action byte to its API name.
var actionNames = [...]string{
	"idle", "afk", "playing", "editing", "modding", "multiplayer", "watching",
	"testing", "submitting", "paused", "lobby", "multiplaying", "osu_direct",
}

func actionName(a uint8) string {
	if int(a) < len(actionNames) {
		return actionNames[a]
	}
	return actionNames[0]
}

// banchoSnapshot returns bancho's live state; ok is false when bancho is not
// configured or did not answer.
func (s *Server) banchoSnapshot(ctx context.Context) (bancho.StateSnapshot, bool) {
	if s.bancho == nil {
		return bancho.StateSnapshot{}, false
	}
	st, err := s.bancho.FetchState(ctx)
	if err != nil {
		s.logger.Warn("fetch bancho state", "err", err)
		return bancho.StateSnapshot{}, false
	}
	return st, true
}

// ListOnlineUsers handles GET /api/v2/bonsai/online. It reads bancho's live
// sessions, or, without them, the users seen within onlineWindow.
func (s *Server) ListOnlineUsers(c *echo.Context) error {
	viewer, err := s.resolveAuth(c)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	var online []api.OnlineUser
	if st, ok := s.banchoSnapshot(ctx); ok {
		online, err = s.liveOnlineUsers(ctx, st, viewer)
	} else {
		online, err = s.recentOnlineUsers(ctx, viewer)
	}
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, api.OnlineUsersResponse{Users: online, Total: int32(len(online))})
}

func (s *Server) onlineUser(u sqlc.User) api.OnlineUser {
	uc := s.userCompact(u)
	uc.IsOnline = true
	return api.OnlineUser{User: uc, Action: actionName(0), Mode: api.Osu}
}

func (s *Server) liveOnlineUsers(ctx context.Context, st bancho.StateSnapshot, viewer *sqlc.User) ([]api.OnlineUser, error) {
	out := []api.OnlineUser{}
	if len(st.Online) == 0 {
		return out, nil
	}
	ids := make([]int32, len(st.Online))
	for i, o := range st.Online {
		ids[i] = o.UserID
	}
	users, err := s.q.ListUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int32]sqlc.User, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	for _, o := range st.Online {
		u, ok := byID[o.UserID]
		if !ok || !canSee(viewer, u) {
			continue
		}
		ou := s.onlineUser(u)
		ou.Action, ou.InfoText, ou.MapId = actionName(o.Action), o.InfoText, o.MapID
		ou.Mode, _ = modeToRuleset(int16(o.Mode))
		out = append(out, ou)
	}
	return out, nil
}

func (s *Server) recentOnlineUsers(ctx context.Context, viewer *sqlc.User) ([]api.OnlineUser, error) {
	users, err := s.q.ListOnlineUsers(ctx, s.now().Add(-onlineWindow))
	if err != nil {
		return nil, err
	}
	out := []api.OnlineUser{}
	for _, u := range users {
		if canSee(viewer, u) {
			out = append(out, s.onlineUser(u))
		}
	}
	return out, nil
}

// ListMatches handles GET /api/v2/bonsai/matches. Without bancho's live
// state the list is empty.
func (s *Server) ListMatches(c *echo.Context) error {
	st, _ := s.banchoSnapshot(c.Request().Context())
	out := api.MatchesResponse{Matches: make([]api.MatchSummary, len(st.Matches)), Total: int32(len(st.Matches))}
	for i, m := range st.Matches {
		out.Matches[i] = api.MatchSummary{
			Id: m.ID, Name: m.Name, InProgress: m.InProgress, MapName: m.MapName, HostId: m.HostID, HostName: m.HostName,
		}
	}
	return c.JSON(http.StatusOK, out)
}
