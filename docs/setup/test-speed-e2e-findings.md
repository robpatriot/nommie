# E2E and CI speed: findings for the design sessions

Measured 2026-12-15 on the development machine, with figures from CI's
logs. This is the starting point for the design session of one unit, the
browser tests on two workers: what was measured, the facts its design
rests on, and the decisions it must settle. The test-speed track
(`test-speed.md`) points here.

Six proposals were examined. Two, the deploy script's own wait and faster
image builds with a lighter Playwright install, are done; one is worth
doing (below); three are not ("Not to pursue").

## Where the time goes

Measured before the deploy script's own wait and the faster image builds.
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

The deploy script's own wait and unit 3, together as prototypes, took
the full pinned suite from **277 s to 118 s and 122 s**, all passing.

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
  an order. But a no-change deploy now takes 6–7 s. Merging
  would save about 5 s and turn two criteria into one test.
- **Cache the Playwright browser:** 3–4 s at most, before the cost of
  restoring the cache. The install no longer runs `--with-deps`, which
  took most of the step.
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
- **Cold builds:** `--no-cache` gives each build an empty cache mount of
  its own, so it cannot time builds that share a cache. Time those
  without it: give the mounts fresh ids, the same in every Dockerfile
  that shares them, and change an `ENV` line after the first `FROM` so
  that the steps run again.
- **Machine state:** the experiments of 2026-12-15 left BuildKit cache
  mounts that no build uses. They hold only disk space;
  `docker builder prune` clears them, along with the rest of the build
  cache.
