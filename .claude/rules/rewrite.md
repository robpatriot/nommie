# Rewrite from Rust (temporary)

Delete this file once the Go version has superseded the Rust one.

- The old Rust implementation is in a separate repo, cloned at `../nommie-v2`.
- It is the reference for behaviour to preserve, not a style to copy. Do not
  translate it line by line. Where behaviour is unclear, ask.
- Its front end is being replaced entirely. Do not carry anything over from it.
- The decisions for the rewrite are in `docs/rewrite/decisions.md`. It is the
  authority on what to build. A change that contradicts a decision updates the
  decision in the same change.
- `docs/rewrite/v2-reference/` describes the Rust version. It is background,
  not instruction.
