package osu

import (
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// CheckUpdates handles GET /web/check-updates.php.
func (s *Server) CheckUpdates(c *echo.Context, _ osuapi.CheckUpdatesParams) error {
	return c.NoContent(http.StatusOK)
}

// BanchoConnect handles GET /web/bancho_connect.php.
func (s *Server) BanchoConnect(c *echo.Context, _ osuapi.BanchoConnectParams) error {
	return c.NoContent(http.StatusOK)
}

// GetSeasonal handles GET /web/osu-getseasonal.php.
func (s *Server) GetSeasonal(c *echo.Context) error {
	bgs := s.cfg.SeasonalBGs
	if bgs == nil {
		bgs = []string{}
	}
	return c.JSON(http.StatusOK, bgs)
}

// DoYouReallyWantToAskPeppy handles GET /p/doyoureallywanttoaskpeppy.
func (s *Server) DoYouReallyWantToAskPeppy(c *echo.Context) error {
	return text(c, "This user's ID is usually peppy's (when on bancho), and is blocked from being messaged by the osu! client.")
}

// Hidden anti-cheat flags the client smuggles through lastfm.php's b=a{flags}.
const (
	lastfmHQAssembly    = 1 << 17
	lastfmHQFile        = 1 << 18
	lastfmRegistryEdits = 1 << 19
)

// Lastfm handles GET /web/lastfm.php.
func (s *Server) Lastfm(c *echo.Context, params osuapi.LastfmParams) error {
	user, ok, err := s.authOr401(c, params.Us, params.Ha)
	if !ok {
		return err
	}
	if !strings.HasPrefix(params.B, "a") {
		return text(c, "-3")
	}
	flags, err := strconv.ParseInt(params.B[1:], 10, 64)
	if err != nil {
		return c.String(http.StatusBadRequest, "invalid flags")
	}

	ctx := c.Request().Context()
	restrict := flags&(lastfmHQAssembly|lastfmHQFile) != 0 ||
		(flags&lastfmRegistryEdits != 0 && rand.IntN(32) == 0)
	switch {
	case restrict:
		s.logger.Warn("restricting player for client flags", "user_id", user.ID, "flags", flags)
		priv := auth.Privileges(user.Privileges) &^ auth.PrivUnrestricted
		if err := s.q.UpdateUserPrivileges(ctx, sqlc.UpdateUserPrivilegesParams{ID: user.ID, Privileges: int32(priv)}); err != nil {
			return err
		}
	case flags&lastfmRegistryEdits != 0:
		s.logger.Warn("player has osu! multiaccounting registry edits", "user_id", user.ID)
	default:
		return c.NoContent(http.StatusOK)
	}
	// Both outcomes log the player out of bancho.
	if err := s.q.DeleteSessionsByUser(ctx, user.ID); err != nil {
		return err
	}
	return text(c, "-3")
}

func (s *Server) redirectToOfficial(c *echo.Context) error {
	if !s.cfg.RedirectOsuURLs {
		return c.NoContent(http.StatusNotFound)
	}
	return c.Redirect(http.StatusMovedPermanently, s.cfg.OfficialOsuURL+c.Request().URL.EscapedPath())
}

// RedirectBeatmapset handles GET /beatmapsets/{id}.
func (s *Server) RedirectBeatmapset(c *echo.Context, _ osuapi.RedirectId) error {
	return s.redirectToOfficial(c)
}

// RedirectBeatmap handles GET /beatmaps/{id}.
func (s *Server) RedirectBeatmap(c *echo.Context, _ osuapi.RedirectId) error {
	return s.redirectToOfficial(c)
}

// RedirectBeatmapsetDiscussion handles GET /beatmapsets/{id}/discussion.
func (s *Server) RedirectBeatmapsetDiscussion(c *echo.Context, _ osuapi.RedirectId) error {
	return s.redirectToOfficial(c)
}

// RedirectForumTopic handles GET /community/forums/topics/{id}.
func (s *Server) RedirectForumTopic(c *echo.Context, _ osuapi.RedirectId) error {
	return s.redirectToOfficial(c)
}
