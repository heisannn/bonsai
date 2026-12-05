package db

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db/sqlc"
)

const startupTimeout = 30 * time.Second

// DB owns the migrated connection pool for the injector's lifetime.
type DB struct {
	pool *pgxpool.Pool
}

var (
	_ do.HealthcheckerWithContext = (*DB)(nil)
	_ do.Shutdowner               = (*DB)(nil)
)

// Pool returns the underlying pool.
func (d *DB) Pool() *pgxpool.Pool { return d.pool }

// HealthCheck pings the database.
func (d *DB) HealthCheck(ctx context.Context) error { return d.pool.Ping(ctx) }

// Shutdown closes the pool.
func (d *DB) Shutdown() { d.pool.Close() }

// Provide opens the pool from config.Config and applies migrations.
func Provide(i do.Injector) (*DB, error) {
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()
	pool, err := Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	if logger, err := do.Invoke[*slog.Logger](i); err == nil {
		logger.Info("database ready")
	}
	return &DB{pool: pool}, nil
}

// ProvidePool exposes the pool owned by *DB.
func ProvidePool(i do.Injector) (*pgxpool.Pool, error) {
	d, err := do.Invoke[*DB](i)
	if err != nil {
		return nil, err
	}
	return d.Pool(), nil
}

// ProvideQuerier returns sqlc queries over the pool.
func ProvideQuerier(i do.Injector) (sqlc.Querier, error) {
	pool, err := do.Invoke[*pgxpool.Pool](i)
	if err != nil {
		return nil, err
	}
	return sqlc.New(pool), nil
}

// Package registers *DB, *pgxpool.Pool and sqlc.Querier.
var Package = do.Package(do.Lazy(Provide), do.Lazy(ProvidePool), do.Lazy(ProvideQuerier))
