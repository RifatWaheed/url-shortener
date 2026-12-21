package main

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// clickStream is the Redis Stream that clicks are published to. The Python
// worker reads the same name, so changing it means changing both sides.
const clickStream = "clicks:stream"

// StreamStore is a ClickStore that appends clicks to a Redis Stream instead of
// inserting them into Postgres. A separate worker moves them to Postgres later.
type StreamStore struct {
	redisClient *redis.Client
}

func (s *StreamStore) RecordClick(ctx context.Context, c Click) error {
	err := s.redisClient.XAdd(ctx, &redis.XAddArgs{
		Stream: clickStream,
		Values: clickFields(c),
	}).Err()
	if err != nil {
		return fmt.Errorf("publish click: %w", err)
	}
	return nil
}

// clickFields turns a click into stream fields. Redis stores every value as
// text, so the format of each one is a contract with the Python worker (see
// week9-progress.md). It's separate from RecordClick so tests don't need Redis.
func clickFields(c Click) map[string]any {
	// String() on an unset address returns "invalid IP", which Postgres would
	// reject as an INET. An empty string means "unknown" instead.
	ip := ""
	if c.IPAddress.IsValid() {
		ip = c.IPAddress.String()
	}

	return map[string]any{
		"link_id":    c.LinkID,
		"clicked_at": c.ClickedAt.UTC().Format(time.RFC3339Nano),
		"referrer":   c.Referrer,
		"user_agent": c.UserAgent,
		"ip_address": ip,
	}
}
