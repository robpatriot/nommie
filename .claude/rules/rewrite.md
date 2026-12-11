# Rewrite from Rust (temporary)

Delete this file once the Go version has superseded the Rust one.

- The old Rust implementation is in a separate repo, cloned at `../nommie-v2`.
- It is the reference for behaviour to preserve, not a style to copy. Do not
  translate it line by line. Where behaviour is unclear, ask.
- Its front end is being replaced entirely. Do not carry anything over from it.
- The decisions for the rewrite are in `docs/rewrite/decisions.md`. It is the
  authority on what to build. A change that contradicts a decision updates the
  decision in the same change.
- A new decision of lasting significance is recorded in `docs/adr/`, not
  added to `decisions.md`. `decisions.md` still changes when a change
  contradicts it.
- Code, configuration and permanent documents never cite a decision or an
  open item, by number or by path: `docs/rewrite/` is deleted with this file.
  Write a comment that stands on its own. State the rule itself only where
  the code does not show it, and then in a sentence. Only this file and
  `docs/setup/` may cite them.
- `docs/rewrite/v2-reference/` describes the Rust version. It is background,
  not instruction.

## Decisions to read before working in Go

Read the decision before working in its area.

- Stack and libraries: D-04. Adding a dependency: D-45.
- The engine is pure, and no other package implements a game rule: D-12.
- One struct per phase, named types for seat and player id: D-13.
- Views and hidden information: D-14.
- SQL, the loader and who opens transactions: D-15 to D-17.
- The one error type, its codes and the single interceptor: D-20.
