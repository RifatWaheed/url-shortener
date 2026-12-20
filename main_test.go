package main

import (
	"strings"
	"testing"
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
