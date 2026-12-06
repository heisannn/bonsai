// Command avatars runs the bonsai avatars service.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/avatars"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/httpserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "avatars", config.Package, httpserver.Package, db.Package, avatars.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "avatars").Error("service exited", "err", err)
		os.Exit(1)
	}
}
