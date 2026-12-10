package webapi

import (
	"net/http"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
)

// GetServerStatus handles GET /api/v2/bonsai/status. active_matches comes
// from bancho's live state and is 0 without it.
func (s *Server) GetServerStatus(c *echo.Context) error {
	ctx := c.Request().Context()
	st, err := s.q.GetServerStats(ctx, s.now().Add(-onlineWindow))
	if err != nil {
		return err
	}
	live, _ := s.banchoSnapshot(ctx)
	return c.JSON(http.StatusOK, api.ServerStatus{
		RegisteredUsers: int32(st.RegisteredUsers),
		OnlineUsers:     int32(st.OnlineUsers),
		TotalScores:     st.TotalScores,
		ActiveMatches:   int32(len(live.Matches)),
	})
}
