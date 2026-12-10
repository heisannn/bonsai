package bancho

import (
	"net/http"
	"slices"

	"github.com/labstack/echo/v5"
)

// OnlineSessionSnapshot is one online user's presence in StateSnapshot.
type OnlineSessionSnapshot struct {
	UserID   int32  `json:"user_id"`
	Action   uint8  `json:"action"`
	InfoText string `json:"info_text"`
	Mode     uint8  `json:"mode"`
	MapID    int32  `json:"map_id"`
}

// MatchSnapshot is one multiplayer lobby in StateSnapshot.
type MatchSnapshot struct {
	ID         int32  `json:"id"`
	Name       string `json:"name"`
	InProgress bool   `json:"in_progress"`
	MapName    string `json:"map_name"`
	HostID     int32  `json:"host_id"`
	HostName   string `json:"host_name"`
}

// StateSnapshot is the hub's live state as served on GET /internal/state.
// Restricted users are included; readers decide who may see them.
type StateSnapshot struct {
	Online  []OnlineSessionSnapshot `json:"online"`
	Matches []MatchSnapshot         `json:"matches"`
}

// Snapshot copies the online users (one session each, by user ID) and the
// matches (by ID).
func (h *Hub) Snapshot() StateSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	sessions := h.sessionsLocked()
	out := StateSnapshot{
		Online:  make([]OnlineSessionSnapshot, len(sessions)),
		Matches: make([]MatchSnapshot, 0, len(h.matches)),
	}
	for i, s := range sessions {
		out.Online[i] = OnlineSessionSnapshot{UserID: s.UserID, Action: s.Action, InfoText: s.InfoText, Mode: s.Mode, MapID: s.MapID}
	}
	for _, m := range h.matches {
		out.Matches = append(out.Matches, MatchSnapshot{
			ID: m.ID, Name: m.Name, InProgress: m.InProgress, MapName: m.MapName, HostID: m.HostID, HostName: m.HostName,
		})
	}
	slices.SortFunc(out.Matches, func(a, b MatchSnapshot) int { return int(a.ID) - int(b.ID) })
	return out
}

// GetInternalState handles GET /internal/state for api.*. The reverse proxy
// keeps /internal/* off the public hosts.
func (s *Server) GetInternalState(c *echo.Context) error {
	return c.JSON(http.StatusOK, s.hub.Snapshot())
}
