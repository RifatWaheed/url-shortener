# Week 5 Notes — Docker

---

## 1. Images, containers, and `docker build`

**Q: What's the difference between an image and a container?**
Ans: An image is a read-only template: a stack of filesystem layers plus a config (entrypoint, user, exposed ports, env). A container is a running (or stopped) instance of an image. It's the image plus a thin writable layer on top, and a process. One image can start many containers. `docker build` makes images; `docker run` makes containers.

Follow-up: *If I change a file inside a running container, does the image change?*
Ans: No. The change goes into that container's writable layer only. The image is never modified. With `--rm`, that writable layer is thrown away when the container stops.

**Q: Explain `docker build -t snip-api .`**
Ans:
- `docker build` reads the Dockerfile and runs its instructions in order to produce an image.
- `-t snip-api` (short for `--tag`) names the image. With no `:tag`, Docker adds `:latest`, so the full name is `snip-api:latest`.
- `.` is the **build context**: the directory sent to the Docker engine. The build can only see files inside it. It isn't "where the Dockerfile is", although Docker looks for `Dockerfile` there by default.

Follow-up: *What does `docker build -t snip-api . .` do?*
Ans: It fails. `docker build` takes exactly one positional argument (the context).

**Q: In `COPY . .`, what do the two dots mean?**
Ans: The first `.` is the build context ("everything I was sent"). The second `.` is the current `WORKDIR` inside the image (`/app`). So it means "copy the whole context into `/app`."

Follow-up: *Can I `COPY ../secrets.txt .`?*
Ans: No. Files outside the context are never sent to the engine, so the build can't reach them.

---

## 2. Tags

**Q: What is a tag?**
Ans: A full image reference is `name:tag`, e.g. `snip-api:v1`. The **name** (Docker calls it the repository) says *which image*; the **tag** says *which version*. A tag is a **mutable pointer** to an image, much like a git branch name points to a commit.

**Q: Does `latest` mean the newest build?**
Ans: No. It's just the default label when you don't write a tag. Nothing keeps it pointing at your most recent build. That's why CI tags images with something meaningful like the git commit SHA (`snip-api:df61e56`): you can always say exactly what's running in prod, and roll back by redeploying an older tag (Week 7).

**Q: What happens if I build `snip-api:v1` again?**
Ans: The `v1` tag **moves** to the new image. The old image loses its name and becomes *dangling* (untagged). `docker image prune` removes dangling images.

**Q: Can one image have several tags?**
Ans: Yes. `docker build -t snip-api:latest -t snip-api:v1 .` puts both tags on the same image. `docker rmi snip-api:v1` then only removes that tag. The layers are deleted only when nothing references them anymore.

---

## 3. Layers and content addressing

**Q: What is a layer?**
Ans: The filesystem change produced by one Dockerfile instruction that changes files (`FROM`, `COPY`, `RUN`). Each layer is identified by a **hash of its contents**. Identical contents give an identical layer, no matter when or how it was built, so it's stored once and shared between images.

**Q: My final image has 3 layers. Where do they come from?**
Ans:

| Layer | Instruction |
|---|---|
| 1 | `FROM alpine:3.24` (the base) |
| 2 | `COPY --from=build /bin/snip /bin/snip` (my binary) |
| 3 | `RUN adduser -D -u 10001 appuser` |

`USER`, `EXPOSE` and `ENTRYPOINT` only change the image **config** (metadata), so they add no layer. Nothing from the `build` stage (Go toolchain, source, module cache) is in the final image.

**Q: `snip-api:latest` and `snip-api:v1` each show 41 MB. Do they use 82 MB together?**
Ans: No. Shared layers are counted in each row of `docker images` but stored once on disk. Ten versions of an app on the same base don't cost ten times the space.

**Q: DISK USAGE 41 MB vs CONTENT SIZE 13.1 MB?**
Ans: Content size is the **compressed** size, roughly what gets pushed to and pulled from a registry. Disk usage is the **unpacked** size on disk.

**Q: How do I check whether two images really have the same contents?**
Ans: Compare their layer lists, not their IDs:
```
docker image inspect snip-api:latest --format "{{json .RootFS.Layers}}"
docker image inspect snip-api:v1     --format "{{json .RootFS.Layers}}"
```
Identical lists mean an identical filesystem.

---

## 4. Why every build gets a new image ID

**Q: I rebuilt `v1` several times without changing a single file. Every build had a new image ID. Why?**
Ans: The ID Docker Desktop shows is the digest of the **manifest list** (an index), not of the layers. BuildKit puts two things in that index:
1. the actual image manifest (layers + config), and
2. an **attestation manifest**, which is *provenance* metadata describing how and when the image was built.

The provenance includes build-time details that change on every build. The index's digest is a hash of everything inside it, so it changes on every build too, even when every layer is byte-for-byte identical. You can see it in the build log: the `exporting manifest list sha256:8d9dd6...` line matches the image ID that `docker images` shows.

Follow-up: *So does a different image ID mean different contents?*
Ans: Not necessarily. "Different ID" only means the wrapper changed. Compare `RootFS.Layers` to know whether the filesystem changed.

Follow-up: *Can I get a stable ID?*
Ans: Building with `--provenance=false` leaves out the attestation, so a fully cached rebuild usually keeps the same ID. In practice it doesn't matter: tags and commit SHAs identify versions, not image IDs.

---

## 5. Build cache

**Q: How does the build cache decide whether to reuse a step?**
Ans: Steps are checked top to bottom. A step is reused if the instruction is the same, the layer before it is the same, and (for `COPY`) the copied files have the same contents. **Once one step misses, every step after it in that stage re-runs**, because each layer is built on top of the one before.

**Q: Why copy `go.mod`/`go.sum` and run `go mod download` before `COPY . .`?**
Ans: Dependencies change rarely; code changes all the time. With this order, editing a `.go` file only invalidates `COPY . .` and the steps after it. The `go mod download` layer stays cached, so libraries aren't downloaded again on every build.

**Q: In one build, `COPY . .` and `go build` re-ran (18.5 s), but `COPY --from=build /bin/snip` was CACHED. How?**
Ans: Something in the build context changed, which invalidated `COPY . .` and forced a recompile. But the compile produced a byte-for-byte identical binary, because Go builds are reproducible: same source, same binary. `COPY --from` compares file contents, so its layer matched and the rest of the final stage was reused.

Follow-up: *What could have changed if the binary didn't?*
Ans: A file that isn't Go code but is still in the context, such as a `week5-*.md` note, the README, or the Dockerfile itself. `COPY . .` copies them all, so editing any of them throws away the cache for `COPY . .` and costs a full recompile for nothing.

Follow-up: *How do you stop that?*
Ans: Add those files to `.dockerignore`. Ignored files are never sent in the context, so they can't break the cache, and they can't leak into the build stage (e.g. `.env` secrets). Mine currently ignores `.env`, `*.exe`, `.git`, `.env.docker`. Notes and docs are candidates to add.

**Q: Lines 11–12 of the Dockerfile are `COPY --from=build ...` then `RUN adduser ...`. Better order?**
Ans: Put `RUN adduser ...` **before** the `COPY --from=build`. Creating the user doesn't depend on my code, so it should sit above the layer that changes on every code change. Then a code change only rebuilds the binary layer. It's a small win, but it's the same rule as `go mod download`: **stable things first, things that change often last.**

---

## 6. Multi-stage builds

**Q: What does a multi-stage build do, and why use one?**
Ans: Stage 1 (`golang:1.27-alpine AS build`) is the kitchen: it has the Go toolchain and source and compiles the binary. Stage 2 (`alpine:3.24`) is the box: it copies **only** the binary from stage 1. Only the last stage becomes the image. Mine went from **804 MB to 41 MB** (13.1 MB compressed).

Follow-up: *Why do small images matter?*
Ans: Faster pushes, pulls and deploys (and faster scale-out when new servers must pull the image), less disk, and a smaller attack surface: no compiler, no source code, fewer packages with possible vulnerabilities.

**Q: Why `CGO_ENABLED=0`?**
Ans: It produces a fully static binary that needs no C library at runtime, so it runs on tiny bases like alpine or even `scratch`. All my dependencies are pure Go, so nothing is lost.

---

## 7. `docker run` flags

**Q: What do these flags do?**

| Flag | Meaning | Example |
|---|---|---|
| `-p HOST:CONTAINER` | **Publish a port.** Traffic to the host port is forwarded to the container port. Without it, nothing outside Docker can reach the app. | `-p 8080:8080` |
| `--rm` | Delete the container automatically when it stops. The image stays. Good for throwaway runs. | `--rm` |
| `-e KEY=VALUE` | Set one environment variable in the container. | `-e ADDR=0.0.0.0:8080` |
| `--env-file FILE` | Load many env vars from a file (`KEY=VALUE` per line, no quotes, no spaces around `=`). | `--env-file .env.docker` |
| `-d` | Detached: run in the background and give the terminal back. Read output with `docker logs <name>`. | `-d` |
| `--name NAME` | Give the container a fixed name instead of a random one, so you can `docker stop/start/logs NAME`. | `--name snip-api` |
| `-it` | Interactive + terminal: keep stdin open and attach a TTY. Used to get a shell. | `docker run -it --rm alpine sh` |
| `--entrypoint CMD` | Replace the image's `ENTRYPOINT` for this run. | `--entrypoint ls snip-api -la /bin` |

Full command for my app:
```
docker run --rm --name snip-api -p 8080:8080 --env-file .env.docker snip-api
```

Follow-up: *Does `EXPOSE 8080` in the Dockerfile publish the port?*
Ans: No. `EXPOSE` is documentation: metadata saying "this app listens on 8080". Only `-p` (or `ports:` in compose) actually opens the port to the host.

Follow-up: *Why env vars instead of copying `.env` into the image?*
Ans: The same image must run on my laptop, in CI and in prod with different settings. Config belongs to the environment, not the image (12-factor). Baking `.env` in would also put secrets into every copy of the image and every registry it's pushed to.

---

## 8. What `localhost` means inside a container

**Q: Why can't my containerized app reach Postgres at `localhost:5432`?**
Ans: Every container has its own **network namespace**, so it's effectively its own little computer. `localhost` (`127.0.0.1`) always means "me, this same machine." Inside the container that's the container itself, and Postgres isn't running there. Postgres is on Windows. Docker Desktop gives the host machine the name **`host.docker.internal`**, so the container uses `host.docker.internal:5432`.

**Q: My app listens on `127.0.0.1:8080` and I published `-p 8080:8080`, but requests from Windows fail. Why?**
Ans: Same rule, other direction. `127.0.0.1` means "only accept connections from inside this same machine", i.e. from inside the container. Requests from Windows arrive from **outside** the container, through Docker's port forwarding onto the container's network interface, not its loopback. So the app never sees them. The fix is to listen on **`0.0.0.0:8080`** ("accept connections on every interface"). I set it through the `ADDR` env var, so `127.0.0.1` stays the safe default when running directly on my laptop.

**Q: Then why is `BASE_URL` still `http://localhost:8080`?**
Ans: `BASE_URL` is the address the *user* sees in the short link. The user is on Windows, where `localhost:8080` is the published port, so from their side that's correct.

| Setting | On Windows (`.env`) | Inside the container (`.env.docker`) |
|---|---|---|
| Postgres host | `localhost` | `host.docker.internal` |
| Redis address | `127.0.0.1:6379` | `host.docker.internal:6379` |
| Listen address | `127.0.0.1:8080` | `0.0.0.0:8080` |
| BASE_URL | `http://127.0.0.1:8080` | `http://localhost:8080` |

Follow-up: *What changes with docker-compose (Tuesday)?*
Ans: Compose puts the services on a shared network with built-in DNS, so containers reach each other by **service name**, e.g. `postgres:5432` and `redis:6379`, instead of `host.docker.internal`.

---

## 9. Exec form vs shell form, and non-root

**Q: Why `ENTRYPOINT ["/bin/snip"]` (brackets) and not `ENTRYPOINT /bin/snip`?**
Ans: The bracket (exec) form runs my binary directly as PID 1, so `docker stop` sends SIGTERM straight to it and my graceful-shutdown code runs. The shell form runs `/bin/sh -c /bin/snip`: the shell is PID 1 and doesn't pass the signal on, so Docker waits 10 s and then force-kills with SIGKILL. In-flight requests get cut off.

**Q: Why `adduser` + `USER appuser`?**
Ans: Containers run as root by default. If the app is ever exploited, the attacker gets root inside the container, which makes escaping to the host or tampering much easier. Running as an unprivileged user limits the damage.

---

## 10. Docker Compose basics

**Q: What does Docker Compose do that `docker run` doesn't?**
Ans: It describes the whole stack (several containers, how they're configured and how they connect) in one file, `docker-compose.yml`, and starts it with one command, `docker compose up`. Instead of typing four long `docker run` commands in the right order with the right flags, the file *is* the documentation of how the system runs. Compose also creates a private network for the project automatically.

**Q: What are the three kinds of names in a compose file?**
Ans:
| Kind | Examples | Who chooses | What happens with a typo |
|---|---|---|---|
| Compose keywords | `services`, `image`, `build`, `ports`, `environment`, `depends_on`, `restart`, `volumes`, `command` | Docker (fixed) | **Loud**: `docker compose config` rejects the file |
| Service names | `postgres`, `redis`, `migrate`, `api` | Me | They also become **hostnames** on the network, so every URL that uses them has to change too |
| Env var names | `DATABASE_URL`, `REDIS_ADDR` (my Go code); `POSTGRES_PASSWORD` (the Postgres image) | The program that reads them | **Quiet**: Compose sets a variable nobody reads, and the app silently uses its default |

Follow-up: *Does the order of keys or services matter?*
Ans: No. YAML mappings have no order (`docker compose config` even sorts them alphabetically), and start order comes from `depends_on`, not from the file. **Indentation** matters, because it decides what belongs to what. Order *inside* a `command:` list matters, because those are program arguments.

**Q: `image:` vs `build:`?**
Ans: `image:` pulls a ready-made image from a registry. `build: .` builds one from my Dockerfile (the `.` is the build context). With both, Compose builds from the Dockerfile and names the result with `image:` (`snip-api`). `docker compose up --build` forces a rebuild, so code changes are picked up.

**Q: Why pin `postgres:18-alpine` instead of `postgres`?**
Ans: No tag means `:latest`, which moves. One day it could jump from Postgres 18 to 19, and a data folder created by 18 won't start under 19 without an upgrade step. Pinning the major version gives me patch and security updates but never a surprise breaking change. Pinning an exact version (`v4.20.1`) is fully reproducible, but I have to bump it myself.

Follow-up: *Why `migrate/migrate:v4.20.1` and not `v4.20.1-amd64`?*
Ans: The plain tag is a **manifest list** that points to both the amd64 and arm64 builds. Docker picks the one matching the machine, so the same compose file works on an Intel PC and an ARM Mac.

---

## 11. Compose networking: service names as hostnames

**Q: How does the API container find Postgres?**
Ans: Compose puts every service on a default network (`url-shortener_default`) with **built-in DNS**. The service name *is* the hostname, so the API connects to `postgres:5432` and `redis:6379`. In my cold-start logs I could see the name resolve: `172.18.0.2:5432 (postgres)`.
Analogy: the containers are apartments in one building, and the network is the internal hallway. Neighbours find each other by the name on the door.

**Q: Postgres is published as `5433:5432`. Which port does the API use?**
Ans: **5432**, the container's own port. `5433` only exists on the Windows side; it's the front door from the street. Containers talk to each other directly over the network and never go through published ports.

Follow-up: *Then why is `BASE_URL` still `http://localhost:8080`?*
Ans: `BASE_URL` is for the **user's browser** on Windows, which is outside the building. Service names only work inside the Compose network.

---

## 12. Publishing ports, and why only the API is published

**Q: What does "publishing a port" mean?**
Ans: Mapping a port on the host to a port in a container: `ports:` in compose, `-p` in `docker run`. Without it, a container can only be reached by other containers on its network. Analogy: `ports:` cuts a front door from the street (Windows, the LAN) into one apartment. In `docker compose ps`, an arrow (`127.0.0.1:5433->5432/tcp`) means published; a bare `6379/tcp` means hallway only.

**Q: What does the `127.0.0.1:` prefix in `"127.0.0.1:5433:5432"` do?**
Ans: It binds the published port to the host's loopback only, so just my own PC can connect. Without it, Docker binds to `0.0.0.0`: every interface, so anyone on the same Wi-Fi can connect. On Linux servers, Docker's own firewall rules can even let published ports bypass `ufw`.

**Q: Why isn't Redis published?**
Ans: Only the API needs it, and the API is inside the network. Redis has no password by default, and the official image turns protected mode off because it relies on network isolation. Anyone who can reach it can `SET` one of my short codes to an attacker's URL. Postgres stays correct, but every visitor is redirected to the attacker's site until the TTL expires: **cache poisoning**. Rule: expose only what something outside actually needs (minimize the attack surface). To look inside Redis I use `docker compose exec redis redis-cli`, which doesn't need a port.

---

## 13. Migrations as a one-shot service

**Q: How do the tables get created in the Compose Postgres?**
Ans: A `migrate` service using the `migrate/migrate` image. It bind-mounts `./migrations` to `/migrations`, runs `-path /migrations -database postgres://...@postgres:5432/... up`, and exits with code 0. A service that runs once and exits is normal; `Exited (0)` means the job succeeded. Because the image's `ENTRYPOINT` is already `migrate`, `command:` holds only the arguments, written as a list (exec form, no shell in between).

**Q: What's the `schema_migrations` table?**
Ans: The tool's logbook. It stores the latest applied version and a `dirty` flag. On a rerun, `migrate` sees it's already at version 4 and prints `no change`. That makes migrations **idempotent**, so they're safe to run on every `docker compose up` and on every deploy. If a migration fails halfway, `dirty = true` blocks further runs until a human checks the database.

**Q: Why not mount `migrations/` into Postgres's `/docker-entrypoint-initdb.d`?**
Ans: Two problems. It runs **every** `.sql` file in alphabetical order, so `000001_..._users_table.down.sql` runs before its `.up.sql`. The `DROP TABLE` fails on an empty database and initialization aborts. It also only runs when the data folder is empty, so it can never apply a *new* migration to an existing database. A real migration tool tracks versions; initdb doesn't.

---

## 14. What Tuesday exposed: data loss and the startup race

**Q: I created a link, ran `docker compose down` then `up`, and the `links` table was empty. Why?**
Ans: `down` stops **and removes** the containers. Postgres kept its data files inside its own container, so they were removed with it. `up` created a fresh, empty Postgres, and `migrate` rebuilt the empty tables. Analogy: demolishing the apartment throws out the furniture. The fix is a **named volume** (Wednesday), which works like a storage unit outside the building.

**Q: On a cold start the API logged `connection refused` 4 times, then connected. Explain.**
Ans: `depends_on: [postgres]` only waits for the Postgres **container to start**, not for the database to be **ready to accept connections**. Postgres needed about 3 s to boot. My app pings once (`main.go:59-63`) and exits on failure. `restart: on-failure` restarted it until Postgres was up. `connection refused` (rather than a DNS error) told me the address was right and nobody was listening yet.

Follow-up: *Why is `restart: on-failure` a poor fix?*
Ans: It can't tell "not ready yet" from "actually broken". With a wrong password the API would crash-loop forever and flood the logs. It also makes startup order a matter of luck. The proper fix (Wednesday): a **healthcheck** on Postgres (`pg_isready`) and `depends_on: condition: service_healthy`, so dependents wait instead of crashing.

**Q: Why was `.env.docker` taken out of git, but a password is written in `docker-compose.yml`?**
Ans: `.env.docker` held the password of my **real** Windows Postgres. `snip_dev` is a throwaway credential for a database that only exists inside Docker on my laptop and is used nowhere else, which is a normal tradeoff for local dev stacks. `.gitignore` only affects untracked files, so a file already committed also needs `git rm --cached`. In a real system, a secret that reached a remote counts as leaked: **rotate it**; deleting it from history isn't enough.

---

## 15. Named volumes: data that outlives containers

**Q: How did you stop `docker compose down` from wiping the database?**
Ans: A **named volume**. In the `postgres` service: `volumes: - pgdata:/var/lib/postgresql`, plus a top-level `volumes: pgdata:` declaration. A volume is storage that Docker manages **outside** any container. When `down` removes the Postgres container and `up` creates a new one, the new container mounts the same volume and finds its data there. Analogy: the container is an apartment and the volume is a storage unit outside the building. Demolishing the apartment doesn't touch the unit.
Proof: I created `tJAfZvy → https://go.dev`, ran `down`, then `up -d`, and `SELECT * FROM links` still returned the row. `docker volume ls` still listed `url-shortener_pgdata`.

Follow-up: *`down` vs `down -v`?*
Ans: `down` removes containers and the network but **keeps** volumes. `down -v` also deletes the volumes, which is the deliberate "start from zero" button. I use `down -v` to test a true cold start: empty database, migrations run from scratch.

Follow-up: *Named volume vs bind mount?*
Ans: The text before the colon decides. `./migrations:/migrations` starts with `./`, so it's a **bind mount**: a folder on my PC, which I edit and the container reads. `pgdata:/var/lib/postgresql` is a plain name, so it's a **named volume** that Docker owns and stores. `docker compose config` shows the difference as `type: bind` vs `type: volume`. Bind mounts suit source and config I edit; named volumes suit data the container owns (database files). The name gets the project prefix (`url-shortener_pgdata`), so two projects can each have a `pgdata`.

Follow-up: *Why mount `/var/lib/postgresql` and not `/var/lib/postgresql/data`?*
Ans: From Postgres 18, the image keeps data in a per-major-version subfolder (`/var/lib/postgresql/18/docker`). Mounting the parent means a future major upgrade can put the 19 data folder next to the 18 one in the same volume, which `pg_upgrade --link` needs. Mounting the old `/data` path on a PG 18 image fails, and the error message explains this change.

Follow-up: *What were the two volumes with random hex names in `docker volume ls`?*
Ans: **Anonymous volumes.** An image's Dockerfile can declare a `VOLUME` (the Redis image declares `/data`). If I don't mount anything at that path, Docker creates an unnamed volume for it each time it creates a container. They pile up; `docker volume prune` removes the ones no container uses. That's why data I care about gets a name: I know what it is and I keep it on purpose.

---

## 16. Healthchecks

**Q: What is a healthcheck and how does Docker decide "healthy"?**
Ans: A command Docker runs **inside** the container on a schedule. Docker ignores the output and only looks at the **exit code**: `0` is a pass, anything else is a failure. The status goes `starting` → `healthy`, or to `unhealthy` after `retries` failures in a row. Analogy: the doorman doesn't understand what the tenant does. He knocks with your question and only checks whether someone answered "yes".

```yaml
healthcheck:
  test: ["CMD", "pg_isready", "-h", "localhost", "-U", "postgres", "-d", "url_shortener"]
  interval: 5s       # how often
  timeout: 3s        # how long one check may take
  retries: 5         # failures in a row before "unhealthy"
  start_period: 10s  # grace period at boot; failures don't count
```
Redis: `["CMD", "redis-cli", "ping"]` with `start_period: 2s` (it starts in milliseconds and has no init phase).

Follow-up: *How do you choose the `test` command?*
Ans: (1) It must exist **inside** the image. The Postgres image includes `pg_isready` and the Redis image includes `redis-cli`. (2) It must check what dependents actually need: "accepts a connection", not just "process is alive". (3) Run it by hand first: `docker compose exec postgres pg_isready ...` then `echo $LASTEXITCODE` should print `0`.

Follow-up: *How is the `test` list written?*
Ans: Exec form, the same pattern as `ENTRYPOINT` and `command:`. Write the command as you'd type it, split at every space, quote each piece, and put `"CMD"` first. `"CMD-SHELL"` takes one string run by a shell, for when I need `||`, pipes or `$VARS`.

Follow-up: *Why `-h localhost` on `pg_isready`?*
Ans: On a fresh data folder, the Postgres entrypoint first starts a **temporary server** to create the user and database. It listens only on the Unix socket, then shuts down and the real server starts. Without `-h`, `pg_isready` checks the Unix socket, so it can report "healthy" during the temporary phase, and `migrate` would connect just as that server shuts down. `-h localhost` forces TCP, which only the real server answers. It's also the same path my API uses.

---

## 17. `depends_on` conditions

**Q: What's the difference between the three conditions?**
Ans:

| Condition | Waits until | Use for |
|---|---|---|
| `service_started` (default for the short list form) | The container has started | Almost nothing. This is what caused Tuesday's race |
| `service_healthy` | Its healthcheck passes | Long-running servers (`postgres`, `redis`) |
| `service_completed_successfully` | It **exited with code 0** | One-shot jobs (`migrate`) |

My chain: `postgres` + `redis` healthy → `migrate` runs and exits 0 → `api` starts.

Follow-up: *Why is `migrate`'s condition different?*
Ans: It's a different kind of service. Postgres and Redis are shops that stay open; you ask "are you open?" `migrate` is a contractor who builds the shelves and leaves. It's never "open", so it has no healthcheck and can never be `healthy`. The only meaningful question is "did the job finish properly?"

Follow-up: *How does Compose know `migrate` "completed successfully"?*
Ans: `migrate` doesn't report that phrase. It just exits with a code, like any program (my own `main.go:24` does `os.Exit(1)` on error). Docker stores it (`docker inspect url-shortener-migrate-1 --format "{{.State.ExitCode}}"` printed `0`). Compose reads it: `0` starts `api`; non-zero aborts with `service "migrate" didn't complete successfully` and **`api` never starts**. So migrations are a **gate**: the API can't run against a half-built schema. Exit codes are the universal language between processes and their supervisors (Docker, Compose, CI in Week 7, Kubernetes).

**Before / after (cold start with `down -v`):**
- Before: `api` started 1.3 s after `up` while Postgres was `(health: starting)`, then `connection refused` to `172.18.0.3:5432` and `Restarting (1)`, looping.
- After: all containers created at the same time, but `api` waited ~7 s in `Created`. Then `connected to database` → `connected to redis` → `listening on` at the **first try**, within ~10 ms. `migrate` → `Exited (0)`.

Open question: *`migrate` already waited for Postgres to be healthy and then finished. Why does `api` still wait for Postgres to be healthy too?*

---

## 18. Restart policies vs startup ordering

**Q: Why did you remove `restart: on-failure`?**
Ans:
1. **Honest test.** With it, the stack "works" eventually either way, so I couldn't tell whether the healthchecks fixed the ordering or the restart loop hid the race again.
2. **Wrong tool.** It was patching a startup *ordering* problem, which `service_healthy` now handles properly. It can't tell "not ready yet" from "broken" (a wrong password would crash-loop forever).
3. **Harmful for `migrate`.** A failed migration leaves `schema_migrations` dirty, so every retry fails the same way. Without restart, it fails once, loudly, and the gate keeps the API down.

Follow-up: *So are restart policies bad?*
Ans: No, they solve a different problem: **runtime recovery** (the app crashes while running, e.g. a panic at 3 a.m.). In production I'd want `restart: unless-stopped` on the API, or the cloud host's equivalent in Week 7. Rule: **healthchecks + `depends_on` = startup order; restart policies = runtime recovery.**

---

## 19. Networks: one is enough here

**Q: What network setup does the stack use, and when would you split it?**
Ans: Compose creates one default network (`url-shortener_default`) and attaches every service. Its built-in DNS resolves service names (`postgres` → `172.18.0.3`), which is why `DATABASE_URL` uses `@postgres:5432`. One network is right for this stack. I'd split into several networks for **isolation**. For example, a public reverse proxy on a `frontend` network, Postgres and Redis on a `backend` network, and only the API attached to both. Then a compromised proxy can reach the API but has no route to the database. Containers only reach each other through networks they share.

---

## 20. Image size: stripping the binary and distroless (Thursday)

Result: **41 MB → 24.3 MB on disk, 13.1 MB → 5.58 MB compressed.** Almost all of the 24 MB is my binary. The distroless base is about 2 MB.

**Q: What does `-ldflags="-s -w"` do, and what do you lose?**
Ans: `-ldflags` passes flags to the Go linker. `-s` drops the symbol table and `-w` drops the DWARF debug info. Together they cut the binary by roughly 25–30%. What I lose: attaching a debugger (`dlv`) to the production binary and some profiling detail. What I keep: **panic stack traces still show function names, files and line numbers**, because Go stores that in its own runtime table (`pclntab`), which `-s` doesn't remove. In practice, nobody attaches a debugger to a prod container, so it's a good trade.

Follow-up: *And `-trimpath`?*
Ans: Removes my build machine's file paths (like `/app/handlers.go`) from the binary. Builds become reproducible (same source → same bytes) and I don't leak my directory layout. Stack traces show module paths instead.

**⭐ Q: scratch vs distroless vs alpine: what's in each, and why did you pick distroless?**
Ans:

| Base | What's inside | Shell / package manager | Good for |
|---|---|---|---|
| `scratch` | Nothing at all. Empty filesystem | No | Static binaries where I add CA certificates, timezone data and `/etc/passwd` myself |
| `distroless/static` | CA certificates, timezone data, `/etc/passwd` with a `nonroot` user, `/tmp` | No | Static Go binaries: the minimum a real app needs, nothing else |
| `alpine` | A small Linux: busybox shell, `apk`, musl libc | Yes | When I need to `exec` in, install tools, or run a shell-based healthcheck |

I picked distroless because it's as small as it gets in practice without the scratch traps. From Week 7, I'll talk to managed Postgres and Redis over TLS. On scratch, the TLS handshake fails with `x509: certificate signed by unknown authority` because there's no CA bundle. `time.LoadLocation("Asia/Karachi")` also fails without timezone data. Distroless ships both. It also has fewer packages for vulnerability scanners to flag, and no shell for an attacker who gets code execution.

Follow-up: *What do you give up?*
Ans: No `docker exec ... sh`, no `wget`/`curl` inside the container, so no shell-based healthcheck. You can't `RUN` anything in the runtime stage (no `adduser`, so I use the image's built-in `nonroot` user, uid 65532). For debugging there's a `:debug-nonroot` tag with busybox, or `docker debug` / an ephemeral debug container in Kubernetes. Observability should come from logs and metrics anyway (Week 10), not from shelling into prod.

Follow-up: *Why does the static variant work for you, and when would it not?*
Ans: `CGO_ENABLED=0` gives a static binary with no libc dependency. If I needed cgo (e.g. a SQLite driver using C), I'd use `distroless/base` (which has glibc), or alpine with musl.

**Q: Why `USER nonroot:nonroot` when the `:nonroot` tag already defaults to it?**
Ans: It's explicit, so a reader doesn't need to know what the tag implies. If someone switches the tag to `:latest`, the container still won't run as root.

**Q: What did the cold-start test show after the switch?**
Ans: Same as before: postgres/redis `(healthy)`, `migrate` `Exited (0)`, API connected on the first try, `/health` 200 and `POST /shorten` 201. The uid change (10001 → 65532) didn't matter because the app writes nothing to disk.

Side note: the `unable to find env variables` warning in the container logs is expected. `.env` is in `.dockerignore`, and in Docker the config comes from `environment:`. It's logged at WARN, which is a bit noisy for a normal path.

---

## Interview summary

- **Images are stacks of content-addressed layers plus a config; containers are running instances with a thin writable layer.** Identical layers are stored once and shared.
- **Tags are mutable pointers to images.** `latest` isn't "newest"; real pipelines tag with the commit SHA.
- **A different image ID doesn't always mean different contents.** BuildKit's provenance attestation changes the manifest-list digest on every build; compare `RootFS.Layers` instead.
- **Cache order: stable first, frequently changing last**, and keep the build context lean with `.dockerignore`.
- **Inside a container, `localhost` is the container itself**: reach the host with `host.docker.internal` (later, other containers by service name), and listen on `0.0.0.0` so published ports work.
- **`docker compose up` brings up the whole stack** (API, Postgres, Redis, a one-shot migration job), each image pinned. Services reach each other by **service name** through Compose's built-in DNS.
- **Publish only what the outside needs**: the API on 8080, Postgres bound to `127.0.0.1` for dev tools, Redis not at all (no auth, and a poisoned cache redirects real users).
- **Migrations run as a separate one-shot container.** `schema_migrations` makes reruns a no-op, and the dirty flag blocks after a partial failure.
- **`depends_on` alone means "started", not "ready".** I saw the race myself (4× `connection refused`). Healthchecks + `condition: service_healthy` fix it; named volumes fix the data loss on `down`.
- **State lives in named volumes, not containers.** `down` keeps `pgdata` (proved: a link survived `down` → `up`); `down -v` is the deliberate wipe. On Postgres 18+ mount `/var/lib/postgresql`.
- **Healthchecks are judged only by exit code** and run inside the container. `pg_isready -h localhost` uses TCP so it can't pass during Postgres's init-phase temporary server.
- **Match the condition to the type of service:** `service_healthy` for servers, `service_completed_successfully` for one-shot jobs. Migrations are a **gate**: if they fail, the API never starts.
- **Restart policies are for runtime crashes, not startup order.** I removed `restart: on-failure`; the cold start now connects on the first try with zero errors.
- **One network is enough here**; split into frontend/backend networks when a public-facing service must never reach the database.
- **Small runtime image: stripped binary on distroless.** `-s -w` drops symbols and debug info (stack traces still work); distroless keeps CA certs and timezone data that scratch lacks. 41 MB → 24 MB on disk, 13 MB → 5.6 MB compressed. The cost is no shell in the container.
