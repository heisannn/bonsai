package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func openTest(t *testing.T) (*Redis, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	r, err := Open(t.Context(), "redis://"+mr.Addr()+"/0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Shutdown)
	return r, mr
}

func TestOpenInvalid(t *testing.T) {
	if _, err := Open(t.Context(), "not-a-url"); err == nil {
		t.Fatal("invalid URL accepted")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := Open(ctx, "redis://127.0.0.1:1/0"); err == nil {
		t.Fatal("unreachable server accepted")
	}
}

func TestRedisGetSet(t *testing.T) {
	r, mr := openTest(t)
	ctx := t.Context()

	if v, ok, err := r.Get(ctx, "k"); err != nil || ok || v != nil {
		t.Fatalf("miss = %q, %v, %v", v, ok, err)
	}
	if err := r.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := r.Get(ctx, "k"); err != nil || !ok || string(v) != "v" {
		t.Fatalf("hit = %q, %v, %v", v, ok, err)
	}
	if ttl := mr.TTL("k"); ttl != time.Minute {
		t.Fatalf("ttl = %v", ttl)
	}
	mr.FastForward(time.Minute)
	if _, ok, err := r.Get(ctx, "k"); err != nil || ok {
		t.Fatalf("expired key: ok=%v err=%v", ok, err)
	}
}

func TestRedisHealthAndShutdown(t *testing.T) {
	r, mr := openTest(t)
	ctx := t.Context()
	if err := r.HealthCheck(ctx); err != nil {
		t.Fatal(err)
	}
	mr.SetError("down")
	if err := r.HealthCheck(ctx); err == nil {
		t.Fatal("health check ignored server error")
	}
	if _, _, err := r.Get(ctx, "k"); err == nil {
		t.Fatal("Get ignored server error")
	}
	mr.SetError("")
	r.Shutdown()
	if err := r.HealthCheck(ctx); err == nil {
		t.Fatal("closed client still healthy")
	}
}

func TestRedisDisabled(t *testing.T) {
	r := &Redis{}
	ctx := t.Context()
	if err := r.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := r.Get(ctx, "k"); err != nil || ok || v != nil {
		t.Fatalf("disabled get = %q, %v, %v", v, ok, err)
	}
	if err := r.HealthCheck(ctx); err != nil {
		t.Fatal(err)
	}
	r.Shutdown()
}
