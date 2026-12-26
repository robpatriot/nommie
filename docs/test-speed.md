# Test speed

How to find where a test run's time goes. `docs/testing.md` says what each
suite tests, and gives the staging path's budget. This document names no
slow test or job and gives no times, since other changes move them:
generate the figures when they are needed.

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
- **Cold builds:** `--no-cache` gives each build an empty cache mount of
  its own, so it cannot time builds that share a cache. Time those
  without it: give the mounts fresh ids, the same in every Dockerfile
  that shares them, and change an `ENV` line after the first `FROM` so
  that the steps run again.
- **Machine state:** stale BuildKit cache mounts hold only disk space;
  `docker builder prune` clears them, along with the rest of the build
  cache.
