---
paths: "docs/**/*.md"
---
# Documentation rules

Apply to everything under `docs/` except `docs/setup/`, `docs/rewrite/` and
`docs/adr/`, whose own `README.md` holds its rules.
`docs/rewrite/` is temporary: it is deleted once the Go version has superseded
the Rust one.

- A document describes one topic: how it works in the codebase now, or,
  in a document of its own, what may be built later. No history.
- One topic per document. Link to other documents; do not repeat them.
- When a code change makes a document wrong, fix the document in the same change.
- Keep documents short and dense. Include code only where it clarifies an
  interface, invariant or data structure.

Everywhere, `docs/setup/` included:

- An edit leaves no trace of itself. Remove a finished item instead of
  marking it done, and write what is true now without "no longer", "now",
  "moved to" or a note of what changed. Git keeps the history.
- A trap learned the hard way goes, in order of preference, into a check
  (a lint rule or a test), a comment where the edit is made, or a rules
  file in `.claude/rules/` scoped by `paths` to its area. A rules file
  holds only traps with no single place in the code, at most about a dozen
  of them.

`docs/setup/` files hold the present state of a track, what comes next, the
open points and the latest measurements. They keep no record of what was
built or tried: that is the code, the git history or an ADR. An option
rejected that is not to be reopened without asking is an open point, and
stays.
