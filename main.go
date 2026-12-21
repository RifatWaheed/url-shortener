package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
)

// version is the git commit this binary was built from. CI sets it with
// -ldflags "-X main.version=<sha>"; plain `go run .` leaves it as "dev".
var version = "dev"

func main() {

	if err := run(); err != nil {
		slog.Error("server exited", "err", err)
		os.Exit(1)
	}

}

func run() error {

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := godotenv.Load(); err != nil {
		slog.Warn("unable to find env variables", "err", err)
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required (set it in .env or the environment)")
	}

	baseURL := strings.TrimRight(os.Getenv("BASE_URL"), "/")
	if baseURL == "" {
		return errors.New("BASE_URL is required (the public URL short links start with, e.g. https://sho.rt)")
	}

	addr := getEnv("ADDR", "127.0.0.1:8080")

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return fmt.Errorf("create connection pool: %w", err)
	}
	defer pool.Close()

	if err := pingWithRetry(ctx, pool.Ping, 5, 2*time.Second); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	slog.Info("connected to database")

	// ==============================================================================//

	redisOpts, err := redisOptions()
	if err != nil {
		return err
	}
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}

	slog.Info("connected to redis")

	// =============================================================================//

	pgStore := &PostgresStore{db: pool}
	var cachedStore CachedStore

	cachedStore.LinkStore = pgStore
	cachedStore.redisClient = rdb
	cachedStore.ttl = 24 * time.Hour
	cachedStore.linkNotFoundTTL = 60 * time.Second

	clickWriter := NewClickWriter(&StreamStore{redisClient: rdb}, 10000)

	// Header our own proxy writes the visitor's IP into (CF-Connecting-IP on Render).
	// Leave it empty when nothing sits in front of the app: clients could fake it.
	trustedIPHeader := os.Getenv("TRUSTED_IP_HEADER")

	// Per IP: bursts of up to 10, then 1 new token every 6 s (10 per minute sustained).
	limiter := NewRateLimiter(rdb, 10, 10.0/60, trustedIPHeader)

	srv := &Server{
		db:              &cachedStore,
		clicks:          clickWriter,
		stats:           pgStore,
		baseURL:         baseURL,
		limiter:         limiter,
		trustedIPHeader: trustedIPHeader,
	}

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	slog.Info("listening on", "addr", addr)

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		stop()
		slog.Info("shutdown signal received, draining requests")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	// Order matters: stop the HTTP server first so no handler can still be
	// sending to the click channel, then close the channel and drain it,
	// and only then (via the deferred pool.Close) close the database.
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		// Handlers may still be running, so closing the click channel now could
		// panic. Accept losing the buffered clicks rather than crashing.
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer drainCancel()

	if err := clickWriter.Close(drainCtx); err != nil {
		slog.Warn("click writer did not drain", "err", err)
	} else {
		slog.Info("click writer drained")
	}

	slog.Info("server stopped cleanly")

	return nil

}

// redisOptions prefers REDIS_URL (managed Redis: password + TLS in one string,
// e.g. rediss://default:<password>@<host>:6379) and falls back to a bare
// REDIS_ADDR (local Docker: no password, no TLS).
func redisOptions() (*redis.Options, error) {
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		return &redis.Options{Addr: getEnv("REDIS_ADDR", "127.0.0.1:6379")}, nil
	}

	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		// Don't wrap err: URL parse errors can quote the whole URL, and this
		// one contains a password that would end up in the logs.
		return nil, errors.New("REDIS_URL is not a valid redis:// or rediss:// URL")
	}
	return opts, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// pingWithRetry gives a dependency time to come up (Neon pauses idle databases
// and needs a moment to wake) instead of failing the whole startup on one try.
func pingWithRetry(ctx context.Context, ping func(context.Context) error, attempts int, wait time.Duration) error {
	var lastErr error

	for i := 1; i <= attempts; i++ {
		// A fresh timeout per attempt: a shared one would already be used up by attempt 2.
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		lastErr = ping(pingCtx)
		cancel() // not defer: that would only run when the function returns

		if lastErr == nil {
			return nil
		}
		slog.Warn("database not ready", "attempt", i, "of", attempts, "err", lastErr)

		if i == attempts {
			break // no point waiting after the last attempt
		}

		// Unlike time.Sleep, this stops waiting as soon as a shutdown signal arrives.
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return fmt.Errorf("gave up after %d attempts: %w", attempts, lastErr)
}
