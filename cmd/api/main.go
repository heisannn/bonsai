// Command api serves the api.* subdomain used by the bonsai web frontend.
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
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/webapi"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.Run(ctx, "api", config.Package, httpserver.Package, db.Package, cache.Package, ppy.Package, webapi.Package)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "api").Error("service exited", "err", err)
		os.Exit(1)
	}
}
