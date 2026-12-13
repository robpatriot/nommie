# 28. People, agents and CI run the checks through the same scripts

Status: accepted, on 2026-12-13

## Context
Tests, lint, code generation and the vulnerability checks are run by
people at a terminal, by coding agents and by CI. If each runs them its
own way, a change can pass in one place and fail in another.

## Decision
- A task with real logic is a script in `scripts/`. `scripts/test` is the
  one way to run tests, and `scripts/lint`, `scripts/generate` and
  `scripts/vuln` are the one way to do what each names.
- `just` is a menu of short named commands over them and holds no logic
  of its own.
- CI calls the same scripts.
- The version of every tool is pinned in the repository, and a script
  refuses to run a linter or generator of another version.

## Alternatives rejected
- **Logic in the task runner or in the CI workflow.** Each would be a
  second definition of a check.
- **Calling `go test` or `vitest` directly.** The scripts choose the
  scopes, the build tags and the databases, and a direct call leaves
  those out.

## Consequences
- A check that passes locally passes in CI, short of a difference
  between the machines.
- A new check is added to a script, and CI gains it without a change to
  the workflow.
- An agent is told one command for each task, not a description of one.
