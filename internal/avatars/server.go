// Package avatars serves a.*: player avatars from {DATA_DIR}/avatars with the
// same lookup order as bancho.py's nginx try_files.
package avatars

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/labstack/echo/v5"

	avatarsapi "github.com/heisannn/bonsai/internal/api/avatars"
)

// Server implements avatarsapi.ServerInterface.
type Server struct {
	dir string
}

var _ avatarsapi.ServerInterface = (*Server)(nil)

// New returns a Server reading avatars from dir. dir may not exist yet;
// requests then answer 404.
func New(dir string) *Server {
	return &Server{dir: dir}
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
	// Opened per request so a directory created after startup is picked up.
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return echo.ErrNotFound
		}
		return err
	}
	defer root.Close()

	candidates := make([]string, 0, len(suffixes)+1)
	for _, suf := range suffixes {
		candidates = append(candidates, userID+suf)
	}
	candidates = append(candidates, "default.jpg")

	for _, name := range candidates {
		f, err := root.Open(name)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			f.Close()
			continue
		}
		defer f.Close()
		ct, ok := contentTypes[strings.ToLower(path.Ext(name))]
		if !ok {
			ct = "application/octet-stream"
		}
		c.Response().Header().Set(echo.HeaderContentType, ct)
		http.ServeContent(c.Response(), c.Request(), name, info.ModTime(), f)
		return nil
	}
	return echo.ErrNotFound
}
