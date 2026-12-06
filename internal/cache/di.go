package cache

import (
	"context"
	"log/slog"
	"time"

	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/config"
)

const startupTimeout = 15 * time.Second

var (
	_ do.HealthcheckerWithContext = (*Redis)(nil)
	_ do.Shutdowner               = (*Redis)(nil)
)

// HealthCheck pings Redis; a disabled cache is always healthy.
func (r *Redis) HealthCheck(ctx context.Context) error {
	if r.client == nil {
		return nil
	}
	return r.client.Ping(ctx).Err()
}

// Shutdown closes the client.
func (r *Redis) Shutdown() {
	if r.client != nil {
		_ = r.client.Close()
	}
}

// Provide connects to REDIS_URL, or returns a disabled cache when it is unset.
func Provide(i do.Injector) (*Redis, error) {
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	if cfg.RedisURL == "" {
		return &Redis{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()
	r, err := Open(ctx, cfg.RedisURL)
	if err != nil {
		return nil, err
	}
	if logger, err := do.Invoke[*slog.Logger](i); err == nil {
		logger.Info("redis ready")
	}
	return r, nil
}

// ProvideStore exposes *Redis as Store.
func ProvideStore(i do.Injector) (Store, error) {
	return do.Invoke[*Redis](i)
}

// Package registers *Redis and Store.
var Package = do.Package(do.Lazy(Provide), do.Lazy(ProvideStore))
