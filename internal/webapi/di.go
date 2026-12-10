package webapi

import (
	"context"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/samber/do/v2"

	api "github.com/heisannn/bonsai/internal/api/web"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/ppy"
)

const defaultCORSOrigin = "http://localhost:5173"

const sessionCleanupInterval = time.Hour

// ProvideServer builds the Server, with registration running in a pool
// transaction. The pool is resolved on first use.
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
	tx := func(ctx context.Context, fn func(sqlc.Querier) error) error {
		pool, err := do.Invoke[*pgxpool.Pool](i)
		if err != nil {
			return err
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(sqlc.New(tx)) })
	}
	srv := NewServer(q, tx, cfg, logger)
	if srv.official, err = do.Invoke[*ppy.Client](i); err != nil {
		logger.Warn("osu! API client unavailable; impersonation sync disabled", "err", err)
	}
	if cfg.BanchoInternalURL != "" {
		srv.bancho = newHTTPBanchoState(cfg.BanchoInternalURL)
	}
	return srv, nil
}

// SessionJanitor deletes expired web sessions in the background until Shutdown.
type SessionJanitor struct {
	cancel context.CancelFunc
	done   chan struct{}
}

var _ do.Shutdowner = (*SessionJanitor)(nil)

// StartSessionJanitor runs srv.CleanupExpiredSessions every interval.
func StartSessionJanitor(srv *Server, interval time.Duration) *SessionJanitor {
	ctx, cancel := context.WithCancel(context.Background())
	j := &SessionJanitor{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(j.done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			if n, err := srv.CleanupExpiredSessions(ctx); err != nil && ctx.Err() == nil {
				srv.logger.Warn("delete expired web sessions", "err", err)
			} else if n > 0 {
				srv.logger.Info("deleted expired web sessions", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return j
}

// Shutdown stops the janitor and waits for it to exit.
func (j *SessionJanitor) Shutdown() {
	j.cancel()
	<-j.done
}

// ProvideSessionJanitor starts the janitor over the injected Server.
func ProvideSessionJanitor(i do.Injector) (*SessionJanitor, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	return StartSessionJanitor(srv, sessionCleanupInterval), nil
}

// ProvideRoutes mounts the api.* handlers and starts the session janitor.
func ProvideRoutes(i do.Injector) (httpserver.RouteRegistrar, error) {
	srv, err := do.Invoke[*Server](i)
	if err != nil {
		return nil, err
	}
	if _, err := do.Invoke[*SessionJanitor](i); err != nil {
		return nil, err
	}
	return func(e *echo.Echo) { Register(e, srv) }, nil
}

// Package registers *Server, the session janitor and the routes.
var Package = do.Package(do.Lazy(ProvideServer), do.Lazy(ProvideSessionJanitor), do.Lazy(ProvideRoutes))

// Register mounts every api.* route on e behind a credentialed CORS policy,
// since the web frontend runs on another origin. The auth routes also get a
// per-IP rate limit and CSRF checks.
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

	limit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(srv.authRate),
		// api.* runs behind the reverse proxy, so the client is in X-Forwarded-For.
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return echo.ExtractIPFromXFFHeader()(c.Request()), nil
		},
		DenyHandler: func(c *echo.Context, _ string, _ error) error {
			return errorJSON(c, http.StatusTooManyRequests, "too many requests")
		},
	})
	origin := requireOrigin(origins)
	api.RegisterHandlersWithOptions(e, srv, api.RegisterHandlersOptions{
		OperationMiddlewares: map[string][]echo.MiddlewareFunc{
			"registerWebAccount": {limit, origin, requireJSON},
			"loginWebAccount":    {limit, origin, requireJSON},
			"logoutWebAccount":   {origin},

			"uploadAvatar":              {origin},
			"deleteAvatar":              {origin},
			"changePassword":            {limit, origin, requireJSON},
			"syncImpersonation":         {limit, origin},
			"addFriend":                 {origin, requireJSON},
			"removeFriend":              {origin},
			"toggleBeatmapsetFavourite": {origin, requireJSON},
			"createComment":             {limit, origin, requireJSON},
		},
	})
}

// requireOrigin rejects cross-site requests: an Origin header, when present,
// must be one of the CORS origins. Requests without Origin are not from a
// browser form or fetch on another site.
func requireOrigin(allowed []string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			o := c.Request().Header.Get("Origin")
			if o != "" && !slices.Contains(allowed, "*") && !slices.Contains(allowed, o) {
				return errorJSON(c, http.StatusForbidden, "origin not allowed")
			}
			return next(c)
		}
	}
}

// requireJSON rejects bodies that are not application/json, which an HTML
// form on another site cannot send without a CORS preflight.
func requireJSON(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		mt, _, err := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
		if err != nil || mt != "application/json" {
			return errorJSON(c, http.StatusUnsupportedMediaType, "content type must be application/json")
		}
		return next(c)
	}
}
