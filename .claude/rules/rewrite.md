# Rewrite from Rust (temporary)

Delete this file once the Go version has superseded the Rust one.

- The old Rust implementation is in a separate repo, cloned at `../nommie-v2`.
- It is the reference for behaviour to preserve, not a style to copy. Do not
  translate it line by line. Where behaviour is unclear, ask.
- Its front end is being replaced entirely. Do not carry anything over from it.
- What to build is recorded in `docs/adr/` (lasting choices) and in the topic
  documents under `docs/`. A change that contradicts either updates it in the
  same change.
- Code, configuration and permanent documents never cite a decision or an
  open item, by number or by path: `docs/rewrite/` is deleted with this file.
  Write a comment that stands on its own. State the rule itself only where
  the code does not show it, and then in a sentence. Only this file and
  `docs/setup/` may cite them.
- `docs/rewrite/v2-reference/` describes the Rust version. It is background,
  not instruction.
