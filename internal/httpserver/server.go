// Package httpserver builds and runs the Echo v5 server shared by every bonsai service.
package httpserver

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

// ShutdownTimeout bounds how long Run waits for in-flight requests on shutdown.
const ShutdownTimeout = 10 * time.Second

// RouteRegistrar mounts a service's handlers on e.
type RouteRegistrar func(e *echo.Echo)

// HealthCheckFunc reports whether the service's dependencies are healthy.
type HealthCheckFunc func(context.Context) error

// New returns an Echo instance with panic recovery, slog request logging and
// GET /healthz, which answers 503 when checkHealth (if non-nil) fails.
func New(logger *slog.Logger, checkHealth HealthCheckFunc) *echo.Echo {
	e := echo.NewWithConfig(echo.Config{Logger: logger})
	e.Use(middleware.Recover())
	e.Use(middleware.RequestLogger())
	e.GET("/healthz", func(c *echo.Context) error {
		if checkHealth != nil {
			if err := checkHealth(c.Request().Context()); err != nil {
				logger.Warn("health check failed", "err", err)
				return c.String(http.StatusServiceUnavailable, "unhealthy")
			}
		}
		return c.String(http.StatusOK, "ok")
	})
	return e
}

// Run serves handler on addr until ctx is cancelled, then shuts down gracefully.
func Run(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	sc := echo.StartConfig{
		Address:         addr,
		HideBanner:      true,
		HidePort:        true,
		GracefulTimeout: ShutdownTimeout,
		ListenerAddrFunc: func(a net.Addr) {
			logger.Info("listening", "addr", a.String())
		},
		OnShutdownError: func(err error) {
			logger.Error("graceful shutdown", "err", err)
		},
	}
	return sc.Start(ctx, handler)
}
