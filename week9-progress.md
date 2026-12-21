# Week 9 Progress: Redis Streams + Python worker

**Status (2026-12-21): S1 designed, not built yet.** Work on the branch `week9-streams`, not `main`: every push to `main` deploys, and once clicks go to the stream, live `/stats` stops counting until the worker exists. Merge after S2.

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

## Continue here

1. **S1:** Redis stream producer in Go + unit test.
2. **S2:** Python consumer with a consumer group, writing to Postgres; Compose service.
3. **S3:** idempotency, retry, dead-letter stream; scheduled worker for the live site.
4. DSA still open: 2 hashmap problems (Week 7), 2 graph problems (Week 9).
