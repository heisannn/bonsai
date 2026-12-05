package assets

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"

	"github.com/heisannn/bonsai/internal/httpserver"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newEcho(dir string) *echo.Echo {
	e := httpserver.New(slog.New(slog.DiscardHandler), nil)
	Register(e, New(dir))
	return e
}

func get(e *echo.Echo, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func setup(t *testing.T) (*echo.Echo, string) {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "assets")
	write(t, filepath.Join(dir, "medals", "client", "osu-combo-500.png"), "combo")
	write(t, filepath.Join(dir, "medals", "client", "noext"), "noext")
	write(t, filepath.Join(dir, "top.txt"), "top")
	write(t, filepath.Join(dir, "unknown.zzz"), "zzz")
	write(t, filepath.Join(base, "secret"), "secret")
	return newEcho(dir), base
}

func TestFiles(t *testing.T) {
	e, _ := setup(t)
	cases := []struct{ target, body, ct string }{
		{"/medals/client/osu-combo-500.png", "combo", "image/png"},
		{"/medals/client/noext", "noext", "image/png"},
		{"/top.txt", "top", "text/plain; charset=utf-8"},
		{"/unknown.zzz", "zzz", "application/octet-stream"},
	}
	for _, tc := range cases {
		rec := get(e, tc.target)
		if rec.Code != http.StatusOK || rec.Body.String() != tc.body {
			t.Errorf("%s: got %d %q, want 200 %q", tc.target, rec.Code, rec.Body.String(), tc.body)
		}
		if got := rec.Header().Get("Content-Type"); got != tc.ct {
			t.Errorf("%s: Content-Type %q, want %q", tc.target, got, tc.ct)
		}
	}
}

func TestDirectories(t *testing.T) {
	e, _ := setup(t)
	cases := []struct {
		target   string
		code     int
		location string
	}{
		{"/medals", http.StatusMovedPermanently, "/medals/"},
		{"/medals/client?x=1", http.StatusMovedPermanently, "/medals/client/?x=1"},
		{"/medals/", http.StatusForbidden, ""},
		{"/medals/client/", http.StatusForbidden, ""},
		{"/", http.StatusForbidden, ""},
	}
	for _, tc := range cases {
		rec := get(e, tc.target)
		if rec.Code != tc.code {
			t.Errorf("%s: got %d, want %d", tc.target, rec.Code, tc.code)
		}
		if got := rec.Header().Get("Location"); got != tc.location {
			t.Errorf("%s: Location %q, want %q", tc.target, got, tc.location)
		}
	}
}

func TestNotFound(t *testing.T) {
	e, _ := setup(t)
	for _, target := range []string{
		"/missing.png",
		"/medals/client/missing.png",
		"/top.txt/",
		"/..%2Fsecret",
		"/medals/client/..%2F..%2F..%2Fsecret",
		"/medals/..%2F..%2Fsecret",
		"/%2E%2E/secret",
	} {
		if rec := get(e, target); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d %q, want 404", target, rec.Code, rec.Body.String())
		}
	}
}

func TestSymlinkEscape(t *testing.T) {
	e, base := setup(t)
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(base, "assets", "link")); err != nil {
		t.Skip(err)
	}
	if rec := get(e, "/link"); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d %q, want 404", rec.Code, rec.Body.String())
	}
}

func TestMissingDir(t *testing.T) {
	e := newEcho(filepath.Join(t.TempDir(), "missing"))
	if rec := get(e, "/medals/client/a.png"); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}
