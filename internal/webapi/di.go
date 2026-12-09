package webapi

import (
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/samber/do/v2"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
)

// defaultCORSOrigin is the Vite dev server, used when CORS_ORIGINS is unset.
const defaultCORSOrigin = "http://localhost:5173"

// ProvideServer builds the Server.
func ProvideServer(i do.Injector) (*Server, error) {
	q, err := do.Invoke[sqlc.Querier](i)
	if err != nil {
		return nil, err
	}
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	logger, err := do.Invoke[*slog.Logger](i)
	if err != nil {
		return nil, err
	}
	return NewServer(q, cfg, logger), nil
}

// ProvideRoutes mounts the api.* handlers.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { Register(e, srv) }, nil
}

// Package registers *Server and its routes.
var Package = do.Package(do.Lazy(ProvideServer), do.Lazy(ProvideRoutes))

// Register mounts every api.* route on e behind a credentialed CORS policy,
// since the web frontend runs on another origin.
func Register(e *echo.Echo, srv *Server) {
	origins := srv.cfg.CORSOrigins
	if len(origins) == 0 {
		origins = []string{defaultCORSOrigin}
	}
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: origins,
		AllowMethods: []string{
			http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions,
		},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-API-Version"},
		AllowCredentials: true,
	}))
	api.RegisterHandlers(e, srv)
}
