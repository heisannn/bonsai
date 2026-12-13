package app_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/samber/do/v2"

	"github.com/heisannn/bonsai/internal/app"
	"github.com/heisannn/bonsai/internal/assets"
	"github.com/heisannn/bonsai/internal/avatars"
	"github.com/heisannn/bonsai/internal/bancho"
	"github.com/heisannn/bonsai/internal/beatmaps"
	"github.com/heisannn/bonsai/internal/cache"
	"github.com/heisannn/bonsai/internal/config"
	"github.com/heisannn/bonsai/internal/db"
	"github.com/heisannn/bonsai/internal/db/sqlc"
	"github.com/heisannn/bonsai/internal/httpserver"
	"github.com/heisannn/bonsai/internal/osu"
	"github.com/heisannn/bonsai/internal/ppy"
	"github.com/heisannn/bonsai/internal/webapi"
)

func quietLogger(i do.Injector) {
	do.OverrideValue(i, slog.New(slog.DiscardHandler))
}

type probe struct{ err error }

func (p *probe) HealthCheck(context.Context) error { return p.err }

var _ do.HealthcheckerWithContext = (*probe)(nil)

func probePackage(err error) func(do.Injector) {
	return do.Package(
		do.Lazy(func(do.Injector) (*probe, error) { return &probe{err: err}, nil }),
		do.Lazy(func(i do.Injector) (httpserver.RouteRegistrar, error) {
			if _, err := do.Invoke[*probe](i); err != nil {
				return nil, err
			}
			return func(*echo.Echo) {}, nil
		}),
	)
}

func healthz(t *testing.T, e *echo.Echo) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	return rec.Code, rec.Body.String()
}

func TestHealthzReflectsHealthcheckers(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		wantCode int
		wantBody string
	}{
		{"healthy", nil, http.StatusOK, "ok"},
		{"unhealthy", errors.New("down"), http.StatusServiceUnavailable, "unhealthy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			injector, e, err := app.Build(httpserver.Package, quietLogger, probePackage(tc.err))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = injector.Shutdown() })
			if code, body := healthz(t, e); code != tc.wantCode || body != tc.wantBody {
				t.Fatalf("got %d %q, want %d %q", code, body, tc.wantCode, tc.wantBody)
			}
		})
	}
}

func TestBuildFailsWithoutRoutes(t *testing.T) {
	if _, _, err := app.Build(httpserver.Package, quietLogger); err == nil {
		t.Fatal("Build succeeded without a RouteRegistrar")
	}
}

type recorder struct {
	mu    sync.Mutex
	order []string
}

func (r *recorder) add(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.order = append(r.order, name)
}

type (
	base   struct{ r *recorder }
	middle struct{ r *recorder }
	top    struct{ r *recorder }
)

func (s *base) Shutdown()   { s.r.add("base") }
func (s *middle) Shutdown() { s.r.add("middle") }
func (s *top) Shutdown()    { s.r.add("top") }

func TestShutdownRunsInReverseDependencyOrder(t *testing.T) {
	rec := &recorder{}
	injector := do.New(
		do.Lazy(func(do.Injector) (*base, error) { return &base{rec}, nil }),
		do.Lazy(func(i do.Injector) (*middle, error) {
			if _, err := do.Invoke[*base](i); err != nil {
				return nil, err
			}
			return &middle{rec}, nil
		}),
		do.Lazy(func(i do.Injector) (*top, error) {
			if _, err := do.Invoke[*middle](i); err != nil {
				return nil, err
			}
			return &top{rec}, nil
		}),
	)
	if _, err := do.Invoke[*top](injector); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if report := injector.ShutdownWithContext(ctx); !report.Succeed {
		t.Fatal(report)
	}
	if want := []string{"top", "middle", "base"}; !slices.Equal(rec.order, want) {
		t.Fatalf("shutdown order %v, want %v", rec.order, want)
	}
}

// stubQuerier answers the queries service providers run at startup.
type stubQuerier struct{ sqlc.Querier }

func (stubQuerier) DeleteStaleSessions(context.Context, time.Time) (int64, error) { return 0, nil }
func (stubQuerier) UsernameExists(context.Context, string) (bool, error)          { return false, nil }
func (stubQuerier) ListChannels(context.Context) ([]sqlc.Channel, error)          { return nil, nil }
func (stubQuerier) DeleteExpiredWebSessions(context.Context) (int64, error)       { return 0, nil }

func TestServiceGraphsAreComplete(t *testing.T) {
	overrides := func(i do.Injector) {
		quietLogger(i)
		do.OverrideValue(i, config.Config{DataDir: t.TempDir(), OfficialBeatmapsURL: "https://b.example"})
		do.OverrideValue[sqlc.Querier](i, stubQuerier{})
	}
	for name, pkgs := range map[string][]func(do.Injector){
		"bancho":   {config.Package, httpserver.Package, db.Package, cache.Package, ppy.Package, bancho.Package},
		"osu":      {config.Package, httpserver.Package, db.Package, cache.Package, ppy.Package, osu.Package},
		"beatmaps": {config.Package, httpserver.Package, beatmaps.Package},
		"avatars":  {config.Package, httpserver.Package, db.Package, avatars.Package},
		"assets":   {config.Package, httpserver.Package, assets.Package},
		"api":      {config.Package, httpserver.Package, db.Package, webapi.Package},
	} {
		t.Run(name, func(t *testing.T) {
			injector, e, err := app.Build(append(pkgs, overrides)...)
			if err != nil {
				t.Fatal(err)
			}
			if code, body := healthz(t, e); code != http.StatusOK {
				t.Fatalf("healthz %d %q", code, body)
			}
			if len(e.Router().Routes()) < 2 {
				t.Fatalf("no service routes registered: %v", e.Router().Routes())
			}
			if report := injector.Shutdown(); !report.Succeed {
				t.Fatal(report)
			}
		})
	}
}

func TestHealthcheck(t *testing.T) {
	t.Run("healthy", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/healthz" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		addr := srv.Listener.Addr().String()
		if err := app.Healthcheck(context.Background(), addr); err != nil {
			t.Fatalf("Healthcheck(%q) failed: %v", addr, err)
		}
	})

	t.Run("unhealthy status", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		if err := app.Healthcheck(context.Background(), srv.Listener.Addr().String()); err == nil {
			t.Fatal("Healthcheck succeeded on 503")
		}
	})

	t.Run("invalid addr", func(t *testing.T) {
		if err := app.Healthcheck(context.Background(), "not-a-host-port"); err == nil {
			t.Fatal("Healthcheck succeeded on invalid LISTEN_ADDR")
		}
	})
}
