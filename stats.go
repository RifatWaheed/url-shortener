package main

import (
	"context"
	"time"
)

// DayCount is one row of query 2: clicks per day.
type DayCount struct {
	Day    time.Time `json:"day"`
	Clicks int64     `json:"clicks"`
}

// ReferrerCount is one row of query 3: top referrers.
type ReferrerCount struct {
	Referrer string `json:"referrer"`
	Clicks   int64  `json:"clicks"`
}

// Stats is the body of GET /stats/{code}.
type Stats struct {
	ShortCode    string          `json:"shortCode"`
	TotalClicks  int64           `json:"totalClicks"`
	ClicksPerDay []DayCount      `json:"clicksPerDay"`
	TopReferrers []ReferrerCount `json:"topReferrers"`
}

// StatsStore reads click analytics. *PostgresStore will implement it.
type StatsStore interface {
	GetStats(ctx context.Context, linkID int64) (Stats, error)
}
