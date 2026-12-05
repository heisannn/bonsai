package beatmaps

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/heisannn/bonsai/internal/httpserver"
)

func TestRedirects(t *testing.T) {
	e := httpserver.New(slog.New(slog.DiscardHandler), nil)
	Register(e, New("https://b.example.com/"))

	cases := []struct{ target, want string }{
		{"/thumb/39804l.jpg", "https://b.example.com/thumb/39804l.jpg"},
		{"/thumb/39804.jpg?x=1", "https://b.example.com/thumb/39804.jpg"},
		{"/preview/39804.mp3", "https://b.example.com/preview/39804.mp3"},
		{"/anything", "https://b.example.com/anything"},
		{"/a/b/c.osz?q=2", "https://b.example.com/a/b/c.osz"},
		{"/", "https://b.example.com/"},
		{"/sp%61ce%20x", "https://b.example.com/space%20x"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if rec.Code != http.StatusMovedPermanently {
			t.Errorf("%s: status %d", tc.target, rec.Code)
		}
		if got := rec.Header().Get("Location"); got != tc.want {
			t.Errorf("%s: Location %q, want %q", tc.target, got, tc.want)
		}
		if rec.Body.Len() != 0 {
			t.Errorf("%s: body %q", tc.target, rec.Body.String())
		}
		if _, err := strconv.ParseFloat(rec.Header().Get("process-time"), 64); err != nil {
			t.Errorf("%s: process-time %q", tc.target, rec.Header().Get("process-time"))
		}
	}
}

func TestPostNotAllowed(t *testing.T) {
	e := httpserver.New(slog.New(slog.DiscardHandler), nil)
	Register(e, New("https://b.ppy.sh"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/thumb/1.jpg", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", rec.Code)
	}
}
