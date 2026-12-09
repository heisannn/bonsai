package webapi

import (
	"net/http"

	"github.com/labstack/echo/v5"

	api "github.com/heisannn/bonsai/internal/api/web"
)

// GetServerStatus handles GET /api/v2/bonsai/status. Multiplayer is not
// implemented, so active_matches is always 0.
func (s *Server) GetServerStatus(c *echo.Context) error {
	st, err := s.q.GetServerStats(c.Request().Context(), s.now().Add(-onlineWindow))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, api.ServerStatus{
		RegisteredUsers: int32(st.RegisteredUsers),
		OnlineUsers:     int32(st.OnlineUsers),
		TotalScores:     st.TotalScores,
		ActiveMatches:   0,
	})
}
