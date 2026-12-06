package officialosu

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
)

// Provide builds the Client from config, with ranking pages cached in cache.Store.
func Provide(i do.Injector) (*Client, error) {
	cfg, err := do.Invoke[config.Config](i)
	if err != nil {
		return nil, err
	}
	store, err := do.Invoke[cache.Store](i)
	if err != nil {
		return nil, err
	}
	logger, err := do.Invoke[*slog.Logger](i)
	if err != nil {
		return nil, err
	}
	return New(cfg, &http.Client{Timeout: 15 * time.Second}, store, logger), nil
}

// Package registers *Client. It needs config, cache and a logger.
var Package = do.Package(do.Lazy(Provide))
