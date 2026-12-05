// Command assets runs the bonsai assets service.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/assets"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/httpserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "assets", config.Package, httpserver.Package, assets.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "assets").Error("service exited", "err", err)
		os.Exit(1)
	}
}
