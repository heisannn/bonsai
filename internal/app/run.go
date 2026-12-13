// Package app builds a service from do packages and runs it until shutdown.
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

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
	if len(os.Args) == 2 && (os.Args[1] == "-healthcheck" || os.Args[1] == "--healthcheck") {
		return Healthcheck(ctx, os.Getenv("LISTEN_ADDR"))
	}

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

func Healthcheck(ctx context.Context, listenAddr string) error {
	addr, err := healthcheckAddr(listenAddr)
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: status %d", resp.StatusCode)
	}
	return nil
}

func healthcheckAddr(listenAddr string) (string, error) {
	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" {
		listenAddr = config.Default().ListenAddr
	}
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("healthcheck: invalid LISTEN_ADDR %q: %w", listenAddr, err)
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return net.JoinHostPort(host, port), nil
}
