# Testing

Run everything through `scripts/test`. `scripts/test --help` lists the scopes.

To run part of a suite, name the area and one tier or part, and put the
runner's arguments after `--`:

```
scripts/test backend --unit -- -count=1 -run TestName ./internal/engine
scripts/test frontend --unit -- src/App.test.tsx
```

Go caches passing unit results; add `-count=1` to force a run or to time one.
Integration tests always run.

A run prints one line when it passes, and only the failing tests when it does
not. Add `--verbose` to see every test and all the runner prints:
`scripts/test backend --unit --verbose`. Go's packages run in batches at once, so
its output arrives a batch at a time, as each batch ends.

## Tiers
The backend and the front end each have two tiers:
- Unit (`--unit`): no network, database or filesystem. Runs in seconds.
  The script tests (`internal/deployscripts`) are the exception: they run
  the deploy scripts against real temporary git repositories, the publish
  step against temporary folders under the system's `sh`, and their
  questions to the registry against a server on loopback. The check
  environments tests render the stacks with the Docker CLI, which needs no
  daemon: the unit tier needs the CLI installed, and no Docker is running.
  Where a script would call the Docker daemon or `deploy/scripts/deploy`, a stand-in on
  `PATH` or in the repository records the call. The removal check's tests run
  the real `sqlc`, since what it catches is the point of the check. They copy
  each script with `os.ReadFile`, since Go's test cache notices a change only
  to files the test itself opens.
- Integration (`--integration`): the area against real neighbours, such as
  the server against a real Postgres.

With no tier named, a run covers both, so a plain `scripts/test` needs
Docker; `--unit` is the quick run. A tier with no runner yet is left out of
such a run, and exits 3 only when named; `scripts/test --help` gives the
exit codes.

`scripts/worktree` and `scripts/pr` have no automated tests. Check a change
to either by hand, in a scratch clone with a bare repository as its origin
and a stand-in for `gh` on the path.

## End to end
- The area `e2e` is the whole app as deployed, tested from outside. It runs
  against local staging (`docs/deployment.md`), and has five parts:
  - `--deploy`: the staging check, the tests of `internal/stagingcheck`,
    which deploy the stack and check it as a whole.
  - `--browser`: real browsers, with Playwright, in `web/e2e/`: two
    rounds of a game (`docs/game-room.md`), with a player on each backend,
    and the tests of network faults, which cut
    one person's path to the site (`docs/live-state.md`, "Testing").
  - `--release`: the release test, `TestReleaseDeployVersions`, real
    deploys of versions, a rollback among them, each through its commit's
    own deployer started under the version's name, from a temporary
    repository made from the working tree. It runs only when named, and
    alone; at its end it deploys again the tag staging ran before. Its second deploy, an ordinary one that replaces both
    backends, is made under a game in play: two people, each on streams
    of their own, and two AI players. It checks that every stream is cut
    and back within two seconds, the game never stalls, every call is
    answered by a backend, no move is lost or made twice, enough moves
    are answered while old and new backends serve together, and no new
    backend takes a call before it is healthy.
  - `--publishing`: the other release tests, `TestRelease…` less the
    deploy test, of the scripts that build, publish, pull and list images
    and versions, against a real registry in a container on loopback. They
    use no staging: the part neither resets nor starts it. It runs only
    when named, and alone, at most four tests at once. A new test that
    deploys goes inside `TestReleaseDeployVersions`: one beside it would
    run under `--publishing`, with no staging.
  - `--monitoring`: the tests of monitoring (`docs/monitoring.md`), in
    `internal/stagingcheck` behind the build tag `monitoring`, named
    `TestMonitoring…`. They start monitoring beside local staging, check
    what reaches Loki, sign in to Grafana through the fake provider, check
    the site and Grafana's address with monitoring stopped, and at the end
    stop it and remove its volumes, as a run resets local staging's own
    data. The tests that need monitoring stopped are in
    `monitoringstopped_test.go`, which sorts last, so that a run brings
    monitoring up from nothing only once; each test still sets the state
    it needs, so any one runs alone. It runs only when named, and alone,
    one test at a time.
- `scripts/test e2e` runs the first two. It resets local staging and starts it with
  two backends from the working tree once, however many parts run, and
  leaves staging running. The staging check runs first: it redeploys the
  backends, and the browser test reads the tasks it left.
- It runs only when named: `scripts/test` leaves it out, because it replaces
  local staging and takes minutes. There is one local staging for the
  machine and a run resets it, so it runs locally as rarely and as late as
  possible, which keeps staging free for other streams:
  - only for a unit that changes `deploy/`, a Dockerfile,
    `scripts/staging` or `scripts/build-images`; any other unit leaves it
    to CI;
  - once, at the end of the unit, after the unit and integration tests
    pass;
  - while such a unit is developed, a single part, such as `--deploy`, may
    run when that is the only way to test a change. The full run is still
    made at the end.
- A run holds local staging from its reset to its end, with the run lock
  (`docs/deployment.md`, "The lock"): another run, or `scripts/staging`
  from any checkout, is refused meanwhile, naming the run. `--publishing`
  uses no staging and holds nothing.
- CI runs it on every change but one to documents and the Claude Code
  setup alone, which runs only `scripts/check-no-plans` and
  `scripts/check-doc-paths` (`.github/workflows/ci.yml`).
- CI's `release-test` job runs `--release`, and its `release-publishing`
  job `--publishing`, at the same time, on a push to `main` that changes
  code, and never on a pull request: they are slow, and a commit's images
  are published only once its run has passed both (`docs/public-environments.md`,
  "Publishing").
- CI's `monitoring` job runs `--monitoring` on a push to `main` that
  changes code, and never on a pull request. No other job needs it, and it
  is not a required check: monitoring is optional, and a fault in it, such
  as Docker Hub failing to serve an image, must not block a merge or a
  publish. A failure shows as a red job on `main` and stops nothing; it is
  fixed in a pull request of its own.
- CI builds the images once, in `staging-build`, and runs the first two
  parts at the same time from that build: `staging-deploy` runs `--deploy`
  and `staging-browser` runs `--browser`, each on a staging of its own.
  Neither builds an image: `scripts/build-images --check` fails the job if
  one is missing. The gate `staging` passes when all three have passed,
  and is a required check. From the start of the run to the gate passing
  the budget is about 3.5 minutes. A new slow test goes to `release-test`
  unless agreed otherwise.
- The browser tests need Chromium, installed once with
  `pnpm --dir web exec playwright install chromium`. When it fails, a trace
  of each page is left in the folder `test-results` of `web/`, which
  `pnpm --dir web exec playwright show-trace <file>` opens. A trace
  snapshots the page's markup only at each action, so a toast raised during
  a wait is missing from it; its screencast frames show it, and its network
  log holds each refused call's body.
- `scripts/test e2e --browser` prints nothing until it ends: add `-v` for
  each test's time, and `DEBUG=pw:api` to see how long each wait took.
  Tracing every test (`-- --trace on`) slows the run enough to hide a
  timing fault. The backends' logs (`docker logs --since`, on each
  backend's container) show when each stream opened and ended.
- A test reads the log of each container by itself, with `taskLogs` in
  `internal/stagingcheck` or `backendOf` in `web/e2e`, never with
  `docker service logs`: that can stop partway through one task's log
  without an error, so a line it lacks may still have been logged.
- The browser tests run at once, each on a worker of its own: each fault
  test of `networkFaults.spec.ts`, the two-backend file and
  `pages.spec.ts`, which visits the app's pages in every theme. Each fault test
  signs in its own people, since a worker runs `beforeAll` for itself, and
  a test shares no person or game with the others. Local staging sets
  `SIGN_IN_BURST` (`deploy/stack.local.yaml`) high enough that their
  sign-ins at once fit under the site's sign-in limit. No test on local
  staging exercises that limit, so the raised burst hides nothing a test
  would show. `scripts/test e2e --browser --
  --workers=1` gives a serial run.
- The browser tests fail when the site's content policy blocks anything on a
  page (`docs/web-app.md`, "The content policy"): `signIn` keeps what each
  person's browser reports in `violations`.
- The staging check's files begin with `//go:build staging`; the release
  test's with `//go:build staging && release`, so that `--deploy` leaves it
  out. The staging check's tests
  redeploy, so none runs in parallel, and each leaves two healthy backends
  on the tag it found. `TestReleaseDeployVersions`, the one release test
  that deploys, runs alone under `--release`. The others run under
  `--publishing`, in parallel, all but `TestReleasePullImages`, which
  stops its registry and wants its port to stay free; each has a registry
  and image tags of its own. A new release test that deploys goes inside
  `TestReleaseDeployVersions`, and `scripts/test` names that test in both
  parts, so a rename is made there too.
- These tests alone may wait on real time, because they watch real
  containers and a real browser. Each wait has a limit.

## Integration tests
- Run them with `scripts/test backend --integration`. It needs Docker: it
  starts the Postgres of `deploy/compose.yaml` if it is not running.
- Every run builds test databases of its own and applies the schema once,
  with the migration runner production uses. No test creates the schema.
- The run then plays one finished game, the fixture, into the template,
  with the code that stores every game, and keeps its rows in a schema of
  their own, `fixture`. The game tables and users start empty in every
  test database; a copy goes into them.
- Every checkout on the machine shares the one Postgres, and runs overlap.
  A run's databases are named `nommie_test_<slug>_<run>_<role>`: the
  checkout's slug (`docs/worktrees.md`), eight random characters for the
  run, and `template`, `shared` or twelve random characters for one test's
  copy. The run drops them as it exits, whether it passed, failed or was
  interrupted. `docs/worktrees.md` covers what a killed run leaves behind
  and the cap on how many a checkout may hold.
- A test gets its database from `internal/testdb`, by one question: does the
  code under test commit?
  - No: `testdb.Tx`, a transaction on a shared database, rolled back when the
    test ends.
  - Yes: `testdb.New`, a database of the test's own, copied from the migrated
    one. Racing connections and anything that must be seen from a second
    connection need this.
- Both connect as the restricted role the backend connects as,
  `nommie_app`, so a query that needs more rights fails here and not on
  staging. A test's own statement goes through `testdb.Owner`, a pool for
  the owner on a `testdb.New` database, when it changes the schema, a
  trigger included, writes `deploy_report`, `schema_record` or
  `goose_db_version`, or updates or deletes rows of `admin_audit`; the code
  under test never does. The fixture's schema is readable by every role.
- A role belongs to the whole server, which every checkout's runs share. A
  test that needs a role of its own gives it a random name and drops it when
  it ends; none touches `nommie_app` beyond what the migration step does.
- These tests run in parallel, so one must never depend on what another
  wrote: `testdb.Tx` hides a test's writes and `testdb.New` keeps them apart.
- No result is replayed from Go's test cache: a saved pass says nothing about
  the database as it is now.
- A test never looks at the server as a whole. A query of the server's own
  tables, such as its locks or its sessions, is narrowed to the test's
  database or to a session the test opened: other runs are on the same
  server.
- The run covers the packages that hold integration tests, and their unit
  tests run again with them, so a plain run, which runs both tiers, runs
  those unit tests twice.

- The stream test across two backends: a move made through one arrives on
  a stream held by the other. It is a Go integration test and needs no browser.

## Go
- The simulator's tests (`internal/simulator`, `cmd/simulator`) run only
  when their packages are named:
  `scripts/test backend --unit -- ./internal/simulator ./cmd/simulator`.
  The simulator is an offline tool, not part of the game, and its tests
  play many whole games. Run them after changing the simulator, or when its
  results are in doubt. Lint still checks their code on every run.
- Every run uses the race detector, except for `internal/engine`,
  `internal/ai` and `internal/ai/reckoner`, where it made the tests several
  times slower. Each of those packages and its tests start no goroutines,
  which a test in the package checks. Their tests may run in parallel, and
  nothing detects a race between them: they must share only values that
  are never changed.
- A file of integration tests begins with `//go:build integration`, so the
  unit run never compiles it and cannot touch a database.

## Property tests
- Each property runs 25 generated cases, set in `scripts/test`, not the
  library's 100. Every run draws fresh cases, so coverage builds up over the
  many runs made locally and in CI; one run need not be exhaustive.
- A failure prints the seed that reproduces it. It may come from a case no
  earlier run drew, and so appear in a change that did not cause it.
- Do not write a test that needs more cases to pass or to mean something.
  Where one case is costly, make each case cheaper; do not skip cases.
- For a deliberate deep run, pass a count:
  `scripts/test backend --unit -- -rapid.checks=2000 ./internal/engine`.

## Writing tests
- Tests are deterministic. Never wait on real time: no sleeps or delays.
  Control when asynchronous work progresses. The `e2e` area is the one
  exception (above).
- In the front end, let pending asynchronous work run with `settle()` from
  `web/src/test/fakeClock.ts`, not a zero timer: Node holds each timer for at
  least a millisecond, which adds up to seconds in a test of many steps.
- Assert on structure (types, codes, fields), not on message strings.
- Cover complex logic, edge cases and error paths.
- When behaviour changes, add or update the tests in the same change.
- A test that depends on time chooses its instants. None may rely on the
  clock moving forward between two changes.
- A test of a game served with a random seed never skips on a deal it does
  not suit: it advances the game until the situation it needs exists.
- A test that needs a finished game, or one at the start of a late round,
  but not the play that leads there, copies the fixture game with
  `storagetest.CopyFinished`, giving it its own players and times. One
  that needs a game a few moves on stores them with `storagetest.Advance`.
  Only the API's whole-game test plays a game from its start to its finish;
  another needs a reason its case cannot be shown by a copy or a short
  stretch. Checking every move is no such reason: a short stretch holds
  every kind of move and boundary.
- A check that is costly for each case, such as comparing every state of a
  whole game, runs over a few fixed seeds; cheap properties use generated
  games.
- Tests do not check how an AI player chooses its moves, or that it plays as
  its description says. They check what the game depends on: every move is
  legal, a game replays identically, and a faulty player cannot stop a
  game. How well or in what style it plays is judged with the simulator.

## Who writes the tests
- The `test-engineer` subagent writes every test that comes from a
  specification, worked examples and properties alike. A plan's acceptance
  criteria are a specification. It can write test files only, so a helper
  in another file or a fixture is the lead session's to write,
  and it changes an existing test only when that test is named to it. The
  lead session writes only tests of what no specification mentions, such as "a view is a
  copy", and tests that must sit inside a package: those of `cmd/server`,
  which is package `main`, and files such as `watch_internal_test.go`.
- After each run of the test engineer, check `git status` and the diff:
  nothing but new test files, and the tests named to it, should have
  changed. Its hooks block direct
  edits and commands only; a test it writes still runs with full access.
- Then plant faults in the code one at a time and confirm its tests catch
  them. A planted fault must still compile: one that leaves an import unused
  fails the build, which looks like the tests catching it. Run with a short
  `-timeout`: a fault that loses a wake-up makes a test hang until the
  run's limit, not fail by name. A fault no test catches is first a question
  about the code: it may be no fault at all.
