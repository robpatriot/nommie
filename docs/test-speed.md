# Test speed

Where a test run's time goes and how to measure it. `docs/testing.md` says
what each suite tests, and gives the staging path's budget.

## Where the time goes

Every CI job starts at once, and a job's setup steps cost seconds; its test
steps are nearly all its time.

**The figures.** Before working on speed, run `scripts/test-timings ci` and
`scripts/test-timings local`, then read `.test-timings/timings.md`: the time
of each job and test step on the newest run of `main` that had warm
caches and on this machine, side by side, and the slowest Go packages and
tests and browser tests of each local run. `ci --branch NAME` reads a pull
request's run instead, to compare with `main` before a merge. The file does
not show CI's times by test: its logs hold only `scripts/test`'s summary.
Locally each `scripts/test e2e` step builds the images through local
staging, where CI builds them once in `staging-build`, so the local
`staging-deploy` and `staging-browser` rows each include a build and
`scripts/build-images` has no local figure. Each half is one run: times vary by several seconds from run to
run ("Ways to measure").

**What gates a run.** A merge waits on the slowest of `lint`,
`backend-unit`, `backend-integration`, `frontend-tests` and the staging
jobs, which the ruleset requires (`docs/development.md`). On `main`, `publish` waits on every job
but `monitoring`, so the run that matters is the slowest of
`release-test`, `release-publishing` and `staging`, then `publish`; a
version's tag waits on `publish` alone.

**Local runs are a fair proxy by relative size.** The end-to-end suites wait
on Docker, deploys and time limits rather than on CPU, so they take about as
long locally as on CI. The backend suite runs its tests at once, so its
time depends on the cores: `scripts/test-timings local` pins it to four, as
CI has.

**What paces each suite.**

- **Release:** two jobs at once. `release-test` starts staging, then
  runs `TestReleaseDeployVersions` alone: four deploys of about 19 s each
  (three versions, then the restoring one), each mostly Swarm replacing
  two backends one at a time, with the stack file's five-second monitor
  for each. `release-publishing` starts no staging; it is paced by the
  subtests of `TestReleasePublishVersion`, four at once beside the others,
  and on CI its public build test builds every image from a cold cache.
- **Monitoring:** resetting and starting staging, while CI pulls the
  monitoring images in the background, then its Go tests, run one at a
  time by design, since they share one monitoring stack. A run brings
  monitoring up from nothing once, in `UpDeploysTheStack`; most of each
  other large test is waiting for a line to reach Loki.
- **End to end:** building the images once, then two jobs at once, each
  starting staging from them. The deploy job's tests run in series on one
  stack, and four of them run real deploys that mostly wait for Swarm. The
  browser tests run at once, each on a worker of its own; the slowest waits
  on the app's silence limit and on Chromium's dead-connection check, so
  most of its time is waiting, not rendering. Both jobs take about the same
  time, so the staging path is set by both.
- **Backend:** a job for each tier, at once. The unit tier is paced by
  `internal/deployscripts` ahead of `internal/ai`. Its tests wait on scripts
  that sleep as well as work, so the package runs twice as many at once as
  there are cores. The tier takes several times as long with an empty build
  cache. The integration tier is paced by `internal/api`. On CI each job starts from a Go cache of its own,
  which each push to `main` saves under its commit (`gh cache list`), and is
  far slower from a cache that lacks most of the code. Times vary widely from
  run to run there, so compare several runs.

## Ways to measure

- **Run to run:** the integration tier's batches run at once and take CPU
  from each other, so measure the full run, not a package alone, before
  calling a change a gain. Times vary by several seconds: take more than
  one run, and discard the first after a change of flags, since it
  compiles.
- **What a run waits on** depends on the machine: in a 4-core cloud session
  it was CPU, the race detector at least a quarter of it; on the
  development machine the whole-game API test waited on Postgres round
  trips as much as it worked. An execution trace shows the waits (`-trace`,
  then `go tool trace -pprof=net`); a CPU profile alone does not.
- **Timing a run by test:** `scripts/test backend --integration --verbose --
  -json` prints `go test`'s events; those that end a test or a package
  carry its elapsed time. Without `--verbose` the script prints only its
  summary, which is all CI's logs hold: they give no time by test.
- **Counting statements:** set Postgres's `log_statement` to `all` for one
  run, then count the lines `docker logs` shows matching
  `LOG:  (execute [^:]*|statement):`. The driver logs `execute` with the
  statement's name before the colon. Reset the setting afterwards.
- **CI step times:** `scripts/test-timings ci`, with `--run ID` for a
  run of choice. For a step's log, use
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
- **Cold builds:** `--no-cache` gives each build an empty cache mount of
  its own, so it cannot time builds that share a cache. Time those
  without it: give the mounts fresh ids, the same in every Dockerfile
  that shares them, and change an `ENV` line after the first `FROM` so
  that the steps run again.
- **Machine state:** stale BuildKit cache mounts hold only disk space;
  `docker builder prune` clears them, along with the rest of the build
  cache.
