# Week 7 Progress — CI/CD + cloud deploy

**Where I stopped (2026-12-02):** S1 workflow pushed. **Run #1 failed on lint** (as designed: `docker` was skipped): errcheck flagged an unchecked `w.Write` in `middleware_test.go:27`, fixed with an explicit `_, _ =`. `test` (incl. `-race`) passed on the first run. **Run #2 (commit `6389706`): all green.** test 14 s ∥ lint 39 s → docker 1 m 29 s (image build 1 m 8 s, 0% cached on the first build); total 2 m 14 s. Image pushed to GHCR as `sha-<commit>` + `latest`. **S1 DONE.** **S2 (deploy): host decided (Render + Neon + Upstash, $0, no card), nothing created yet.** Resume at "Continue here" at the bottom.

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

### Code changes still needed (glue, Claude writes them)
1. **`REDIS_URL` support** in `main.go` (~line 71): Upstash gives `rediss://default:<password>@<host>:6379` (password + TLS). The app currently only reads a bare `REDIS_ADDR`. Plan: if `REDIS_URL` is set, use `redis.ParseURL`; otherwise fall back to `REDIS_ADDR` so local Docker keeps working.
2. **Migrations against Neon:** first time, run from the laptop with the existing `migrate.exe` and Neon's connection string. Later: a CI step before deploy.
3. **Render config:** `ADDR=0.0.0.0:<Render's PORT>`, `DATABASE_URL` (Neon, `sslmode=require`), `REDIS_URL` (Upstash), `BASE_URL` (the Render URL). Auto-deploy only after CI checks pass.

---

## Continue here: S2 step 1 — Neon Postgres

1. Go to **neon.tech**, sign up with GitHub (no card).
2. Create project `snip`, region **US East (N. Virginia)** or **Europe (Frankfurt)**. Write down the region: Upstash and Render must match it.
3. Dashboard → **Connect** → copy the connection string (`postgresql://user:password@ep-xxx...neon.tech/neondb?sslmode=require`). Save it privately. **Never commit it or paste it into chat**; it contains the DB password.
4. Tell Claude the region. Next: step 2, Upstash Redis.
