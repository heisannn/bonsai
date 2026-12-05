package avatars

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"

	avatarsapi "github.com/heisannn/bonsai/internal/api/avatars"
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
	avatarsapi.RegisterHandlers(e, New(dir))
	return e
}

func get(e *echo.Echo, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestLookupOrder(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "avatars")
	write(t, filepath.Join(dir, "default.jpg"), "default")
	write(t, filepath.Join(dir, "1"), "raw")
	write(t, filepath.Join(dir, "1.png"), "png1")
	write(t, filepath.Join(dir, "2.png"), "png2")
	write(t, filepath.Join(dir, "2.jpg"), "jpg2")
	write(t, filepath.Join(dir, "3.jpg"), "jpg3")
	write(t, filepath.Join(dir, "3.gif"), "gif3")
	write(t, filepath.Join(dir, "4.gif"), "gif4")
	write(t, filepath.Join(dir, "4.jpeg"), "jpeg4")
	write(t, filepath.Join(dir, "5.jpeg"), "jpeg5")
	write(t, filepath.Join(dir, "5.jfif"), "jfif5")
	write(t, filepath.Join(dir, "6.jfif"), "jfif6")
	write(t, filepath.Join(dir, "7", "x"), "dir") // 7 is a directory
	write(t, filepath.Join(base, "secret"), "secret")
	e := newEcho(dir)

	cases := []struct{ target, body, ct string }{
		{"/1", "raw", "application/octet-stream"},
		{"/2", "png2", "image/png"},
		{"/3?1700000000", "jpg3", "image/jpeg"},
		{"/4", "gif4", "image/gif"},
		{"/5", "jpeg5", "image/jpeg"},
		{"/6", "jfif6", "application/octet-stream"},
		{"/7", "default", "image/jpeg"},
		{"/999", "default", "image/jpeg"},
		{"/1.png", "png1", "image/png"},
		{"/default.jpg", "default", "image/jpeg"},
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

func TestTraversalRejected(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "avatars")
	write(t, filepath.Join(dir, "default.jpg"), "default")
	write(t, filepath.Join(base, "secret"), "secret")
	e := newEcho(dir)

	for _, target := range []string{"/..", "/..%2Fsecret", "/%2E%2E%2Fsecret", "/..%5Csecret", "/a%2Fb"} {
		rec := get(e, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d %q, want 404", target, rec.Code, rec.Body.String())
		}
	}
}

func TestSymlinkEscapeFallsThrough(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "avatars")
	write(t, filepath.Join(dir, "default.jpg"), "default")
	write(t, filepath.Join(base, "secret"), "secret")
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(dir, "8.png")); err != nil {
		t.Skip(err)
	}
	rec := get(newEcho(dir), "/8")
	if rec.Body.String() != "default" {
		t.Fatalf("got %d %q, want default avatar", rec.Code, rec.Body.String())
	}
}

func TestNoDefault(t *testing.T) {
	dir := t.TempDir()
	if rec := get(newEcho(dir), "/1"); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	if rec := get(newEcho(dir), "/1"); rec.Code != http.StatusNotFound {
		t.Fatalf("got %d", rec.Code)
	}
}
