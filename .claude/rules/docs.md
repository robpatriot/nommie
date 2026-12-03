---
paths: "docs/**/*.md"
---
# Documentation rules

Apply to everything under `docs/` except `docs/setup/` and `docs/rewrite/`.
`docs/rewrite/` is temporary: it is deleted once the Go version has superseded
the Rust one.

- A document describes how one topic works in the codebase now. No plans,
  history or roadmap.
- One topic per document. Link to other documents; do not repeat them.
- When a code change makes a document wrong, fix the document in the same change.
- Keep documents short and dense. Include code only where it clarifies an
  interface, invariant or data structure.
