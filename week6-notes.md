# Week 6 Notes — Analytics + rate limiting

(S1/S2 click-tracking Q&A lives in `interview-qa.md` §23.)

---

## S3. Rate limiting algorithms

**Q: What problem does a rate limiter solve?**
Ans: It caps how many requests one client (an IP, user, or API key) can make in a time span. It protects the service from abuse (a script hammering `POST /shorten` to fill the DB), from accidental overload (a buggy client in a retry loop), and it keeps one noisy client from hurting everyone else. When the limit is hit the server answers **429 Too Many Requests**, ideally with a `Retry-After` header.

### The three algorithms

**1. Fixed window counter**
Cut time into fixed buckets (e.g. each wall-clock minute). Keep one counter per client per window: `INCR rl:{ip}:{minute}` with `EXPIRE 60`. If the counter is over the limit, reject.
- ✅ Dead simple: one `INCR` and one `EXPIRE`, tiny memory.
- ❌ **Boundary burst:** with a limit of 100/min, a client can send 100 at 12:00:59 and 100 more at 12:01:00, which is 200 requests in 2 seconds. The window edges are arbitrary.

**2. Sliding window**
Two flavours:
- **Sliding log:** store a timestamp for every request (a Redis sorted set). On each request, drop entries older than `now - window`, count what's left. Exact, but memory grows with the limit (100/min = up to 100 entries per client).
- **Sliding window counter:** keep the current and previous fixed-window counts and weight the previous one by how much of it still overlaps: `estimate = curr + prev × (1 - elapsed/window)`. Almost exact, O(1) memory. Cloudflare uses this approach.
- ✅ Fixes the boundary burst.
- ❌ Log is memory-heavy; counter is an approximation (good enough in practice).

**3. Token bucket** ← what Snip uses
Each client has a bucket holding up to `capacity` tokens. Tokens refill at a steady `rate` per second. Each request takes one token; no token → 429.
- You **don't** need a timer refilling every bucket. Store just two numbers, `tokens` and `last_refill`, and refill *lazily* when a request arrives:
  `tokens = min(capacity, tokens + (now - last_refill) × rate)`.
- ✅ Two separate knobs: **capacity = allowed burst**, **rate = sustained throughput**. Real users are bursty (open a page → 5 requests at once), and the bucket allows that while still capping the long-run average.
- ✅ O(1) memory per client. Used by AWS API Gateway and Stripe.
- ❌ Slightly more logic than a counter, and the read-modify-write has to be atomic (see below).

(Leaky bucket is a close cousin: requests drain at a fixed rate from a queue, which *smooths* output instead of allowing bursts. Useful for shaping traffic to a downstream, less so for an API limit.)

**⭐ Q: Why token bucket for Snip?**
Ans: Burst tolerance with a hard average, O(1) state per IP (two fields in a Redis hash), and a TTL cleans up idle clients. The fixed window's boundary burst is exactly the abuse pattern we want to stop on `POST /shorten`.

### Distributed state

**⭐ Q: Why keep the bucket in Redis instead of a Go map?**
Ans: The API is meant to be stateless and run as several replicas behind a load balancer (Week 7). With an in-memory map each replica has its own bucket, so N replicas = N× the limit, and a restart resets everyone. Redis is shared by all replicas, so the limit is global. It's also already in the stack.

**⭐ Q: Why a Lua script and not `HGET` then `HSET` from Go?**
Ans: Read-modify-write race. Two requests from the same IP hit two replicas at the same moment; both read `tokens=1`, both decide "allowed", both write `tokens=0`. Two requests got through on one token. Redis runs a Lua script **atomically** (single-threaded, nothing else runs in between), so read → refill → take → write is one indivisible step. It's also one network round trip instead of two.
Follow-up: *Alternatives?* `MULTI/EXEC` with `WATCH` (optimistic locking, retries on conflict), but Lua is simpler and faster.

**Q: Whose clock do you use for `now`?**
Ans: Several replicas with slightly different clocks would refill the same bucket inconsistently. Options: pass the app's time in (simple, fine if hosts run NTP), or call `redis.call('TIME')` inside the script so there is one clock. Tradeoff noted; either is defensible.

**⭐ Q: Redis is down. Do you allow or reject requests?**
Ans: **Fail open** for Snip: log the error and let the request through. A rate limiter is a protection layer; taking the whole site down because the limiter's store is down is worse than briefly having no limit. A bank's login endpoint might choose **fail closed** instead. Say which and why.

**Q: What key do you limit on, and what are the traps?**
Ans: Per IP for anonymous traffic (per user / API key after Week 10 auth). Traps: behind a load balancer `RemoteAddr` is the LB's IP, so everyone shares one bucket. Then you read `X-Forwarded-For`, but **only trust it from your own proxy**, since clients can set it to anything and dodge the limit. Many users behind one NAT (an office) share an IP, which is why limits are generous and per-user limits come later.

**Q: Which routes do you limit?**
Ans: Write paths (`POST /shorten`) tightly, since they cost DB rows. Redirects loosely or not at all, since they're the product and are cache-served. `/health` never, or the orchestrator's health checks start getting 429s.
