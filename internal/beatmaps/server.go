// Package beatmaps serves b.*: every path is a 301 to the official beatmap
// resource server.
package beatmaps

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	beatmapsapi "github.com/heisannn/bonsai/internal/api/beatmaps"
)

// Server implements beatmapsapi.ServerInterface.
type Server struct {
	officialURL string
}

var _ beatmapsapi.ServerInterface = (*Server)(nil)

// New returns a Server redirecting to officialBeatmapsURL (e.g. https://b.ppy.sh).
func New(officialBeatmapsURL string) *Server {
	return &Server{officialURL: strings.TrimRight(officialBeatmapsURL, "/")}
}

// Register adds the generated routes plus a catch-all, because the generated
// /:file_path only matches one segment while bancho.py redirects any path.
func Register(e *echo.Echo, s *Server) {
	beatmapsapi.RegisterHandlers(e, s)
	e.GET("/*", func(c *echo.Context) error { return s.redirect(c) })
}

func (s *Server) GetBeatmapsetThumbnail(c *echo.Context, _ string) error { return s.redirect(c) }

func (s *Server) GetBeatmapsetPreview(c *echo.Context, _ string) error { return s.redirect(c) }

func (s *Server) RedirectAnyBeatmapResource(c *echo.Context, _ string) error { return s.redirect(c) }

// redirect mirrors bancho.py: the decoded path is re-escaped and the query
// string is dropped.
func (s *Server) redirect(c *echo.Context) error {
	start := time.Now()
	path := (&url.URL{Path: c.Request().URL.Path}).EscapedPath()
	ms := float64(time.Since(start).Nanoseconds()) / 1e6
	c.Response().Header().Set("process-time", strconv.FormatFloat(ms, 'f', -1, 64))
	return c.Redirect(http.StatusMovedPermanently, s.officialURL+path)
}
