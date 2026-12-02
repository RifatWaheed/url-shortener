# Week 7 Progress — CI/CD + cloud deploy

**Where I stopped (2026-12-02):** S1 workflow written (`.github/workflows/ci.yml`) — not pushed/run yet. **Next:** push it, watch the first run in the Actions tab, fix anything lint flags. Then S2: deploy.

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

## Continue here: S2 (deploy)

Deploy to Fly.io or Railway with managed Postgres + Redis, migrations as a release step, auto-deploy on merge to `main`.
