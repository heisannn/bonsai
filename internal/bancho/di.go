package bancho

import (
	"context"
	"log/slog"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/officialosu"
)

const (
	startupTimeout = 30 * time.Second
	sweepInterval  = 30 * time.Second
	// sessionTimeout drops clients that stopped polling; osu! polls every few seconds.
	sessionTimeout = 5 * time.Minute
)

// ProvideServer builds the Server, loads channels and starts the stale-session sweeper.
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
	official, err := do.Invoke[*officialosu.Client](i)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()
	// Sessions live in memory, so rows left by a previous process are dead.
	if _, err := q.DeleteStaleSessions(ctx, time.Now()); err != nil {
		return nil, err
	}
	srv := NewServer(q, cfg, logger, official)
	if err := srv.LoadChannels(ctx); err != nil {
		return nil, err
	}
	srv.StartSweeper(sweepInterval, sessionTimeout)
	return srv, nil
}

// ProvideRoutes mounts the Bancho handlers.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { Register(e, srv) }, nil
}

// Package registers *Server and its routes.
var Package = do.Package(do.Lazy(ProvideServer), do.Lazy(ProvideRoutes))
