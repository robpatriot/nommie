# Test speed

How to find where a test run's time goes, and the ideas for shortening it.
`docs/testing.md` says what each suite tests, and gives the staging path's
budget. This document gives no times and does not say which jobs are slow,
since other changes move them: generate the figures when they are needed.

## Start here

1. Run `scripts/test-timings ci`, which reads the newest run of `main` that
   had warm caches. `ci --branch NAME` reads a pull request's run, to
   compare with `main` before a merge, and `ci --run ID` a run of choice.
2. Run `scripts/test-timings local`, which runs the same test steps on this
   machine. It resets local staging.
3. Read `.test-timings/timings.md`: the job that a merge and `publish`
   waited on, each job's and test step's time on CI and locally, and the
   slowest Go packages and tests and browser tests of each local run.

Shorten the job that is waited on. Work on any other makes no merge or
release sooner, and the gain ends where the next job to end takes over.

## What waits on what

- Jobs start at once, but for `staging-deploy` and `staging-browser`, which
  wait for the images `staging-build` makes, and those that wait for a gate
  or for `scope`. Time saved in `staging-build` is saved from both staging
  jobs.
- A merge waits on the checks the ruleset requires (`docs/development.md`).
- On `main`, `publish` waits on every job but `monitoring`, and a version's
  tag waits on `publish` alone.

## Reading the figures

- **Each half is one run,** and times vary by several seconds from run to
  run, on CI by more. Compare several runs before calling a change a gain.
- **Compare warm runs only.** An empty Go cache makes a job several times
  slower. After a change of flags, discard the first run, since it
  compiles.
- **CI's times by test are not shown:** its logs hold only `scripts/test`'s
  summary.
- **Local end-to-end steps include a build.** Each `scripts/test e2e` step
  that starts staging builds the images first, where CI builds them once in
  `staging-build`, so `scripts/build-images` has no local figure.
- **Local times are a fair proxy by relative size.** The end-to-end suites
  mostly wait, on Docker, deploys and time limits, so they take about as
  long as on CI. The backend suites depend on the cores:
  `scripts/test-timings local` pins them to four, as CI has.
- **Measure a full run, not a package alone:** the backend's batches run at
  once and take CPU from each other.

## Ways to measure

- **What a run waits on** depends on the machine. An execution trace shows
  the waits (`-trace`, then `go tool trace -pprof=net`); a CPU profile alone
  does not.
- **Timing a run by test:** `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time.
- **Counting statements:** set Postgres's `log_statement` to `all` for one
  run, then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
- **A CI step's log:**
  `gh api repos/{owner}/{repo}/actions/jobs/<job id>/logs`.
- **Four cores locally, like CI:**
  - run `scripts/test` under `taskset -c 0-3`;
  - in the background, run
    `docker events --filter type=container --filter event=start --filter label=com.docker.stack.namespace=nommie-local --format '{{.Actor.ID}}'`
    piped to `docker update --cpuset-cpus 0-3 <id>`. The field is
    `.Actor.ID`; `.ID` fails.
  - Check afterwards with
    `docker inspect --format '{{.HostConfig.CpusetCpus}}'`.
- **Browser runs:** `-v` prints Playwright's per-test times, and the
  number of workers after `--` overrides the config's without editing it:
  `scripts/test e2e --browser -v -- --workers=1`. Each `scripts/test e2e`
  but `--publishing` resets and restarts local staging, which is one for
  the whole machine, behind a lock.
- **A deploy's step times:** `deploy/scripts/deploy` timestamps its log lines.
  To redeploy the running staging,
  `BACKEND_REPLICAS=2 IMAGE_TAG=<running tag> deploy/scripts/deploy local`.
  Read the tag from `docker service inspect nommie-local_backend`.
- **A changed deploy without a rebuild:** `docker tag` the four images
  under a new tag and deploy that tag. Remove the tags afterwards.
- **Cold builds:** `scripts/build-images` compiles the Go programs from this
  machine's Go cache. Give it an empty one with `GOCACHE=$(mktemp -d)`; the
  modules stay cached. `docker buildx build --no-cache` covers the rest of an
  image, and not the Go programs.
- **Machine state:** `docker builder prune` clears Docker's build cache, which
  holds only disk space.

## Ideas

None is agreed. Each is a decision to raise before any work, against fresh
figures, and is worth it only where the job it shortens is the one waited
on.

- **The steps of `staging-build` around the image build,** which both
  staging jobs wait for: setting up Go and restoring its cache, and on a
  push, pulling Caddy's image and saving the Go cache before the job ends.
  The push-only steps do not delay a merge: read a pull request's run as
  well as `main`'s.
- **The deploy tests in `staging-deploy`.** Some run real deploys, which
  mostly wait for Swarm: look for deploys that repeat before dropping a
  check. Dropping the test that reloads Caddy with a changed Caddyfile
  would lose a check that no other test makes.
- **The dead-connection browser test** in `staging-browser`. Dropping it
  saves little, since the browser step is mostly waiting, and loses a check
  that no other test makes.
- **The deploy scripts' tests** in `backend-unit`. They keep four cores
  busy, so only less work shortens them, not more tests at once. Most of
  the work is starting processes, much of it the stand-in for Docker. Two
  ways to shorten them: fewer cases that run a whole script, or splitting
  the package over two CI jobs, which adds a runner and makes no test
  faster.
- **What finding the versions a schema serves adds to a build**
  (`scripts/schema-record`, in `staging-build` and every local build). The
  walk stops early at an edited first migration; from the freeze of the
  first migration on, every build compiles each version's queries. CI has
  fewer cores and fetches each version's files as well: measure it there
  after the freeze, and compile versions at once if it sets the pace.

### Set aside

Not reopened without asking:

- **Fewer requests in the API's whole-game test** (reading the game after a
  move as the next seat): the mover would not read its own move back in
  three moves out of four, and that a player sees the result of its own
  move at once is what the test is for.
- **The race detector off** for the whole-game API test, which runs a real
  server and is where the detector has most to find.
- **The stand-in for Docker as a compiled program:** starting even a Go
  program that does almost nothing costs nearly as much as a call of the
  bash one, for a rewrite of the whole stand-in.
- **More slots for parallel tests** (`-parallel 64`): runs exhausted the
  cap of 150 test databases.
- **One deploy shared by the two deploy tests:** would save little and
  turn two criteria into one test.
- **A cache of the Playwright browser:** it would save little, before the
  cost of restoring the cache.
- **Dropping the silent-bid fault test,** or folding it into the
  dead-connection one. A move's call has no time limit of its own, so a
  bid sent on a dead connection is freed only when Chromium fails the
  call; no other test shows that. The dead-connection test has no move
  in flight when the path dies.
- **Dropping the backend-replacement monitoring test:** it covers the one
  restart a deploy makes every time.
- **Shorter health-check intervals for monitoring**, to come up faster:
  more frequent checks in production for a test's sake.
- **A shorter monitor or health interval for the backends' rolling
  update**, to make the release test's deploys faster: production
  settings changed for a test's sake.
- **Skipping the release test's restoring deploy on CI:** the
  test would differ between CI and a local run, for a saving that moves
  `publish` only if `release-test` ends after `staging` on CI.
- **Running the read-only monitoring tests at once:** they share one
  monitoring stack that other tests stop and start, so the suite would
  need restructuring for a small saving, too much for infrastructure
  that is not critical.
- **`publish` waiting on `monitoring`:** monitoring is not critical, and
  a fault in it, such as Docker Hub failing to serve an image, would hold
  up a release.
- **Caching base images between CI runs.** The saving is small, and a
  cache keyed on the project's own files keeps an upstream security update
  out of its builds until those files change.
