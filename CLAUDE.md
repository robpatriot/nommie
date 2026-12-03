# Nommie

<!-- SLOT (pass 2): project shape: back end, front end, how they communicate -->

## How we work
- Plan before coding. Propose the approach and wait for approval.
- Ask when a decision is unclear. Do not assume.
- One task, one branch. Commit when the task is complete.
- Finish a set of edits before running tests.
- Run tests only through `scripts/test` (`scripts/test --help` lists scopes).
- At the end of a unit of work, request the `code-reviewer` subagent. Give it
  the task's intent and the branch, not your reasoning.
- Planning, design and implementation stay in the main session.

## Code changes
- Keep changes scoped to the goal. No unrelated refactors or cosmetic churn.
- No legacy or compatibility shims. Change the callers instead.
- Comments explain rationale, invariants and non-obvious behaviour only. No
  plans, change history or prompt leftovers.

## Old Rust code
Lives in a separate repo, cloned at `../nommie-v2`. Its front end is being
replaced entirely; do not carry anything over from it.
Reference for behaviour to preserve, not a style to copy. Do not translate it
line by line. Where behaviour is unclear, ask.

## Conventions
Go: `.claude/rules/go-conventions.md` (loads automatically with Go files).

## Testing
Tier definitions and rules for writing tests: `docs/testing.md`.

## Architecture
- Logs never contain raw personal data. Mask or hash emails and external
  account IDs.
- Until go-live the database schema is defined from scratch in one place. Edit
  it directly; do not add sequential migrations.
<!-- More once code exists -->

## Gotchas
<!-- Grows only from real mistakes -->
