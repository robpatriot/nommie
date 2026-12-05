# Testing

Run everything through `scripts/test`. `scripts/test --help` lists the scopes.

To run part of a suite, name the area and put the runner's arguments after
`--`:

```
scripts/test backend -- -count=1 -run TestName ./internal/engine
scripts/test frontend -- src/App.test.tsx
```

Go caches passing results; add `-count=1` to force a run or to time one.

## Tiers
- Unit: no network, database or filesystem. Runs in seconds. The default.
- Integration: uses a real database or services.
- End to end: the whole app driven through the browser.

A scope with no runner yet exits 3; `scripts/test --help` gives the exit codes.

## Go
- Every run uses the race detector, except for `internal/engine`, where it
  made the tests several times slower. That package and its tests start no
  goroutines, which a test in the package checks. Its tests may run in
  parallel, and nothing detects a race between them: they must share only
  values that are never changed.
- A file of integration tests begins with `//go:build integration`, so the
  unit run never compiles it and cannot touch a database.

## Writing tests
- Tests are deterministic. Never wait on real time: no sleeps or delays.
  Control when asynchronous work progresses.
- Assert on structure (types, codes, fields), not on message strings.
- Cover complex logic, edge cases and error paths.
- When behaviour changes, add or update the tests in the same change.
