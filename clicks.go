package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

type Click struct {
	LinkID    int64
	ClickedAt time.Time
	Referrer  string
	UserAgent string
	IPAddress netip.Addr // zero value (invalid) is stored as NULL by pgx
}

type ClickStore interface {
	RecordClick(ctx context.Context, c Click) error
}

type ClickWriter struct {
	clicks     chan Click
	clickStore ClickStore
	wg         sync.WaitGroup
}

func NewClickWriter(clickStore ClickStore, buffSize int) *ClickWriter {
	w := &ClickWriter{
		clicks:     make(chan Click, buffSize),
		clickStore: clickStore,
	}
	w.wg.Add(1)
	go w.run()
	return w
}

func (cw *ClickWriter) run() {
	defer cw.wg.Done()
	for c := range cw.clicks {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := cw.clickStore.RecordClick(ctx, c) // deliver the letter
		cancel()                                 // stop the clock — we're done with it
		if err != nil {
			slog.Warn("record click failed", "err", err, "linkID", c.LinkID)
		}
	}

}

func (cw *ClickWriter) RecordClick(ctx context.Context, c Click) error {
	select {
	case cw.clicks <- c:
		return nil
	default:
		slog.Warn("click buffer full, dropping click", "linkID", c.LinkID)
		return nil
	}
}

// Close stops accepting clicks and waits for the buffered ones to be written.
// Call it only after the HTTP server has shut down: a RecordClick after
// close(cw.clicks) would panic with "send on closed channel".
func (cw *ClickWriter) Close(ctx context.Context) error {
	// 1. Close the box. run's `for range` keeps delivering what's inside,
	//    then exits and calls wg.Done().
	close(cw.clicks)

	// 2. Wait for the postman, but not forever. wg.Wait() can't be cancelled,
	//    so run it in a goroutine that signals by closing `done`.
	done := make(chan struct{})
	go func() {
		cw.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil // every buffered click was written
	case <-ctx.Done():
		return fmt.Errorf("drain clicks: %w (%d still buffered)", ctx.Err(), len(cw.clicks))
	}
}
