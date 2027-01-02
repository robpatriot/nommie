# Testing

Run everything through `scripts/test`: `--help` lists the scopes, what each
needs and how to pass arguments to the runner.

```
scripts/test backend --unit -- -count=1 -run TestName ./internal/engine
scripts/test frontend --unit -- src/app/app.test.tsx
```

Go caches passing unit results; add `-count=1` to force a run or to time one.
Integration tests always run.

## Tiers

- **Unit** (`--unit`): no network, database or filesystem. Runs in seconds.
  The script tests (`internal/deployscripts`) are the exception. They run the
  deployer's program and the scripts against temporary folders and git repositories, with a
  stand-in on `PATH` where one would call the Docker daemon. They need
  the Docker CLI with its Compose plugin, which render the stacks and
  monitoring, but no running Docker. They copy each script with
  `os.ReadFile`, since Go's test cache notices a change only to files the test
  itself opens. Where a script asks the deployer's program, the test binary
  answers, started under the name `deployer`: nothing is compiled during a
  test, and the cache sees a change to the program.
- **Integration** (`--integration`): the area against real neighbours, such as
  the server against a real Postgres. It needs Docker.
- **End to end** (`scripts/test e2e`): the whole app as deployed, tested from
  outside.

`scripts/worktree` and `scripts/pr` have no automated tests. Check a change
to either by hand, in a scratch clone with a bare repository as its origin
and a stand-in for `gh` on the path.

## End to end

It replaces local staging, of which the machine has one, so it runs only when
named, as rarely and as late as possible; `CLAUDE.md` says when. Its parts:

| Part | What it tests | On CI |
|---|---|---|
| `--deploy` | The staging check: the stack as deployed, in `internal/stagingcheck`, build tag `staging` | Every change to code |
| `--browser` | Real browsers with Playwright, in `web/e2e`: play across two backends, network faults, and every page in every theme | Every change to code |
| `--release` | `TestReleaseDeployVersions` alone, build tags `staging` and `release`: deploys of versions, a rollback among them, one of them under a game in play | A push to `main`, before images are published |
| `--publishing` | The other `TestRelease…` tests: the scripts that build, publish, pull and list images and versions, against registries of their own, with no staging | The same |
| `--monitoring` | `TestMonitoring…`, build tag `monitoring`: monitoring beside local staging | A push to `main`; a failure stops nothing, and is fixed in a pull request of its own |

- From the start of a CI run to the `staging` check passing, the budget is
  about 3.5 minutes. A new slow test goes to `--release` or `--publishing`
  unless agreed otherwise.
- **A new release test that deploys goes inside `TestReleaseDeployVersions`:**
  one beside it would run under `--publishing`, with no staging.
  `scripts/test` names that test in both parts, so a rename is made there too.
- The staging check's tests redeploy, so none runs in parallel, and each
  leaves two healthy backends on the tag it found. The browser tests read the
  tasks it left, so it runs first.
- The monitoring tests that need monitoring stopped are in
  `monitoringstopped_test.go`, which sorts last, so that a run brings
  monitoring up from nothing only once. Each test still sets the state it
  needs, so any one runs alone.
- **The browser tests run at once,** so a test shares no person or game with
  another and signs in its own people. Local staging's `SIGN_IN_BURST` is
  raised to let those sign-ins through together. The tests fail when the
  site's content policy blocks anything on a page (`docs/web-app.md`, "The
  content policy").
- These tests alone may wait on real time, because they watch real
  containers and a real browser. Each wait has a limit.
- A test reads the log of each container by itself, with `taskLogs` in
  `internal/stagingcheck` or `backendOf` in `web/e2e`, never with
  `docker service logs`: that can stop partway through one task's log
  without an error, so a line it lacks may still have been logged.

**When a browser test fails:**

- Chromium is installed once with
  `pnpm --dir web exec playwright install chromium`.
- A trace of each page is left in the folder `test-results` of `web/`, which
  `pnpm --dir web exec playwright show-trace <file>` opens. A trace
  snapshots the page's markup only at each action, so a toast raised during
  a wait is missing from it; its screencast frames show it, and its network
  log holds each refused call's body.
- `-v` prints each test's time, and `DEBUG=pw:api` how long each wait took.
  Tracing every test (`-- --trace on`) slows the run enough to hide a
  timing fault. `-- --workers=1` gives a serial run. The backends' logs show
  when each stream opened and ended.

## Integration tests

- Every run builds test databases of its own, with the migration runner
  production uses, and drops them as it exits (`docs/worktrees.md` covers
  what a killed run leaves behind). No test creates the schema.
- The run then plays one finished game, the fixture, and keeps its rows in a
  schema of their own, `fixture`. The game tables and users start empty in
  every test database.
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
- A test never looks at the server as a whole. A query of the server's own
  tables, such as its locks or its sessions, is narrowed to the test's
  database or to a session the test opened: other runs are on the same
  server.
- A file of integration tests begins with `//go:build integration`, so the
  unit run never compiles it and cannot touch a database.

## Go

- The simulator's tests (`internal/simulator`, `cmd/simulator`) run only
  when their packages are named. Run them after changing the simulator, or
  when its results are in doubt.
- Every run uses the race detector, except for `internal/engine` and
  `internal/ai`, where it made the tests several times slower. Neither those
  packages nor the players below `internal/ai` start a goroutine, in code or
  in tests, which a test in each of the two checks. Their tests may run in
  parallel, and nothing detects a race between them: they must share only
  values that are never changed.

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

## What earns a test
Every test is code to maintain, so each needs a reason to exist.

**When it is unclear whether a test is worth having, ask.** Neither add nor
delete it on a guess: say what it protects, what else would catch the
fault, and which way you lean. Put such cases together, grouped by kind. An
answer that settles a kind of test is added to the list below.

- **Tested in full:** behaviour whose failure would
  - lose or corrupt stored data;
  - breach security or privacy;
  - break the rules of the game;
  - leave a deployment broken or hard to recover.
- **Everything else** gets one test that it works and one of its most
  important refusal, if it has one. The order of refusals, variations of an
  input, and the same check in every phase or on every screen get none.
- **A rule is tested once, in the layer that decides it.** A layer above
  tests only what it adds. For the API that is the translation to and from
  the wire, who may call, and what is announced, by tests that cover every
  call at once where they can. A rule of `internal/nametext`, the engine or
  the game service is not proved again through the API.
  Who may open a private game is such a rule. The API tests that a refusal
  reaches the caller without the code, on a call and on a stream, and who is
  sent the code.
  The `--publishing` tests count as a layer: they run only on `main`, but
  before any image is published, so what they cover is not tested again in
  `internal/deployscripts`.
  The staging check counts too, but for some rules that it leaves to
  `internal/deployscripts`, whose tests are the only ones of them: that a
  deploy is refused over missing values or images, that `resume` is refused
  with no stack, that monitoring's `down` removes no volume
  (`TestMonitoringDownRemovesNoVolume`) and refuses `--volumes`
  (`TestProgramWrongArguments`), and that `logs` passes its arguments on
  (`TestMonitoringLogsPassesItsArgumentsOn`).
- **The simulator's figures** decide which change to an AI player is kept,
  and a wrong one is silent. Each figure keeps its one strongest test, and
  each guard against comparing unlike or invalid runs keeps one case.
- **The schema's own rules** get one refused row for each uniqueness rule, and
  for the checks of a card's form, a trump stored whole, an AI seat's name and
  version, the deploy hold and the schema record. The rest, such as a range, a
  length, a foreign key or a column that must not be null, get none: a test of
  one only repeats the schema.
- **Each reason `storage.Load` refuses a damaged game** gets one case, not one
  in every phase.
- **Limits on calls and streams** get one test of each limit, one of each way
  a place in it is freed, and one that a refusal costs no query.
- **The rules every stream shares** are tested on `liveness.Follow` and
  `liveness.Read`, and not again through each stream. Each stream keeps one
  test that it says truly whether it sent something, and for each of its
  reads one that it waits for a permit and one that it is cut when it hangs.
  What a stream decides about recovering is tested in full, since one that
  does not recover leaves a page stale. The game's stream and the user's each
  keep a test of random sequences too: a fault may need an unusual order of
  lost announcements, wake-ups and silences.
- **An AI player's judgement** gets no test: what it thinks a card or a hand
  is worth, the chances it works out, the deals it samples, its settings and
  its version. That includes what the simulator prints of them
  (`DealWorth`). One test plays every personality through a whole game, and
  the simulator shows how well each plays.
- **The AI players' toolkit** states facts that every player relies on, and a
  wrong one only looks like weak play. Each kind of fact gets one light test,
  of examples worked by hand.
- **That an AI player's move is not asked for needlessly** gets one test: one
  asked for too often does no harm.
- **The lobby's cap and totals** get one test, and one that a game left out of
  the lists sends them again when it moves a total.
- **Log lines for the operator** get one test. Every test that a log holds no
  personal data stays: that is privacy.
- **Tools for development alone**, `scripts/staging` and its run lock, get one
  test that each part works and one refusal: a fault costs a clash or a
  rebuild on one machine, never a live site.
- **The image scan and its ignore file** get one fault for each rule of an
  entry, not one for each way of writing it: an entry that covers too much
  hides a vulnerability.
- **A deploy's report and `status`** inform the operator and no deploy depends
  on them, so they fall under "everything else". Every test that they keep
  personal data out of a log or a command line stays.
- **A game that nobody can move** breaks the rules of the game, so an AI
  player's turn that could stall is tested in full.
- **A setting that `scripts/check-environments` requires of a file** is read
  again from a running container only where Docker could ignore it, as
  `docker stack deploy` does with what it does not support.
- **Monitoring** gets one test that each part works, and in full what guards
  the logs it holds: who can reach them, and that `down` keeps them.
- **Front-end code that several pages share**, such as a paged list or a
  retry, is tested on one page or by itself. Each other page gets one test
  that it uses it.
- **Where the focus goes after an action** gets one test for each piece of
  shared code that moves it, not one for each page or way of arriving.
- **Wording and languages:** `web/src/i18n/messages.test.ts` checks that every
  language has every message. No test pins a message's wording or repeats a
  screen in each language.
- **A save whose answer was lost**, shown as saved because the server holds
  it, gets one test for each piece of code that decides it.
- **Actions that one function runs**, such as a room's buttons, get one test
  each of what they send. What the function does with every one of them, such as
  taking one press only or saying that it failed, is tested on one.
- **Whether a button shows** gets one test for each button, of who sees it and
  who does not: the server refuses the call whatever the page shows.
- **Spoken announcements** get one test for each kind of event, and tests of
  when they are said, of moves that were missed and that they never say what a
  hold still hides.
- **Look and position** get no test, except:
  - what a screen reader is told;
  - what would make the table unplayable: a card with no place, something
    outside the table's area, or one part over another;
  - that text and symbols stand out from what is behind them, in every theme
    and scheme, which is easily missed by eye.
- Extend or replace a test before adding one beside it. A change that makes
  a test surplus deletes it.
- A fault that got past the tests may earn one, if it could return and
  matters enough. This is how a gap is filled: not by guessing ahead.

## Writing tests
- Tests are deterministic. Never wait on real time: no sleeps or delays.
  Control when asynchronous work progresses. The `e2e` area is the one
  exception (above).
- In the front end, let pending asynchronous work run with `settle()` from
  `web/src/test/fakeClock.ts`, not a zero timer: Node holds each timer for at
  least a millisecond, which adds up to seconds in a test of many steps.
- A parallel test sends its requests through a transport of its own, never
  through `http.DefaultTransport`, which a bare `http.Client` uses. Any
  `httptest.Server` that closes also closes that transport's idle
  connections, and an answer with no body arriving on one is lost.
- A test that needs an address where nothing listens uses `127.0.0.1:1`, not
  the port of a server it closed: another test's server may be given it.
- Assert on structure (types, codes, fields), not on message strings.
- When behaviour changes, change or delete its tests in the same change, and
  add one only as "What earns a test" says.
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
  criteria are a specification; they say what is correct, and "What earns a
  test" says which of them get a test. It can write test files only, so a
  helper in another file or a fixture is the lead session's to write, and it
  changes an existing test only when that test is named to it. The
  lead session writes only tests of what no specification mentions, such as "a view is a
  copy", and tests that must sit inside a package: those of `cmd/server`,
  which is package `main`, and files such as `watch_internal_test.go`.
- After each run of the test engineer, check `git status` and the diff:
  nothing but new test files, and the tests named to it, should have
  changed. Its hooks block direct
  edits and commands only; a test it writes still runs with full access.
- Then plant faults in the code one at a time, only in behaviour that is
  tested in full, and confirm its tests catch them. A planted fault must
  still compile: one that leaves an import unused fails the build, which
  looks like the tests catching it. Run with a short `-timeout`: a fault that loses a wake-up makes a test hang until the
  run's limit, not fail by name. A fault no test catches is first a question
  about the code: it may be no fault at all.
