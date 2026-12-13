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

- Adding a dependency: D-45.

The decisions on the architecture, the engine, storage, the API,
connections and sign-in have moved. Read instead "What it is built with"
and "Ideas the code is built on" in `docs/architecture.md`, and the topic
document of the area in hand, which that file lists: `docs/storage.md`
before working in storage, and `docs/api.md`, under "Errors", before
returning an error. Records 5 to 26 in `docs/adr/` give the reasons.
