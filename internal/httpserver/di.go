package httpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
)

// ServiceName identifies the running subdomain binary in structured logs.
type ServiceName string

// NewLogger builds a structured slog.Logger writing JSON or text to w.
func NewLogger(w io.Writer, level slog.Level, format, service string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if format == "text" {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	l := slog.New(h)
	if service != "" {
		l = l.With("service", service)
	}
	return l
}

// ProvideLogger returns a structured slog.Logger configured from config.Config
// and optional ServiceName.
func ProvideLogger(i do.Injector) (*slog.Logger, error) {
	cfg := config.Default()
	if loaded, err := do.Invoke[config.Config](i); err == nil {
		cfg = loaded
	}
	var service string
	if name, err := do.Invoke[ServiceName](i); err == nil {
		service = string(name)
	}
	return NewLogger(os.Stdout, cfg.LogLevel, cfg.LogFormat, service), nil
}

// ProvideEcho returns the shared Echo instance whose /healthz reports the
// injector's health checks.
func ProvideEcho(i do.Injector) (*echo.Echo, error) {
	logger, err := do.Invoke[*slog.Logger](i)
	if err != nil {
		return nil, err
	}
	return New(logger, healthCheck(i.RootScope())), nil
}

func healthCheck(i do.Injector) HealthCheckFunc {
	return func(ctx context.Context) error {
		var errs []error
		for name, err := range i.HealthCheckWithContext(ctx) {
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			}
		}
		return errors.Join(errs...)
	}
}

// Package registers *slog.Logger and *echo.Echo.
var Package = do.Package(do.Lazy(ProvideLogger), do.Lazy(ProvideEcho))
