package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRedisOptions(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		addr     string
		wantAddr string
		wantPass string
		wantTLS  bool
		wantErr  bool
	}{
		{name: "nothing set uses local default", wantAddr: "127.0.0.1:6379"},
		{name: "REDIS_ADDR", addr: "redis:6379", wantAddr: "redis:6379"},
		{name: "rediss URL turns on TLS", url: "rediss://default:s3cret@example.com:6379", wantAddr: "example.com:6379", wantPass: "s3cret", wantTLS: true},
		{name: "REDIS_URL beats REDIS_ADDR", url: "redis://example.com:6379", addr: "redis:6379", wantAddr: "example.com:6379"},
		{name: "bad URL", url: "rediss://default:s3cret@example.com:notaport", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("REDIS_URL", tt.url)
			t.Setenv("REDIS_ADDR", tt.addr)

			opts, err := redisOptions()
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				if strings.Contains(err.Error(), "s3cret") {
					t.Fatalf("error leaks the password: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if opts.Addr != tt.wantAddr || opts.Password != tt.wantPass || (opts.TLSConfig != nil) != tt.wantTLS {
				t.Errorf("got addr=%q password=%q tls=%v", opts.Addr, opts.Password, opts.TLSConfig != nil)
			}
		})
	}
}

func TestPingWithRetry(t *testing.T) {
	errDown := errors.New("database is asleep")

	tests := []struct {
		name      string
		failFirst int // how many pings fail before one succeeds
		wantCalls int
		wantErr   error
	}{
		{name: "works first time", failFirst: 0, wantCalls: 1},
		{name: "wakes up on the third attempt", failFirst: 2, wantCalls: 3},
		{name: "never wakes up", failFirst: 99, wantCalls: 5, wantErr: errDown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			ping := func(ctx context.Context) error {
				calls++
				if ctx.Err() != nil {
					t.Errorf("attempt %d started with a dead context: %v", calls, ctx.Err())
				}
				if calls <= tt.failFirst {
					return errDown
				}
				return nil
			}

			err := pingWithRetry(context.Background(), ping, 5, time.Millisecond)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tt.wantCalls)
			}
		})
	}
}

func TestPingWithRetryStopsOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	ping := func(context.Context) error {
		calls++
		cancel() // the shutdown signal arrives during the first attempt
		return errors.New("database is asleep")
	}

	// With an hour between attempts, this only returns quickly if the wait is interrupted.
	err := pingWithRetry(ctx, ping, 5, time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}
