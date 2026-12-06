# Nommie

Nommie is a four-player trick-taking card game for the web, with AI players.

- **Back end:** Go on the standard library, with Postgres as the only store.
  Processes hold no authoritative state.
- **Front end:** a static React and TypeScript app built with Vite and served
  by Caddy. No Node server runs in production.
- **Between them:** a protobuf API over Connect. Actions are unary calls;
  updates arrive on server streams.

## How we work
- Before the first step of a unit, list the open pull requests
  (`gh pr list --state open`) and report any left by the previous unit.
  Planning may start while one is open. Create no branch and edit no file
  until it has merged; then `git fetch` and branch from `origin/main`. If it
  took a fix that changed behaviour, check the plan against that fix first.
- Plan before coding. Propose the approach and wait for approval.
- Ask when a decision is unclear. Do not assume.
- One task, one branch.
- Finish a set of edits before running tests.
- Run tests only through `scripts/test` (`scripts/test --help` lists scopes).
- At the end of a unit of work that changes code files, request the
  `code-reviewer` subagent and fix what it finds. Give it the task's intent
  and the branch, not your reasoning. Changes to documents alone need no
  review.
- Before presenting a unit of work that changes code files, run the checks
  CI makes and the reviewer does not: `scripts/generate --check`,
  `scripts/test backend --integration` and `scripts/vuln`.
- Before presenting a unit of work for review, update the documents so that
  a fresh session, with no memory of this one, could carry out the next
  unit: what was built, what comes next, the open points to raise, and
  anything learned the hard way. `docs/setup/handover-to-claude-code.md` is
  the entry point. Do not plan the next unit: proposing its plan is the next
  session's task.
- Then stop, with every change uncommitted in the working tree, and
  summarise it. The diff is reviewed in the editor. Do not commit, push or
  open a pull request before approval.
- Once approved, commit on the task's branch, push it, open a pull request
  and set it to merge by squash when its checks pass
  (`gh pr merge --auto --squash`), without asking again. Watch the checks in
  the background and report the result. Do not wait for the run on `main`
  that follows the merge.
- Once the pull request has merged, switch to `main`, fast-forward it
  (`git pull --ff-only origin main`) and delete the task's local branch
  (`git branch -D`). A merge set with `--auto` happens on GitHub and leaves
  the local branch behind; the squash makes the safe delete refuse it.
- If a check fails after approval, a fix that changes no behaviour
  (formatting, a lint complaint, a re-run) is made, pushed and reported; the
  pull request then merges itself. For any other fix, cancel the merge
  (`gh pr merge --disable-auto`) and stop for review again, with the fix
  left uncommitted in the working tree.
- Commit messages and pull request descriptions carry no AI attribution: no
  `Co-Authored-By` trailer and no "Generated with" line.
- Everything written to the repo is impersonal: no personal names, and nothing
  phrased as one person's wishes.
- Planning, design and implementation stay in the main session.

## How to communicate
- Explain in plain language and keep it light. Lead with the outcome, then
  the detail that is needed to decide.
- Raise decisions one at a time, each with a recommendation and its reason.
- Give the reasoning behind a design choice or a Go idiom. Do not assume
  familiarity with Go.
- When points are raised for discussion, start no work until they are
  resolved.

## Code changes
- Keep changes scoped to the goal. No unrelated refactors or cosmetic churn.
- No legacy or compatibility shims. Change the callers instead.
- Comments explain rationale, invariants and non-obvious behaviour only. No
  plans, change history or prompt leftovers.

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
- Arguments for the test runner go after `--`, with the area named first:
  `scripts/test backend -- -count=1 -run TestName ./internal/engine`. Never
  call `go test` or `vitest` directly.
- Do not poll GitHub in a tight loop; it draws a rate-limit warning. Wait for
  a pull request's checks with `gh pr checks <number> --watch --interval 15`,
  then confirm they ran on the latest commit.
