// Package avatars serves a.*: player avatars from {DATA_DIR}/avatars with the
// same lookup order as bancho.py's nginx try_files, falling back to a.ppy.sh
// for impersonated players and official leaderboard user IDs.
package avatars

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"

	avatarsapi "github.com/heisannn/bonsai/internal/api/avatars"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

// Server implements avatarsapi.ServerInterface.
type Server struct {
	dir         string
	q           sqlc.Querier
	officialURL string
}

var _ avatarsapi.ServerInterface = (*Server)(nil)

// New returns a Server reading avatars from dir. q and officialAvatarsURL
// enable fallback redirects to osu!'s official avatar server when no local
// avatar exists; either may be nil/empty to disable official fallback.
func New(dir string, q sqlc.Querier, officialAvatarsURL string) *Server {
	return &Server{
		dir:         dir,
		q:           q,
		officialURL: strings.TrimRight(officialAvatarsURL, "/"),
	}
}

var suffixes = []string{"", ".png", ".jpg", ".gif", ".jpeg", ".jfif"}

var contentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
}

func (s *Server) GetAvatar(c *echo.Context, userID string) error {
	if userID == "" || userID == "." || strings.ContainsAny(userID, "/\\\x00") || strings.Contains(userID, "..") {
		return echo.ErrNotFound
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if root != nil {
		defer root.Close()
		for _, suf := range suffixes {
			if serveFile(c, root, userID+suf) {
				return nil
			}
		}
	}

	if target, ok, err := s.officialRedirect(c.Request().Context(), userID); err != nil {
		return err
	} else if ok {
		return c.Redirect(http.StatusFound, target)
	}

	if root != nil && serveFile(c, root, "default.jpg") {
		return nil
	}
	return echo.ErrNotFound
}

func (s *Server) officialRedirect(ctx context.Context, userID string) (string, bool, error) {
	if s.officialURL == "" {
		return "", false, nil
	}
	id, err := strconv.ParseInt(userID, 10, 32)
	if err != nil || id <= 0 {
		return "", false, nil
	}
	officialID := int32(id)
	if s.q != nil {
		u, err := s.q.GetUserByID(ctx, officialID)
		switch {
		case err == nil:
			if u.BanchoUserID == nil {
				return "", false, nil
			}
			officialID = *u.BanchoUserID
		case !errors.Is(err, pgx.ErrNoRows):
			return "", false, err
		}
	}
	return s.officialURL + "/" + strconv.FormatInt(int64(officialID), 10), true, nil
}

func serveFile(c *echo.Context, root *os.Root, name string) bool {
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return false
	}
	defer f.Close()
	ct, ok := contentTypes[strings.ToLower(path.Ext(name))]
	if !ok {
		ct = "application/octet-stream"
	}
	c.Response().Header().Set(echo.HeaderContentType, ct)
	http.ServeContent(c.Response(), c.Request(), name, info.ModTime(), f)
	return true
}
