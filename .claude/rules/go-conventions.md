---
paths: "**/*.go"
---
# Go conventions

## Decided elsewhere

`docs/rewrite/decisions.md` is the authority for these. Read the decision
before working in its area.

- Stack and libraries: D-04. Adding a dependency: D-45.
- The engine is pure, and no other package implements a game rule: D-12.
- One struct per phase, named types for seat and player id: D-13.
- Views and hidden information: D-14.
- SQL, the loader and who opens transactions: D-15 to D-17.
- The one error type, its codes and the single interceptor: D-20.

## Errors

- Wrap an error passed up the stack with what was being done:
  `fmt.Errorf("loading game %d: %w", id, err)`. Use `%w`, lower case, no
  trailing punctuation and no "failed to".
- Create the D-20 error type only where the meaning is known. Wrap everything
  else; the interceptor classifies it as internal.

## Interfaces

- Define an interface in the package that uses it, with only the methods that
  package calls.
- Add an interface only when a second implementation or a test fake needs it.
- Constructors return the concrete type.
- The sealed interfaces in the engine (D-13) are the exception: they stand in
  for sum types and live with their implementations.

## Context

- `ctx context.Context` is the first parameter of every function that does
  I/O. Pass it on; never store it in a long-lived struct.
- Pure code takes no context: the engine, the AI toolkit.
- `context.Background()` appears only in `main`, in tests, and where a
  background task is deliberately started. Never inside a request path.

## Time

- Call the `time` package directly. Tests fake it with `testing/synctest`. Do
  not add a clock interface.
- Where a decision depends on the current time, take the instant as a
  `time.Time` parameter; the caller reads `time.Now()` once at the edge.
  `synctest` cannot fake time for a test that uses a real database, so this is
  how those tests control it.
- SQL does not call `now()` to decide anything; the instant is a query
  parameter. `now()` as a default for a record-keeping column is fine.

## Goroutines

- Every goroutine has an owner that waits for it (`sync.WaitGroup` or
  `errgroup`) and a context that stops it. No bare `go f()`.
- Every background task recovers from a panic at its top and logs it. A panic
  outside a request handler otherwise ends the process.

## State and wiring

- No package-level variables that change. Constants, fixed tables and sentinel
  errors are fine.
- No `init()` that does work. Importing a package has no side effects.
- A type receives its dependencies through its constructor, the logger
  included. `main` builds everything. No dependency-injection framework.
- Only the configuration loader reads the environment (D-44).

## Packages

- Name a package for what it provides: short, lower case, one word where
  possible.
- No `util`, `common`, `helpers`, `shared`, `misc` or `types`. A helper lives
  unexported in the package that uses it, or in a package named for its
  subject.
- Do not repeat the package name in its contents: `engine.State`, not
  `engine.EngineState`.
