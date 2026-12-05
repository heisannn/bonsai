package assets

import (
	"path/filepath"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/httpserver"
)

// ProvideServer builds the Server from config.Config.
func ProvideServer(i do.Injector) (*Server, error) {
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	return New(filepath.Join(cfg.DataDir, "assets")), nil
}

// ProvideRoutes mounts the assets handlers.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { Register(e, srv) }, nil
}

// Package registers *Server and its routes.
var Package = do.Package(do.Lazy(ProvideServer), do.Lazy(ProvideRoutes))
