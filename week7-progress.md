# Week 7 Progress — CI/CD + cloud deploy

**Where I stopped (2026-12-02):** S1 workflow pushed. **Run #1 failed on lint** (as designed: `docker` was skipped): errcheck flagged an unchecked `w.Write` in `middleware_test.go:27`, fixed with an explicit `_, _ =`. `test` (incl. `-race`) passed on the first run. **Run #2 (commit `6389706`): all green.** test 14 s ∥ lint 39 s → docker 1 m 29 s (image build 1 m 8 s, 0% cached on the first build); total 2 m 14 s. Image pushed to GHCR as `sha-<commit>` + `latest`. **S1 DONE.** **S2 (deploy): host decided (Render + Neon + Upstash, $0, no card), nothing created yet.** **2026-12-20:** `REDIS_URL` support written (uncommitted). Resume at "Continue here" at the bottom.

Run #1 also warned that `actions/checkout@v4`, `setup-go@v5` and `golangci-lint-action@v8` target the deprecated Node.js 20 runtime. It's a warning, not a failure; bump those versions in a later pass.

---

## S1: GitHub Actions pipeline

| What | Where |
|---|---|
| Triggers: push to `main` + pull requests into `main` | `ci.yml` `on:` |
| `concurrency` cancels an older run when a newer push lands on the same branch | `ci.yml` |
| `permissions: contents: read` by default; only the `docker` job gets `packages: write` | `ci.yml` |
| `test` job: `setup-go` reads the version from `go.mod`, module cache, `go vet`, `go test -race -count=1` | `ci.yml` |
| `lint` job: golangci-lint (errcheck, govet, ineffassign, staticcheck, unused), runs in parallel with `test` | `ci.yml`, `.golangci.yml` |
| `docker` job: `needs: [test, lint]`; Buildx; logs in to GHCR with the per-run `GITHUB_TOKEN`; tags `sha-<commit>` + `latest` (main only); pushes only on `push`, PRs just build; layer cache in GitHub Actions cache | `ci.yml` |

## Decisions

- **One workflow, three jobs**, not three workflows: `needs:` expresses the order, and the run page shows the whole pipeline.
- **Tag by commit SHA** (immutable) plus `latest` (convenience). Deploys and rollbacks use the SHA tag.
- **PRs build the image but don't push it**: catches a broken Dockerfile before merge without filling the registry with PR images.
- **`golangci-lint version: latest`** instead of a pinned version, because the linter must be built with a Go version ≥ the project's (1.26). Tradeoff: a new linter release can start failing CI on unchanged code; pin it once it's green.

---

## S2: deploy — decisions made (2026-12-02), nothing deployed yet

### Hosting choice: three free services, $0, no credit card

**Hard constraint (mine):** no monthly charge and no card on file. With no card, nothing can be billed; the worst case is a free limit runs out and the app stops until next month.

| Part | Service | Card | Catch |
|---|---|---|---|
| Go API (Docker image) | **Render** — free web service | No | Sleeps after ~15 min idle; first request after that takes ~30–60 s (cold start) |
| Postgres | **Neon** — free plan | No | 0.5 GB storage; compute pauses when idle, wakes in ~1 s |
| Redis | **Upstash** — free plan | No | Monthly command limit (far above demo traffic) |

All three in the **same region** (US East N. Virginia or Europe Frankfurt) to keep API↔DB latency low.

**Rejected, and why:**
- **Fly.io:** card required even on Free. API machine $2.19 + Developer Postgres $4 (pauses after 15 min) + Redis as a self-run machine ~$2.19 ≈ $8.40/mo, minus $5 free credit ≈ **$3.40/mo**. Its partner Redis isn't available on Free.
- **Railway:** $5 trial credit for 30 days (no card), then $1/mo free credit, which doesn't cover 3 services (app sleeps), or Hobby at **$5/mo**.

Free tiers change often: check each signup page, and stop if one asks for a card.

### Interview line
"API on Render, Postgres on Neon, Redis on Upstash: managed services in one region. Free tier means cold starts, which I'd fix in production by paying for an always-on instance; the architecture doesn't change."

### Code changes
1. **Done (2026-12-20): `REDIS_URL` support**: `redisOptions()` in `main.go`, tested in `main_test.go`. `REDIS_URL` wins; otherwise `REDIS_ADDR`, so local Docker is unchanged. The parse error is deliberately not wrapped, because it can quote the URL, password included. Confirmed against Upstash on 2026-12-20.
2. **To do (core, mine): `clientIP` behind a proxy**, `handlers.go:105`. It reads `RemoteAddr`, which on Render is the proxy's IP, so all users would share one rate-limit bucket and every click would store the same IP. Render reportedly appends to a client-sent `X-Forwarded-For`, so its first entry can be faked. Confirm which headers arrive before choosing one.
3. **To do (glue, Claude): deploy job in `ci.yml`**: migrate, then deploy the exact `sha-<commit>` image. Must change `cancel-in-progress` so a newer push can't kill a migration halfway.
4. **To do (config): Render env vars**: `ADDR=0.0.0.0:<PORT>`, `DATABASE_URL`, `REDIS_URL`, `BASE_URL`. The GHCR image must be public, or Render needs registry credentials.

---

## S2 step 1, Neon Postgres: DONE (2026-12-20)

Project `Snip`, region **AWS Europe Central 1 (Frankfurt)**, so Upstash and Render must match. Direct connection (pooling off, because migrations take a session-level lock), `sslmode=verify-full`, `channel_binding` removed. `migrate ... up` says `no change` and `version` says `5`: all migrations are applied.

---

## S2 step 2, Upstash Redis: DONE (2026-12-20)

Database `Snip`, Free tier (500k commands/month), Frankfurt, TLS on. `go run .` locally with `DATABASE_URL` = Neon and `REDIS_URL` = Upstash logs `connected to database`, `connected to redis`, `listening on`. Only startup was checked, no requests yet.

---

## S2 step 3, `clientIP` behind a proxy: DONE (2026-12-20)

`TRUSTED_IP_HEADER` (empty locally, `CF-Connecting-IP` on Render) is read in `main.go` and passed to `Server` and `RateLimiter`. Missing or invalid header → `RemoteAddr`. Tests in `clientip_test.go`.

## S2 step 4, Render: LIVE (2026-12-20)

**https://url-shortener-sha.onrender.com**, image `sha-b7c6a08...` from GHCR, free instance.

- Deploy 1 failed: typo in `sslmode`; the app refused to start (fail fast).
- Deploy 2 failed: the first DB ping hit its 5 s timeout (`main.go:59`), probably while Neon was waking up. The restart connected fine. Worked around by waking Neon before deploying.
- Tested live: shorten, redirect (302), `/stats` counts clicks, 429 with `Retry-After`. A client-sent `CF-Connecting-IP` is rejected by Cloudflare (403, error 1000); faked `X-Forwarded-For` / `True-Client-IP` don't get around the limit.

**Found: the first service was far from its data.** Redirect 143 ms inside the app, `/stats` ~830 ms from my laptop vs ~250 ms for `/health`, i.e. about 145 ms per Redis/DB call. The region had been left on the default (most likely Oregon; not checked in the dashboard). Note: the DNS name `gcp-us-west1-1.origin.onrender.com` is **not** evidence, because the Frankfurt service has the same one.

**Moved (2026-12-20): https://url-shortener-sha-srjc.onrender.com.** From my laptop: `/health` ~190 ms, redirect ~190-250 ms, `/stats` ~190 ms. Redis connect at startup: 84 ms (was ~730 ms). Burst limit correct: 10 allowed, then 429.

## Continue here

1. `BASE_URL` is fixed on the new service. Still to confirm: Health Check Path set to `/health` (no health checks in its first log).
2. ~~Confirm that clicks store the real visitor IP~~ Done: the `clicks` rows hold the visitor's public IP, not a proxy address.
3. Delete the old service `url-shortener-sha`.
4. ~~Retry the startup DB ping~~ Done: `pingWithRetry` in `main.go`, tested in `main_test.go`. Not deployed yet.
5. Glue, Claude: deploy job in `ci.yml` (migrate, then deploy the `sha-<commit>` image).
