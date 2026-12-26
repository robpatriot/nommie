---
paths: "docs/**/*.md"
---
# Documentation rules

Apply to everything under `docs/` except `docs/adr/`, whose own
`README.md` holds its rules, and the open-work files.

- A document holds only what no single place in the code can: how several
  files fit together, a reason, a trap, a specification that tests are
  written from, or a step done by hand. What a comment, a definition, a
  script's `--help` or an ADR says is left there. What one place in the
  code can hold goes in a comment there instead.
- Do not describe what a screen shows or what a function does. A new
  feature needs no document or section of its own unless it has something
  from the list above.
- One topic per document, and no history. Link to other documents; do not
  repeat them.
- Keep documents short and dense. Include code only where it clarifies an
  interface, invariant or data structure.

Everywhere, the open-work files included:

- An edit leaves no trace of itself. Remove a finished item instead of
  marking it done, and write what is true now without "no longer", "now",
  "moved to" or a note of what changed. Git keeps the history.
- A trap learned the hard way goes, in order of preference, into a check
  (a lint rule or a test), a comment where the edit is made, or a rules
  file in `.claude/rules/` scoped by `paths` to its area. A rules file
  holds only traps with no single place in the code, at most about a dozen
  of them.

The open-work files, `docs/open-work.md`, `docs/open-work-ai.md` and
`docs/open-work-monitoring.md`, hold what comes next, the open points
and the latest measurements. They keep no record of what was built or
tried: that is the code, the git history or an ADR. An option rejected that
is not to be reopened without asking is an open point, and stays, unless
the document of its topic keeps it.
