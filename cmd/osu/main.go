// Command osu serves the osu.* subdomain used by the osu! stable client.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/officialosu"
	"github.com/heisannn/bonsai/internal/osu"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "osu", config.Package, httpserver.Package, db.Package, cache.Package, officialosu.Package, osu.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "osu").Error("service exited", "err", err)
		os.Exit(1)
	}
}
