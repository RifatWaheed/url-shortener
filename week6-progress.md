# Week 6 Progress — Analytics + rate limiting

**Where I stopped (2026-12-02):** **Week 6 is DONE (S1–S4).** Every redirect records a click asynchronously, `POST /shorten` is protected by a per-IP token bucket in Redis, and `GET /stats/{code}` returns total clicks, clicks per day (30 days, UTC) and top 5 referrers. `go build`, `go vet` and `go test ./...` pass. The rate limiter and `/stats` were **not tested live** against Docker (skipped to keep moving). **Next is Week 7: CI/CD + cloud deploy** (see "Continue here").

---

## Done so far

### S1: click-event model

| What | Where | Result |
|---|---|---|
| `clicks` table: `link_id` FK (`ON DELETE CASCADE`), `clicked_at TIMESTAMPTZ`, `referrer`, `user_agent`, `ip_address INET` | `migrations/000003` | |
| Composite index `(link_id, clicked_at)` replaces the `link_id` index; `country` column dropped (geo cut from the plan) | `migrations/000005` | Applied with `migrate up` |
| `Click` struct + `ClickStore` interface | `clicks.go` | |
| `PostgresStore.RecordClick`: parameterized insert, `NULLIF($n, '')` turns empty strings into NULL | `repository.go` | |
| `clientIP`: strips the port, parses with `netip`, `Unmap()`s IPv4-mapped IPv6 | `handlers.go` | Stores `127.0.0.1`, not `::ffff:127.0.0.1` |

### S2: async writes

| What | Where | Result |
|---|---|---|
| `ClickWriter`: buffered `chan Click` + one background goroutine + `sync.WaitGroup` | `clicks.go` | Implements `ClickStore`, so the handler didn't change (decorator) |
| `RecordClick`: non-blocking send (`select` + `default`); drops and logs when full | `clicks.go` | The redirect never waits on Postgres |
| `run`: `for range` over the channel, a fresh 5 s context per insert, `cancel()` called directly (no `defer` in a loop) | `clicks.go` | |
| `Close(ctx)`: `close(ch)` → drain → `wg.Wait()` bounded by `ctx` via a `done` channel | `clicks.go` | |
| Shutdown order: `httpSrv.Shutdown` → `clickWriter.Close` (5 s) → deferred `pool.Close` | `main.go` | |
| Wired with a buffer of 10,000 | `main.go` | |
| `fakeClickStore` in tests; the redirect test asserts exactly 1 click | `handlers_test.go` | Fixed a nil-interface panic → 500 |
| Redis published on `127.0.0.1:6379` so `go run .` can reach it | `docker-compose.yml` | |

**Verified by hand:** 5 curls with `Referer: https://google.com` → 5 rows in pgAdmin with the right referrer, `curl/8.13.0` and `127.0.0.1`.

**Bugs found (in `interview-qa.md` §20):** #7 nil `clicks` in the test server → panic → recovered 500; #8 tested the old Docker `api` container instead of `go run .`.

**Running locally now needs:** `docker compose stop api` (frees port 8080) and `docker compose up -d redis`, then `go run .`.

### S3: rate limiting (token bucket)

| What | Where | Result |
|---|---|---|
| Fixed window vs sliding window vs token bucket, distributed state, fail open/closed | `week6-notes.md` | |
| Token-bucket Lua script: read cup (`HMGET`) → new cup = full → lazy refill capped at capacity → take 1 token → `HSET` + `EXPIRE ceil(capacity/rate)` → return 1/0. Uses `redis.call('TIME')` so all replicas share one clock | `luascripts/luascript.go` (written by me) | Atomic: no read-modify-write race between replicas |
| `RateLimiter` struct, `NewRateLimiter` (builds the `redis.Script` once), `Allow(ctx, key)` via `Script.Run` (EVALSHA, falls back to EVAL) | `ratelimit.go` | |
| `limit` middleware: key `rl:<ip>`, 200 ms timeout on the Redis call, **fail open** on error, 429 + `Retry-After` + JSON error when empty | `ratelimit.go` | |
| Only `POST /shorten` is wrapped; a nil `limiter` means no wrapping, so existing tests didn't change | `server.go` | |
| Capacity 10, rate `10.0/60` (burst of 10, then 10/min sustained) | `main.go` | |

### S4: `GET /stats/{code}`

| What | Where | Result |
|---|---|---|
| Three queries written and run in pgAdmin first: total (`COUNT(*)`), per day (`date_trunc` + `GROUP BY`), top referrers (`COALESCE(referrer, 'direct')` + `LIMIT 5`) | pgAdmin | 5 clicks on 2026-11-15 |
| `DayCount`, `ReferrerCount`, `Stats` response types + `StatsStore` interface | `stats.go` | |
| `PostgresStore.GetStats`: `QueryRow` for the total, `Query` + `rows.Next()` loop for the lists, `rows.Err()` checked, empty slices so JSON is `[]` not `null` | `repository.go` | |
| Per-day uses `date_trunc('day', clicked_at, 'UTC')` and the last 30 days | `repository.go` | Days don't shift with the session time zone (pgAdmin showed `+06`) |
| `statsHandler`: validate code → `GetLink` (through the cache) → `GetStats(link.Id)` → 200 | `handlers.go` | Unknown/malformed → 404, expired → 410 |
| Route `GET /stats/{code}`; `Server.stats` wired to `pgStore` | `server.go`, `main.go` | |
| `fakeStatsStore` + 4 table cases (malformed, unknown, store error, success incl. correct link id) | `handlers_test.go` | Pass |

**Bugs caught while writing the Lua (by tracing numbers):** shadowing with `local` inside an `if`, using `t` (the TIME table) instead of `last`, `*` before `-` precedence, `(tokens + elapsed) * rate` multiplying the old tokens too, and `token` vs `tokens` (would create a global and Redis rejects the script).

---

## Decisions

- **Drop when full, not block.** Redirect latency beats click completeness. Dropping is logged; it becomes a metric in Week 10.
- **At-most-once delivery.** A crash loses the in-memory buffer. Accepted for now; Week 9 moves to Redis Streams.
- **`ClickedAt` set in the handler**, so the async delay doesn't skew timestamps.
- **If `Shutdown` times out, skip `Close`.** Losing the buffer beats a send-on-closed-channel panic.
- **Token bucket in Redis + Lua**, not a Go map (replicas share one limit) and not `HGET`/`HSET` from Go (race).
- **Fail open** when Redis errors or takes > 200 ms: the limiter protects the API, it must not take it down.
- **Limit only `POST /shorten`.** Redirects are the product and are cache-served; `/health` must never get a 429.
- **`Retry-After = ceil(1/rate)`**, the worst-case wait for one token. Simple, slightly pessimistic.

---

- **Stats run live `GROUP BY` queries on `clicks`.** Fine at this scale thanks to the `(link_id, clicked_at)` index; Week 9's worker will pre-aggregate into an analytics store instead.
- **Expired links return 410 on `/stats` too**, because the handler reuses `GetLink`. Acceptable until auth exists (Week 10), when the owner should still see stats for their expired links.

---

## Continue here: Week 7 (CI/CD + cloud deploy)

S1: one GitHub Actions pipeline (test → lint → build → Docker image → push to GHCR). Claude writes the workflow; I learn to explain every step.
