// Command bancho serves the osu! stable Bancho endpoint (c.*, ce.*, c4.*, c5.*, c6.*).
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/bancho"
	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/officialosu"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "bancho", config.Package, httpserver.Package, db.Package, cache.Package, officialosu.Package, bancho.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "bancho").Error("service exited", "err", err)
		os.Exit(1)
	}
}
