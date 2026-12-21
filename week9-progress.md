# Week 9 Progress: Redis Streams + Python worker

**Status (2026-12-21): S1 in progress. Clicks reach the Redis Stream with 5 of 6 fields; `event_id` and three safety limits are left.** Work on the branch `week9-streams`, not `main`: every push to `main` deploys, and once clicks go to the stream, live `/stats` stops counting until the worker exists. Merge after S2.

```
redirect -> ClickWriter (channel) -> XADD clicks:stream -> Python worker -> Postgres -> /stats
```

---

## Checked before building

| Question | Answer | Consequence |
|---|---|---|
| Upstash command budget | 500k/month. Billed per command. Its billing page doesn't say how blocking reads are counted; I assume one command per call | An idle worker using `BLOCK 5000` makes about 518k calls in 30 days, over the limit before any real traffic. `BLOCK 30000` makes about 86k |
| Free hosting for a worker on Render | None. Only web services, Postgres and Key Value have free instances. Free web services sleep after 15 min without inbound traffic | An always-on worker isn't possible for $0 there |
| Streams on Upstash | `XADD`, `XGROUP`, `XREADGROUP`, `XACK`, `XAUTOCLAIM`, `XPENDING` are listed. `MAXLEN ~` and `BLOCK` weren't confirmed | Try both against Upstash before merging |

Sources: [Upstash billing](https://upstash.com/docs/redis/overall/billing.md), [Upstash streams](https://upstash.com/docs/redis/commands/streams/overview), [Render free](https://render.com/docs/free).

## Decisions

- **Worker hosting: a scheduled GitHub Actions job** that drains the stream and exits. Locally in Compose, the same worker runs all the time. The stream holds clicks between runs, so live `/stats` lags by the schedule interval. GitHub can delay scheduled runs, and disables them in public repos after 60 days without activity.
- **Keep `ClickWriter`; change only what it writes to.** The redirect still never waits for analytics. A Postgres outage no longer costs clicks. A crash still loses the clicks in the channel, but that should now be few, because `XADD` is quick. Calling `XADD` inside the handler would close that gap, but a slow Redis would then slow redirects further.
- **Cap the stream at about 100,000 entries** (`MAXLEN ~`). Redis is limited to 250 MB on the free plan and also holds the cache and the rate limiter. The cost: if the worker is down long enough, the oldest unread clicks are trimmed.
- **Every event carries an `event_id` created by the producer.** go-redis retries failed commands, so one click can be added twice under two different stream IDs. S3 uses `event_id` to remove duplicates.

## Event contract (Go writes it, Python reads it)

Stream `clicks:stream`. Every value is a string, because stream fields have no types.

| Field | Format |
|---|---|
| `event_id` | random unique string |
| `link_id` | decimal integer |
| `clicked_at` | RFC 3339 with nanoseconds, UTC |
| `referrer` | string, `""` = none |
| `user_agent` | string, `""` = none |
| `ip_address` | string, `""` = unknown |

---

## S1: publish clicks to the stream (IN PROGRESS)

**What changed:** the click writer used to insert into Postgres. Now it adds each click to a Redis Stream, and a Python worker (S2) will move clicks to Postgres.

| What | Where |
|---|---|
| `StreamStore`: a `ClickStore` that writes to Redis with `XADD` | `stream.go:17`, `RecordClick` at `stream.go:21` |
| `clickFields`: turns a `Click` into the stream fields. Unknown IP -> `""`, time -> UTC | `stream.go:35` |
| Swap: `NewClickWriter(&StreamStore{redisClient: rdb}, 10000)` | `main.go:94` |
| Table-driven test, no Redis needed | `stream_test.go` |

I wrote the struct, the first `RecordClick` and the swap. Claude wrote `clickFields`, the error wrapping and the test, at my request.

**Checked against local Redis (2026-12-21):** redirects return 302 and the entries show all 5 fields. `/stats` stays at 0 for these clicks, as expected until S2. Not tried on Upstash yet.

**Good to know:**
- `PostgresStore.RecordClick` (`repository.go:71`) is no longer called by the app. Decide in S2 whether to delete it.
- The fields arrive in a different order each time, because Go maps have no order. Python must read them by name.
- The first two test entries in the local stream have only `link_id`. Delete the stream before starting the worker: `docker compose exec redis redis-cli DEL clicks:stream`.

### Which store does what

An interface is a job description; a struct does the job. "Store" is Go's usual word for a .NET repository.

| Struct | `LinkStore` | `ClickStore` | `StatsStore` |
|---|---|---|---|
| `PostgresStore` | yes | yes (no longer used) | yes |
| `CachedStore` | yes (Redis, then Postgres) | - | - |
| `StreamStore` | - | **yes, in use** | - |

---

## Continue here

**Finish S1**, one at a time, all in `stream.go` unless noted:
1. `event_id`: a random unique string per click (`rand.Text` from `crypto/rand`). Add it in `RecordClick`, so `clickFields` stays predictable for the test.
2. Cap the stream: `MaxLen: 100_000` and `Approx: true` in `XAddArgs`.
3. Cut `referrer` and `user_agent` to a maximum length, with a test case. Clients control these headers and they now take up Redis memory.
4. `ContextTimeoutEnabled = true` on `redisOpts`, after `main.go:74`. Without it go-redis ignores the 5 s limit at `clicks.go:43`.

**Then:**
- **S2:** Python consumer with a consumer group, writing to Postgres; Compose service.
- **S3:** idempotency, retry, dead-letter stream; scheduled worker for the live site.
- When Week 9 is done: add the queue questions to `interview-qa.md`, and correct §23 there (it says the stream replaces the channel; in fact the channel stays in front of it).
- DSA still open: 2 hashmap problems (Week 7), 2 graph problems (Week 9).
