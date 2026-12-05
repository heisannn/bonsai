package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
)

func TestHealthz(t *testing.T) {
	e := New(slog.New(slog.DiscardHandler), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestHealthzUnhealthy(t *testing.T) {
	e := New(slog.New(slog.DiscardHandler), func(context.Context) error { return errors.New("down") })
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "unhealthy" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestRecoverFromPanic(t *testing.T) {
	e := New(slog.New(slog.DiscardHandler), nil)
	e.GET("/boom", func(*echo.Context) error { panic("boom") })
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestNewLoggerFormatsAndLevel(t *testing.T) {
	var jsonBuf bytes.Buffer
	jl := NewLogger(&jsonBuf, slog.LevelWarn, "json", "osu")
	jl.Info("filtered")
	jl.Warn("shown", "k", "v")
	var rec map[string]any
	if err := json.Unmarshal(jsonBuf.Bytes(), &rec); err != nil {
		t.Fatalf("json unmarshal %q: %v", jsonBuf.String(), err)
	}
	if rec["msg"] != "shown" || rec["service"] != "osu" || rec["k"] != "v" {
		t.Fatalf("unexpected json log: %#v", rec)
	}

	var textBuf bytes.Buffer
	tl := NewLogger(&textBuf, slog.LevelDebug, "text", "bancho")
	tl.Debug("hello")
	if !strings.Contains(textBuf.String(), "level=DEBUG") || !strings.Contains(textBuf.String(), "service=bancho") {
		t.Fatalf("unexpected text log: %q", textBuf.String())
	}
}

func TestRunServesUntilCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	logger := slog.New(slog.DiscardHandler)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Run(ctx, addr, New(logger, nil), logger) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("healthz status %d", resp.StatusCode)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never came up: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(ShutdownTimeout + time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
