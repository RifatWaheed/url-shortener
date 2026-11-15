# Week 6 Progress — Analytics + rate limiting

**Where I stopped (2026-11-15):** **S1 and S2 are DONE.** Every redirect records a click (timestamp, referrer, user agent, IP), and the write is now async: the handler drops the click into a buffered channel and a background goroutine inserts it. Shutdown drains the buffer. `go test ./...` passes. **Next is S3: rate limiting** (see "Continue here").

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

---

## Decisions

- **Drop when full, not block.** Redirect latency beats click completeness. Dropping is logged; it becomes a metric in Week 10.
- **At-most-once delivery.** A crash loses the in-memory buffer. Accepted for now; Week 9 moves to Redis Streams.
- **`ClickedAt` set in the handler**, so the async delay doesn't skew timestamps.
- **If `Shutdown` times out, skip `Close`.** Losing the buffer beats a send-on-closed-channel panic.

---

## Continue here: S3 (rate limiting)

Fixed window vs sliding window vs token bucket go in the notes, then implement a **token bucket in Redis, per IP, as middleware**. After that, S4: `/stats/:code`.
