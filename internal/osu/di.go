package osu

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/officialosu"
)

// ProvideHTTPClient returns the client used for beatmap mirror requests.
func ProvideHTTPClient(do.Injector) (*http.Client, error) {
	return &http.Client{Timeout: 15 * time.Second}, nil
}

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
	client, err := do.Invoke[*http.Client](i)
	if err != nil {
		return nil, err
	}
	logger, err := do.Invoke[*slog.Logger](i)
	if err != nil {
		return nil, err
	}
	store, err := do.Invoke[cache.Store](i)
	if err != nil {
		return nil, err
	}
	official, err := do.Invoke[*officialosu.Client](i)
	if err != nil {
		return nil, err
	}
	return NewServer(q, cfg, client, logger, store, official), nil
}

// ProvideRoutes mounts the osu.* handlers.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { Register(e, srv) }, nil
}

// Package registers *http.Client, *Server and its routes.
var Package = do.Package(do.Lazy(ProvideHTTPClient), do.Lazy(ProvideServer), do.Lazy(ProvideRoutes))
