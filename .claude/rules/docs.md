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

Everywhere, `docs/setup/` included: a trap learned the hard way goes, in
order of preference, into a check (a lint rule or a test), a comment where
the edit is made, or a rules file in `.claude/rules/` scoped by `paths` to
its area. A rules file holds only traps with no single place in the code, at
most about a dozen of them.
