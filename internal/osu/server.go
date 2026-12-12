// Package osu serves the osu.* subdomain: the osu! stable client's web
// endpoints (/web/*.php) plus a few redirects and file downloads.
package osu

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"

	osuapi "github.com/heisannn/bonsai/internal/api/osu"
	"github.com/heisannn/bonsai/internal/auth"
	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/impersonate"
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/scoring"
)

// SessionTTL is how recently a bancho session must have been seen for the
// player to count as online. The client pings bancho every few seconds.
const SessionTTL = 5 * time.Minute

// Server implements osuapi.ServerInterface.
type Server struct {
	q        sqlc.Querier
	cfg      config.Config
	client   *http.Client
	logger   *slog.Logger
	cache    cache.Store
	official *ppy.Client
	now      func() time.Time
}

var _ osuapi.ServerInterface = (*Server)(nil)

// NewServer builds a Server. client is used for beatmap mirror requests;
// nil means http.DefaultClient. store caches official leaderboards; nil
// disables caching. official reads osu.ppy.sh; nil disables it.
func NewServer(q sqlc.Querier, cfg config.Config, client *http.Client, logger *slog.Logger, store cache.Store,
	official *ppy.Client) *Server {
	if client == nil {
		client = http.DefaultClient
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Server{q: q, cfg: cfg, client: client, logger: logger, cache: store, official: official, now: time.Now}
}

// Register mounts every osu.* route on e.
func Register(e *echo.Echo, srv *Server) {
	osuapi.RegisterHandlersWithOptions(e, srv, osuapi.RegisterHandlersOptions{
		OperationMiddlewares: map[string][]echo.MiddlewareFunc{
			"getScreenshot":     {splitScreenshotPathMiddleware()},
			"getUpdatedBeatmap": {hostHeaderMiddleware()},
		},
	})
}

// splitScreenshotPathMiddleware fixes the path params of /ss/:screenshot_id.:extension.
// Echo's router only ends a param at '/', so it binds the whole segment to one
// param literally named "screenshot_id.:extension".
func splitScreenshotPathMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			raw := c.Param("screenshot_id.:extension")
			if raw == "" {
				return next(c)
			}
			id, ext := raw, ""
			if i := strings.LastIndexByte(raw, '.'); i >= 0 {
				id, ext = raw[:i], raw[i+1:]
			}
			c.SetPathValues(echo.PathValues{{Name: "screenshot_id", Value: id}, {Name: "extension", Value: ext}})
			return next(c)
		}
	}
}

// hostHeaderMiddleware exposes r.Host as a Host header: net/http moves Host
// out of r.Header, but the generated wrapper reads it from there.
func hostHeaderMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			if r.Header.Get("Host") == "" && r.Host != "" {
				r.Header.Set("Host", r.Host)
			}
			return next(c)
		}
	}
}

var errUnauthorized = errors.New("osu: unauthorized")

// decodeName undoes the client's extra URL encoding of usernames (on top of
// the query string's own encoding). Like Python's unquote, '+' stays as is.
func decodeName(s string) string {
	if d, err := url.PathUnescape(s); err == nil {
		return d
	}
	return s
}

func (s *Server) authenticatePlayer(ctx context.Context, username, passwordMD5 string) (sqlc.User, sqlc.BanchoSession, error) {
	safe := auth.SafeName(decodeName(username))
	user, sess, err := s.authenticateBySafeName(ctx, safe, passwordMD5, false)
	if errors.Is(err, errUnauthorized) && !strings.HasPrefix(safe, impersonate.Prefix) {
		// osu! stable overwrites its username with the Bancho presence name
		// after login, so impersonation requests arrive without the prefix.
		return s.authenticateBySafeName(ctx, impersonate.Prefix+safe, passwordMD5, true)
	}
	return user, sess, err
}

func (s *Server) authenticateBySafeName(ctx context.Context, safe, passwordMD5 string, requireImpersonation bool) (sqlc.User, sqlc.BanchoSession, error) {
	user, err := s.q.GetUserBySafeName(ctx, safe)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.User{}, sqlc.BanchoSession{}, errUnauthorized
	}
	if err != nil {
		return sqlc.User{}, sqlc.BanchoSession{}, err
	}
	if requireImpersonation && user.BanchoUserID == nil {
		return sqlc.User{}, sqlc.BanchoSession{}, errUnauthorized
	}
	if !auth.VerifyPasswordMD5(passwordMD5, user.PwBcrypt) {
		return sqlc.User{}, sqlc.BanchoSession{}, errUnauthorized
	}
	sess, err := s.q.GetLatestSessionByUser(ctx, user.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlc.User{}, sqlc.BanchoSession{}, errUnauthorized
	}
	if err != nil {
		return sqlc.User{}, sqlc.BanchoSession{}, err
	}
	if s.now().Sub(sess.LastSeenAt) > SessionTTL {
		return sqlc.User{}, sqlc.BanchoSession{}, errUnauthorized
	}
	return user, sess, nil
}

// authOr401 authenticates and, on failure, writes the empty 401 response.
// ok is false when the handler should return err immediately.
func (s *Server) authOr401(c *echo.Context, username, passwordMD5 string) (user sqlc.User, ok bool, err error) {
	user, _, err = s.authenticatePlayer(c.Request().Context(), username, passwordMD5)
	if errors.Is(err, errUnauthorized) {
		return user, false, c.NoContent(http.StatusUnauthorized)
	}
	if err != nil {
		return user, false, err
	}
	return user, true, nil
}

func text(c *echo.Context, body string) error {
	return c.String(http.StatusOK, body)
}

func isNotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// pyFloat formats f like Python's str(float): shortest repr, always with a
// decimal point ("8.5", "9.0").
func pyFloat(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.ContainsAny(s, ".eEnN") {
		s += ".0"
	}
	return s
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func joinInts[T ~int32 | ~int64 | ~int](ids []T) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(int64(id), 10)
	}
	return strings.Join(parts, "\n")
}

const timeFormat = "2006-01-02 15:04:05"

// Server-side ranked status (bancho.py RankedStatus).
const (
	statusPending   int16 = 0
	statusRanked          = scoring.Ranked
	statusApproved        = scoring.Approved
	statusQualified int16 = 4
	statusLoved           = scoring.Loved
)

func hasLeaderboard(status int16) bool {
	return scoring.HasLeaderboard(status)
}

func awardsRankedScore(status int16) bool {
	return status == statusRanked || status == statusApproved
}

// osuAPIStatus maps a server status to osu!api's; ok is false for statuses
// osu!api has no value for.
func osuAPIStatus(status int16) (int, bool) {
	switch status {
	case statusPending:
		return 0, true
	case statusRanked:
		return 1, true
	case statusApproved:
		return 2, true
	case statusQualified:
		return 3, true
	case statusLoved:
		return 4, true
	}
	return 0, false
}

// Mod bits that change the game mode.
const (
	modRelax     int32 = 1 << 7
	modAutopilot int32 = 1 << 13
)

func fullName(set sqlc.Beatmapset, bm sqlc.Beatmap) string {
	return fmt.Sprintf("%s - %s [%s]", set.Artist, set.Title, bm.Version)
}
