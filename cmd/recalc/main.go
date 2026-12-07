// Command recalc recomputes stored scores' pp, best scores in the pp-ordered
// modes and players' pp, accuracy and Bancho rank. It is safe to rerun and to
// run while the services are up.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/osu"
	"github.com/heisannn/bonsai/internal/ppy"
)

func main() {
	var opts osu.RecalcOptions
	userID := flag.Int("user-id", 0, "only recalculate this user (0 = all)")
	mode := flag.Int("mode", -1, "only recalculate this mode, 0-11 (-1 = all)")
	flag.BoolVar(&opts.DryRun, "dry-run", false, "report changes without writing them")
	flag.BoolVar(&opts.OnlyZero, "only-zero", false, "only recalculate scores stored with 0pp")
	flag.IntVar(&opts.Workers, "workers", 4, "beatmaps to recalculate at once")
	flag.Parse()
	if *userID != 0 {
		id := int32(*userID)
		opts.UserID = &id
	}
	if *mode >= 0 {
		m := int16(*mode)
		opts.Mode = &m
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, opts)
	stop()
	if err != nil {
		httpserver.NewLogger(os.Stdout, slog.LevelError, "json", "recalc").Error("recalc failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, opts osu.RecalcOptions) error {
	injector := do.New(
		func(i do.Injector) { do.ProvideValue(i, httpserver.ServiceName("recalc")) },
		config.Package, httpserver.Package, db.Package, cache.Package, ppy.Package, osu.Package,
	)
	defer func() { _ = injector.Shutdown() }()
	logger, err := do.Invoke[*slog.Logger](injector)
	if err != nil {
		return err
	}
	srv, err := do.Invoke[*osu.Server](injector)
	if err != nil {
		return err
	}
	filter := []any{"dry_run", opts.DryRun, "only_zero", opts.OnlyZero, "workers", opts.Workers}
	if opts.UserID != nil {
		filter = append(filter, "user_id", *opts.UserID)
	}
	if opts.Mode != nil {
		filter = append(filter, "mode", *opts.Mode)
	}
	logger.Info("recalc started", filter...)
	r, err := srv.Recalculate(ctx, opts)
	logger.Info("recalc finished", "dry_run", opts.DryRun,
		"beatmaps_processed", r.BeatmapsProcessed, "beatmaps_failed", r.BeatmapsFailed,
		"scores_scanned", r.ScoresScanned, "scores_updated", r.ScoresUpdated,
		"best_status_updated", r.BestStatusUpdated, "stats_updated", r.StatsUpdated, "stats_failed", r.StatsFailed)
	if err != nil {
		return fmt.Errorf("recalculate: %w", err)
	}
	return nil
}
