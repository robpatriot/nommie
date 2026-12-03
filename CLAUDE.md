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

## Old Rust code
<!-- SLOT (pass 2): path -->
Reference for behaviour to preserve, not a style to copy. Do not translate it
line by line. Where behaviour is unclear, ask.

## Conventions
Go: `.claude/rules/go-conventions.md` (loads automatically with Go files).

## Testing
Tier definitions: `docs/testing.md`.

## Architecture
<!-- Filled once code exists -->

## Gotchas
<!-- Grows only from real mistakes -->
