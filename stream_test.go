package main

import (
	"maps"
	"net/netip"
	"testing"
	"time"
)

// Breaks the build if StreamStore ever stops being a ClickStore.
var _ ClickStore = (*StreamStore)(nil)

func TestClickFields(t *testing.T) {
	// 14:30 in Dhaka (UTC+6) must be published as 08:30 UTC.
	dhaka := time.FixedZone("UTC+6", 6*60*60)
	clickedAt := time.Date(2026, 12, 21, 14, 30, 0, 123456789, dhaka)
	const wantTime = "2026-12-21T08:30:00.123456789Z"

	tests := []struct {
		name  string
		click Click
		want  map[string]any
	}{
		{
			name: "all fields set",
			click: Click{
				LinkID:    42,
				ClickedAt: clickedAt,
				Referrer:  "https://news.example/",
				UserAgent: "test-agent/1.0",
				IPAddress: netip.MustParseAddr("203.0.113.7"),
			},
			want: map[string]any{
				"link_id":    int64(42),
				"clicked_at": wantTime,
				"referrer":   "https://news.example/",
				"user_agent": "test-agent/1.0",
				"ip_address": "203.0.113.7",
			},
		},
		{
			name:  "unknown IP and no headers become empty strings",
			click: Click{LinkID: 42, ClickedAt: clickedAt},
			want: map[string]any{
				"link_id":    int64(42),
				"clicked_at": wantTime,
				"referrer":   "",
				"user_agent": "",
				"ip_address": "",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := clickFields(tc.click)
			if !maps.Equal(got, tc.want) {
				t.Errorf("clickFields() =\n  %v\nwant\n  %v", got, tc.want)
			}
		})
	}
}
