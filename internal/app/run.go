// Package app builds a service from do packages and runs it until shutdown.
package app

import (
	"context"
	"log/slog"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/httpserver"
)

// Build creates the injector from pkgs and mounts the service routes on the
// shared Echo instance. On error the injector is already shut down.
func Build(pkgs ...func(do.Injector)) (*do.RootScope, *echo.Echo, error) {
	injector := do.New(pkgs...)
	e, err := do.Invoke[*echo.Echo](injector)
	if err != nil {
		_ = injector.Shutdown()
		return nil, nil, err
	}
	register, err := do.Invoke[httpserver.RouteRegistrar](injector)
	if err != nil {
		_ = injector.Shutdown()
		return nil, nil, err
	}
	register(e)
	return injector, e, nil
}

// Run builds the named service and serves it until ctx is cancelled, then shuts
// down the HTTP server followed by every DI service in reverse dependency order.
func Run(ctx context.Context, service string, pkgs ...func(do.Injector)) error {
	allPkgs := make([]func(do.Injector), 0, len(pkgs)+1)
	allPkgs = append(allPkgs, func(i do.Injector) {
		do.ProvideValue(i, httpserver.ServiceName(service))
	})
	allPkgs = append(allPkgs, pkgs...)

	injector, e, err := Build(allPkgs...)
	if err != nil {
		return err
	}
	logger, err := do.Invoke[*slog.Logger](injector)
	if err != nil {
		_ = injector.Shutdown()
		return err
	}
	slog.SetDefault(logger)
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), httpserver.ShutdownTimeout)
		defer cancel()
		report := injector.ShutdownWithContext(shutdownCtx)
		for svc, err := range report.Errors {
			if err != nil {
				logger.Error("shutdown service", "dependency", svc.Service, "err", err)
			}
		}
	}()
	cfg, err := do.Invoke[config.Config](injector)
	if err != nil {
		return err
	}
	return httpserver.Run(ctx, cfg.ListenAddr, e, logger)
}
