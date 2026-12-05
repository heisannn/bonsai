// Package assets serves assets.*: static files from {DATA_DIR}/assets with
// nginx-like directory handling (no listing).
package assets

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/labstack/echo/v5"

	assetsapi "github.com/heisannn/bonsai/internal/api/assets"
)

// Server implements assetsapi.ServerInterface.
type Server struct {
	dir string
}

var _ assetsapi.ServerInterface = (*Server)(nil)

// New returns a Server reading files from dir. dir may not exist yet;
// requests then answer 404.
func New(dir string) *Server {
	return &Server{dir: dir}
}

// Register adds the generated routes plus a catch-all, because the generated
// /:file_path only matches one segment while any nested path must be served.
func Register(e *echo.Echo, s *Server) {
	assetsapi.RegisterHandlers(e, s)
	e.GET("/*", func(c *echo.Context) error {
		return s.serve(c, strings.TrimPrefix(c.Request().URL.Path, "/"), "application/octet-stream")
	})
}

func (s *Server) GetClientMedalImage(c *echo.Context, medalFilename string) error {
	if strings.ContainsAny(medalFilename, "/\\") {
		return echo.ErrNotFound
	}
	return s.serve(c, "medals/client/"+medalFilename, "image/png")
}

func (s *Server) GetStaticAsset(c *echo.Context, filePath string) error {
	return s.serve(c, filePath, "application/octet-stream")
}

// serve answers rel (relative to the assets root, "" meaning the root itself).
func (s *Server) serve(c *echo.Context, rel, fallbackType string) error {
	trailingSlash := rel == "" || strings.HasSuffix(rel, "/")
	name := strings.Trim(rel, "/")
	if name == "" {
		name = "."
	}
	if strings.ContainsRune(name, 0) || !fs.ValidPath(name) {
		return echo.ErrNotFound
	}

	root, err := os.OpenRoot(s.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return echo.ErrNotFound
		}
		return err
	}
	defer root.Close()

	f, err := root.Open(name)
	if err != nil {
		return echo.ErrNotFound
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return echo.ErrNotFound
	}

	if info.IsDir() {
		if trailingSlash {
			return echo.ErrForbidden
		}
		loc := c.Request().URL.EscapedPath() + "/"
		if q := c.Request().URL.RawQuery; q != "" {
			loc += "?" + q
		}
		return c.Redirect(http.StatusMovedPermanently, loc)
	}
	if !info.Mode().IsRegular() || trailingSlash {
		return echo.ErrNotFound
	}

	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = fallbackType
	}
	c.Response().Header().Set(echo.HeaderContentType, ct)
	http.ServeContent(c.Response(), c.Request(), info.Name(), info.ModTime(), f)
	return nil
}
