# Testing

Run everything through `scripts/test`. `scripts/test --help` lists the scopes.

To run part of a suite, name the area and put the runner's arguments after
`--`:

```
scripts/test backend -- -count=1 -run TestName ./internal/engine
scripts/test frontend -- src/App.test.tsx
```

Go caches passing unit results; add `-count=1` to force a run or to time one.
Integration tests always run.

A run prints one line when it passes, and only the failing tests when it does
not. Add `--verbose` to see every test and all the runner prints:
`scripts/test backend --verbose`. Go's packages run in batches at once, so
its output arrives a batch at a time, as each batch ends.

## Tiers
- Unit: no network, database or filesystem. Runs in seconds. The default.
- Integration: uses a real database or services.
- End to end: the whole app driven through the browser.

A scope with no runner yet exits 3; `scripts/test --help` gives the exit codes.

## The staging check
- `scripts/test staging --integration` checks local staging as a whole
  (`docs/staging.md`). It resets local staging, starts it with two backends
  from the working tree, runs the tests of `internal/stagingcheck` and
  leaves staging running. The `staging` area has this tier alone.
- It runs only when named: `scripts/test` and `scripts/test --all-tiers`
  leave it out, because it replaces local staging and takes minutes. CI runs
  it on every change.
- Its files begin with `//go:build staging`. Its tests redeploy, so none
  runs in parallel, and each leaves two healthy backends on the tag it
  found.
- They alone may wait on real time, because they watch real containers.
  Each wait polls with a limit.

## Integration tests
- Run them with `scripts/test backend --integration`. It needs Docker: it
  starts the Postgres of `deploy/compose.yaml` if it is not running.
- Every run builds test databases of its own and applies the schema once,
  with the migration runner production uses. No test creates the schema.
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
- These tests run in parallel, so one must never depend on what another
  wrote: `testdb.Tx` hides a test's writes and `testdb.New` keeps them apart.
- No result is replayed from Go's test cache: a saved pass says nothing about
  the database as it is now.
- A test never looks at the server as a whole. A query of the server's own
  tables, such as its locks or its sessions, is narrowed to the test's
  database or to a session the test opened: other runs are on the same
  server.
- The run covers the packages that hold integration tests, and their unit
  tests run again with them.

## Go
- Every run uses the race detector, except for `internal/engine`, where it
  made the tests several times slower. That package and its tests start no
  goroutines, which a test in the package checks. Its tests may run in
  parallel, and nothing detects a race between them: they must share only
  values that are never changed.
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
  `scripts/test backend -- -rapid.checks=2000 ./internal/engine`.

## Writing tests
- Tests are deterministic. Never wait on real time: no sleeps or delays.
  Control when asynchronous work progresses. The staging check is the one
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
- A test that needs a game late in play or finished, but not the play
  that leads there, stores the moves directly with
  `storagetest.Advance`. Only the API's whole-game test plays every round
  through the service or the API.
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
  in another file or a fixture is the implementation session's to write,
  and it changes an existing test only when that test is named to it. The
  implementation session writes only tests of what no specification mentions, such as "a view is a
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
