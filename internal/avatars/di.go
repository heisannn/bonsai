package avatars

import (
	"path/filepath"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	avatarsapi "github.com/heisannn/bonsai/internal/api/avatars"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
)

// ProvideServer builds the Server from config.Config.
func ProvideServer(i do.Injector) (*Server, error) {
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	q, err := do.Invoke[sqlc.Querier](i)
	if err != nil {
		return nil, err
	}
	return New(filepath.Join(cfg.DataDir, "avatars"), q, cfg.OfficialAvatarsURL), nil
}

// ProvideRoutes mounts the avatars handlers.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { avatarsapi.RegisterHandlers(e, srv) }, nil
}

// Package registers *Server and its routes.
var Package = do.Package(do.Lazy(ProvideServer), do.Lazy(ProvideRoutes))
