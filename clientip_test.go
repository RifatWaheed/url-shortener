package main

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	const (
		proxyAddr = "10.0.0.5:4321" // who opened the connection (RemoteAddr)
		proxyIP   = "10.0.0.5"
		header    = "CF-Connecting-IP"
	)

	tests := []struct {
		name          string
		trustedHeader string // what the app is configured to trust
		headerValue   string // what the request carries in CF-Connecting-IP
		want          string
	}{
		{name: "trusted header is used", trustedHeader: header, headerValue: "203.0.113.7", want: "203.0.113.7"},
		{name: "trusted header missing falls back to RemoteAddr", trustedHeader: header, want: proxyIP},
		{name: "garbage in trusted header falls back to RemoteAddr", trustedHeader: header, headerValue: "garbage", want: proxyIP},
		{name: "IPv4-mapped IPv6 is unmapped", trustedHeader: header, headerValue: "::ffff:203.0.113.7", want: "203.0.113.7"},
		// The attack: nothing is trusted, so a client-sent header must be ignored.
		{name: "faked header is ignored when none is trusted", headerValue: "203.0.113.7", want: proxyIP},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/abc", nil)
			r.RemoteAddr = proxyAddr
			if tt.headerValue != "" {
				r.Header.Set(header, tt.headerValue)
			}

			got := clientIP(r, tt.trustedHeader).String()
			if got != tt.want {
				t.Errorf("clientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}
