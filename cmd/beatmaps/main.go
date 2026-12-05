// Command beatmaps runs the bonsai beatmaps service.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/beatmaps"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/httpserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "beatmaps", config.Package, httpserver.Package, beatmaps.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "beatmaps").Error("service exited", "err", err)
		os.Exit(1)
	}
}
