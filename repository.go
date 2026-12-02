package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Link struct {
	Id        int64
	LongURL   string
	ExpiresAt *time.Time
}
type PostgresStore struct {
	db *pgxpool.Pool
}

const maxCodeAttempts = 5

var ErrCodeExhausted = errors.New("could not generate a unique short code")
var ErrLinkNotFound = errors.New("link not found")
var ErrLinkExpired = errors.New("link expired")

func (pgStore *PostgresStore) CreateLink(ctx context.Context, longURL string) (string, error) {
	for range maxCodeAttempts {
		shortCode := GenerateShortCode()

		_, err := pgStore.db.Exec(ctx,
			`INSERT INTO links (short_code, long_url) VALUES ($1, $2)`,
			shortCode, longURL)
		if err == nil {
			return shortCode, nil
		}

		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			continue
		}
		return "", err // real db failure
	}

	return "", ErrCodeExhausted
}

func (pgStore *PostgresStore) GetLink(ctx context.Context, shortCode string) (Link, error) {

	var link Link

	err := pgStore.db.QueryRow(ctx,
		`SELECT id, long_url, expires_at FROM links WHERE short_code = $1 `, shortCode).Scan(&link.Id, &link.LongURL, &link.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, ErrLinkNotFound
	}

	if err != nil {
		return Link{}, err
	}

	if link.ExpiresAt != nil && time.Now().After(*link.ExpiresAt) {
		return Link{}, ErrLinkExpired
	}

	return link, nil
}

func (pgStore *PostgresStore) RecordClick(ctx context.Context, click Click) error {
	_, err := pgStore.db.Exec(ctx,
		`INSERT INTO clicks (link_id, clicked_at, referrer, user_agent, ip_address)
		 VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5)`,
		click.LinkID, click.ClickedAt, click.Referrer, click.UserAgent, click.IPAddress,
	)
	if err != nil {
		return fmt.Errorf("insert click: %w", err)
	}
	return nil
}

// GetStats summarises one link's clicks. All three queries filter on link_id
// first, so they're served by the (link_id, clicked_at) index.
func (pgStore *PostgresStore) GetStats(ctx context.Context, linkID int64) (Stats, error) {
	// Empty slices, not nil: a link with no clicks must encode as [], not null.
	stats := Stats{
		ClicksPerDay: []DayCount{},
		TopReferrers: []ReferrerCount{},
	}

	// 1. Total clicks, all time (one row -> QueryRow).
	err := pgStore.db.QueryRow(ctx,
		`SELECT COUNT(*) FROM clicks WHERE link_id = $1`, linkID,
	).Scan(&stats.TotalClicks)
	if err != nil {
		return Stats{}, fmt.Errorf("count clicks: %w", err)
	}

	// 2. Clicks per day for the last 30 days. Days are cut at UTC midnight so the
	// answer doesn't depend on the connection's time zone.
	rows, err := pgStore.db.Query(ctx,
		`SELECT date_trunc('day', clicked_at, 'UTC') AS day, COUNT(*) AS clicks
		 FROM clicks
		 WHERE link_id = $1 AND clicked_at >= now() - interval '30 days'
		 GROUP BY day
		 ORDER BY day DESC`, linkID)
	if err != nil {
		return Stats{}, fmt.Errorf("clicks per day: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var d DayCount
		if err := rows.Scan(&d.Day, &d.Clicks); err != nil {
			return Stats{}, fmt.Errorf("scan day: %w", err)
		}
		stats.ClicksPerDay = append(stats.ClicksPerDay, d)
	}
	if err := rows.Err(); err != nil {
		return Stats{}, fmt.Errorf("clicks per day: %w", err)
	}
	rows.Close() // free the connection now; the deferred Close becomes a no-op

	// 3. Top 5 referrers, all time. NULL referrer = typed in / no Referer header.
	rows, err = pgStore.db.Query(ctx,
		`SELECT COALESCE(referrer, 'direct') AS referrer, COUNT(*) AS clicks
		 FROM clicks
		 WHERE link_id = $1
		 GROUP BY 1
		 ORDER BY clicks DESC
		 LIMIT 5`, linkID)
	if err != nil {
		return Stats{}, fmt.Errorf("top referrers: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var rc ReferrerCount
		if err := rows.Scan(&rc.Referrer, &rc.Clicks); err != nil {
			return Stats{}, fmt.Errorf("scan referrer: %w", err)
		}
		stats.TopReferrers = append(stats.TopReferrers, rc)
	}
	if err := rows.Err(); err != nil {
		return Stats{}, fmt.Errorf("top referrers: %w", err)
	}

	return stats, nil
}
