# E2E and CI speed: findings for the design sessions

Measured 2026-12-15 on the development machine, with figures from CI's
logs. Nothing has been built. This is the starting point for the design
sessions of three units: what was measured, the facts each design rests
on, and the decisions each must settle. The test-speed track
(`test-speed.md`) points here.

Six proposals were examined. Three are worth doing (below, in the
recommended order); three are not ("Not to pursue").

## Where the time goes

CI's `staging` job (12 recent full runs) is CI's longest, at about 7 min:

| Step | Time |
|---|---|
| Set-up (checkout, Go, pnpm, install) | about 15 s |
| `playwright install --with-deps --only-shell chromium` | 15–39 s |
| `scripts/build-images` | 60–89 s |
| `scripts/test e2e` | 236–292 s |

The `checks` job takes about 3.5 min. Once `staging` drops below it,
`checks` sets the run's length.

`scripts/test e2e` locally, pinned to four cores (method under "How to
measure"): 277 s in all, of which staging start 47 s (its deploy 34 s),
deploy tests 55 s, and browser tests 136 s (fault tests 66 s, whole game
78 s). That is within CI's range, so local pinned runs are a fair guide
to CI's e2e time. They are not a guide to CI's network or caches.

Two units together (deploy convergence and two workers), as prototypes,
took the full pinned suite from **277 s to 118 s and 122 s**, all passing.

## Unit 1: the deploy script waits for convergence itself

Changes `deploy/deploy`, so it needs a plan, a design session and a run
of `scripts/test e2e`. It also makes every production deploy faster.

**The cost today.** The main-stack step,
`docker stack deploy --detach=false`, checks the services one after
another. For each service where Swarm has no update to report, which
means any service left unchanged, it waits 5 s for the tasks to stay up:
"verify: Waiting 5 seconds to verify that tasks are stable…". Four
services make about 20 s, even when nothing changed and no task was
replaced. When Swarm reports an update `completed`, the CLI returns at
once. The suite makes three full deploys (staging start, "deploy again
with nothing changed", and the ordinary deploy inside the
failing-migration test) and one that fails fast.

**What was prototyped.** The main stack deployed with `--detach=true`,
then each service polled until:

- `UpdateStatus.State` is neither `updating` nor empty-while-short (see
  the next list), and the deploy fails at once on `paused` or
  `rollback_*`, quoting `UpdateStatus.Message`;
- the number of running tasks of the current spec equals the service's
  replicas:
  `docker service ps <svc> --filter _up-to-date=true --filter desired-state=running`,
  counting `CurrentState` values that start with `Running`;
- within `STEP_TIMEOUT`.

| Case | CLI wait | Prototype |
|---|---|---|
| No-change deploy | 22 s | 4.2 s |
| Changed images (retagged) | 18–22 s | 12.5–14.5 s |
| A backend healthy, then dead after 4 s | fails after 19 s, "service update paused" | fails after 8 s, same message |
| First deploy in `scripts/staging up` | 34 s | 16 s |
| Deploy tests (again / failing migration) | 26 s / 29 s | 6.1 s / 9.2 s |

**Facts the design rests on:**

- **`UpdateStatus` alone is racy.** Swarm's API resets it to null on every
  update call, and the orchestrator sets `updating` afterwards, on its
  own schedule (swarmkit `manager/controlapi/service.go`, `UpdateService`;
  `manager/orchestrator/update/updater.go`, `startUpdate`). Just after a
  deploy, null means either "nothing to update" or "not started yet".
  `updating` was seen first in 6 of 6 trials, but that is a race.
- **`_up-to-date=true` removes the ambiguity.** It lists only tasks built
  from the current spec, so right after a change the count is short. The
  CLI's own wait uses this filter (docker/cli
  `cli/command/service/progress/progress.go`, `ServiceProgress`). It is
  undocumented. A daemon that refused it would make the deploy fail
  loudly, not pass.
- **Replica counts alone are wrong.** `docker service ls` showed 2/2 from
  the old tasks before the update had replaced them.
- **Every service has Swarm's default update config,** not only the
  backend: monitor 5 s, failure action pause (swarmkit
  `api/defaults/service.go`). A crash just after the start of any
  service that changed therefore shows as `paused`. That is how the CLI
  itself detects it.
- **Health gates "running."** Swarm reports a task with a health check
  as running only once the check passes, so "running" already means
  "healthy" for the backend and Postgres.
- **A side gain.** Today the main-stack step has no time limit, so a
  task left pending would hang the deploy. The replacement has one.

**Decisions for the design session:**

- **What is given up.** The CLI's 5 s watch over services that were not
  updated. Their tasks are not new, so there is nothing to watch, except
  after a first deploy. There the services were created detached before
  the migration, and the backends restart until it has run. Choose:
  - a short stability window there, for example tasks running for at
    least 2–3 s, read from the task's state timestamp;
  - or rely on `check_site`, which needs only one backend to answer.
- **Where the polling lives:** beside `wait_healthy`, or one helper for
  both.
- **Whether the deploy tests should gain a case,** for example a service
  that crashes after start must fail the deploy. The prototype's crash
  image was busybox, with the backend's binaries copied in and the
  entrypoint
  `sh -c "/usr/local/bin/server & sleep 4; exit 1"`.
- **Where each trap goes.** The traps above belong in comments at the
  code that depends on them (the filter, and why the status alone is not
  read).

**Confirm on CI:** the overall saving only; the behaviour is Swarm's own.

## Unit 2: faster image builds and Playwright install

A CI and Dockerfile unit: `deploy/Dockerfile.backend`,
`deploy/Dockerfile.fakeidp`, `.github/workflows/ci.yml`, and possibly
`scripts/build-images`. It changes Dockerfiles, so `scripts/test e2e`
runs. Its own pull request's CI runs are the confirmation.

**The build today** (a CI run of 92 s):

| Part | Time |
|---|---|
| Pull `golang` | 14.6 s |
| `go mod download` | 15.7 s |
| Backend `go build` (three binaries) | 23.5 s |
| fakeidp `go build` | 13.4 s |
| Front end | about 16 s |

fakeidp compiles everything again, because no build cache is shared
between the Dockerfiles. `scripts/build-images` builds the three images
one after another.

**The main finding.** `go mod download` fetches every module in go.mod,
including those of the `tool` block (sqlc and its dependencies,
govulncheck, the protoc plugins). Its layer is **954 MB**. The images
need a fraction of it.

**Measured locally** (cold, `--no-cache`, fresh mounts, three runs). The
variant removes `RUN go mod download` and gives the build step
`--mount=type=cache,target=/go/pkg/mod` and
`--mount=type=cache,target=/root/.cache/go-build`, so `go build` fetches
only the modules it needs:

| Variant | Backend + fakeidp, cold |
|---|---|
| Dockerfiles as today | 68–70 s |
| No `go mod download`, both caches mounted | 19–22 s |

- The server binary built both ways was byte-identical (`-trimpath`).
- One cold build of the variant took 145 s, unexplained and not repeated
  in four later runs; probably the network. Watch for it on CI.
- With only the build cache mounted (`go mod download` kept): a local
  rebuild after a small change to `internal/engine` took 5–9 s, against
  21–27 s today (fakeidp 1.4 s against 6–7 s). On an empty mount, which
  is what CI starts with, fakeidp took 1.6 s against 4.6–6.4 s, because
  it reuses what the backend build compiled.
- Estimate for CI: 20–25 s off the build. Locally, about 45 s off a cold
  build, and every rebuild after a change down to a few seconds (this
  also fixes the local fakeidp recompile).

**The Playwright step.** In a 20.5 s CI step, `--with-deps` took 15.5 s
and the browser 4 s (131 MiB: about 1 s to download, 3 s to unpack). In a
36 s step, deps took 32 s, 13.5 s of it the apt index. The spread between
runs is apt. `--with-deps` installs 9 new packages, all fonts
(`fonts-freefont-ttf`, `fonts-ipafont-gothic`, `fonts-unifont`,
`xfonts-*` and others), and upgrades 13 packages the runner already has
(dbus, alsa, cups, pango). Every library Chromium needs is already
there, and no test compares screenshots. Dropping `--with-deps` could
save 15–32 s; caching the browser at most 3–4 s.

**Decisions for the design session:**

- **Mounts.** Cache mounts need BuildKit; `docker build` uses it here and
  on CI. Decide the mount ids and `sharing` mode: the two Go Dockerfiles
  should share the build cache.
- **`--with-deps`.** Drop it outright and rely on the runner image, or
  keep a fallback. If a later image drops a library, Chromium fails to
  start, loudly. Development machines are unaffected: `docs/testing.md`
  gives the one-time install.
- **Parallel builds.** Whether `scripts/build-images` runs the three
  builds at once. Not measured: the front end's 16 s could overlap the Go
  builds, which compete for CPU on 4 cores.
- **Setting aside a GitHub Actions layer cache** (`type=gha`), the other
  half of the original proposal. Reasons:
  - a pull request always changes code, so the `go build` layer always
    misses;
  - the module layer is the only one worth restoring, and it would mean
    moving about 1 GB through the cache;
  - the `gha` exporter does not save cache mounts;
  - exporting needs Buildx's container driver (images then loaded into
    Docker) or the containerd image store, which CI's runner may not
    have. The development machine has it.

**Confirm on CI:**

- the build saving, and whether the 145 s outlier recurs;
- that the headless shell starts without `--with-deps`;
- the Playwright step's new time.

## Unit 3: browser tests on two workers

The change is `workers: 2` in `web/e2e/playwright.config.ts`. **Wait**
until the silent-network follow-up of the fault tests (its own stream,
`frontend-stream.md`) has merged. The standing agreement is that the
fault tests run in series until they are stable.

**Measured.** Ten runs at `--workers=2`, eight pinned to four cores, all
passed; two serial pinned runs as reference.

| | Two workers | Serial |
|---|---|---|
| Browser part | 1.3 min (8 runs), 1.5 and 1.6 min (2 runs) | 2.4–2.5 min |
| Whole game | 1.3 min (9 runs), 1.5 min (1) | 1.3–1.4 min |
| Fault tests | 36 s, 8 s, 22 s each, as serially | 36 s, 8 s, 22 s |

Once, in an unpinned run, the silent-network test took 49.5 s, the slow
path described in `networkFaults.spec.ts` and within its 60 s limit.

**Facts the design rests on:**

- Playwright puts each file in one worker (`fullyParallel` is off), so the
  fault file stays serial within itself; only the two files overlap. The
  two files use separate people, games and forwarders.
- With two workers, the whole-game test is the critical path: 78 s
  against the fault file's 66 s. If the fault file grows past it, the
  fault file becomes the critical path.
- **Load-balancing risk.** Caddy's one upstream, `backend:8080`, is
  Swarm's virtual IP, which balances per connection, not per request. The
  whole-game test moves the guest's stream until it lands on a different
  backend from the host's, up to 8 times (`MOVES`). With the other file's
  traffic mixed in, the moves needed were 0–2 in every run (counted with
  temporary logging). No problem seen, but the chance of failure is not
  zero. It would show as "both game streams stayed on backend …".

**Decisions for the design session:**

- Whether `MOVES` needs more headroom.
- How many CI runs to require before trusting it.

**Confirm on CI:** several runs on the real runner.

## Not to pursue

- **Share one deploy between the two deploy tests.**
  `TestDeployWithFailingMigrationLeavesBackends` already makes an
  ordinary deploy after its failed one, in the test itself, so it could
  absorb `TestDeployAgainWithNothingChanged` without tying two tests to
  an order. But after unit 1 a no-change deploy takes 4–6 s. Merging
  would save about 5 s and turn two criteria into one test.
- **Cache the Playwright browser:** 3–4 s at most, before the cost of
  restoring the cache. Unit 2 drops `--with-deps` instead.
- **Remove the whole-game browser test.** With unit 3 it runs beside the
  fault file, so removing it saves at most 12 s.
  - **What it alone covers:**
    - the two people's game streams held for the whole game through
      Caddy, on different backends, never reopened (asserted): a stream
      that lives through many silence-limit periods, which also tests
      cross-backend fan-out;
    - the page's state carried through 26 round transitions;
    - the 2-card rounds (12 to 15, only in the middle), where the bid
      control must mark the zero-bid limit and the dealer's bar;
    - both pages agreeing on the final scores.
  - **The proposed replacement.** A start test and a test from a
    near-end fixture would never reach the 2-card rounds: rounds 1–2
    and 25–26 all have 12 or 13 cards.
  - **The fixture is dear.** It is possible, since the tests already
    run `docker` (`web/e2e/backends.ts`) and could reach staging's
    Postgres. But the deal comes from `games.seed`, and every bid, trick
    and play is a row, so two rounds from the end means writing about
    160 legal plays for each player, matching the deal. That needs the
    engine.
  - **If it is ever the critical path,** the option to design instead:
    rounds 1–2 and 25–26 in the pages, the middle rounds through the API
    (Connect calls with each person's session cookie), with the pages
    left open. The 78 s is mostly browser work: about 210 moves for each
    person, at about 0.37 s each.

## How to measure

- **CI step times:** `gh api repos/{owner}/{repo}/actions/runs/<id>/jobs`
  gives each step's start and end. Documents-only runs skip every step,
  so filter them out (`scripts/build-images` near 0 s). For a step's
  log, use `gh api repos/{owner}/{repo}/actions/jobs/<job id>/logs`.
- **Four cores locally, like CI:**
  - run `scripts/test` under `taskset -c 0-3`;
  - in the background, run
    `docker events --filter type=container --filter event=start --filter label=com.docker.stack.namespace=nommie-local --format '{{.Actor.ID}}'`
    piped to `docker update --cpuset-cpus 0-3 <id>`. The field is
    `.Actor.ID`; `.ID` fails.
  - Check afterwards with
    `docker inspect --format '{{.HostConfig.CpusetCpus}}'`.
- **Browser runs:** pass `--workers=2` without editing the config:
  `scripts/test e2e --browser -v -- --workers=2`. `-v` prints Playwright's
  per-test times. Each `scripts/test e2e` resets and restarts local
  staging, which is one for the whole machine, behind a lock.
- **A deploy's step times:** `deploy/deploy` timestamps its log lines.
  To redeploy the running staging,
  `BACKEND_REPLICAS=2 IMAGE_TAG=<running tag> deploy/deploy local`. Read
  the tag from `docker service inspect nommie-local_backend`.
- **A changed deploy without a rebuild:** `docker tag` the three images
  under a new tag and deploy that tag. Remove the tags afterwards.
- **Cold builds:** `--no-cache`, with a fresh cache-mount `id` on each
  run; `--no-cache` does not empty cache mounts.
- **Machine state:** the experiments of 2026-12-15 left BuildKit cache
  mounts with ids beginning `gobuild-`, `nm-mod-` and `nm-build-`. They
  hold only disk space; `docker builder prune` clears them, along with
  the rest of the build cache.
