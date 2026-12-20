package main

import (
	"context"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/RifatWaheed/url-shortener/luascripts"
	"github.com/redis/go-redis/v9"
)

type RateLimiter struct {
	redisClient     *redis.Client
	capacity        int
	rate            float64
	redisScript     *redis.Script
	trustedIPHeader string // see clientIP; empty = use RemoteAddr
}

func NewRateLimiter(redisClient *redis.Client, capacity int, rate float64, trustedIPHeader string) *RateLimiter {
	return &RateLimiter{
		redisClient:     redisClient,
		capacity:        capacity,
		rate:            rate,
		redisScript:     redis.NewScript(luascripts.TokenBucketScript),
		trustedIPHeader: trustedIPHeader,
	}
}

// Allow asks Redis whether the client identified by key may make one more request.
func (rl *RateLimiter) Allow(ctx context.Context, key string) (bool, error) {
	result, err := rl.redisScript.Run(ctx, rl.redisClient, []string{key}, rl.capacity, rl.rate).Int()
	if err != nil {
		return false, err
	}
	return result == 1, nil
}

// limit is the "doorman": it asks Allow before letting a request reach next.
func (rl *RateLimiter) limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Never let a slow Redis add seconds to a request.
		ctx, cancel := context.WithTimeout(r.Context(), 200*time.Millisecond)
		defer cancel()

		key := "rl:" + clientIP(r, rl.trustedIPHeader).String()
		allowed, err := rl.Allow(ctx, key)
		if err != nil {
			// Fail open: a broken limiter must not take the whole API down.
			slog.Warn("rate limiter unavailable, allowing request", "err", err)
			next(w, r)
			return
		}

		if !allowed {
			// Worst case for one token to drip back in is 1/rate seconds.
			retryAfter := int(math.Ceil(1 / rl.rate))
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeJSON(w, http.StatusTooManyRequests, errorResponse{
				Error: errorBody{Code: "rate_limited", Message: "too many requests, please slow down"},
			})
			return
		}

		next(w, r)
	}
}
