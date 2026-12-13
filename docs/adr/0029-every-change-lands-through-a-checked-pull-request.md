# 29. Every change reaches the main branch through a pull request that passed the checks

Status: accepted, on 2026-12-13

## Context
The repository has one maintainer, and much of its code is written by
coding agents, several of them at once in parallel streams. The version
this one replaces had no CI: its only gate was a local hook, which ran
no tests.

## Decision
- CI was set up before any feature code, and each check is added in the
  change that introduces what it checks.
- The main branch is protected on GitHub. Nothing is pushed to it
  directly. A change needs a pull request whose checks pass, and nobody
  is exempt, the owner included.
- No approving review is required. The maintainer reviews a change
  before it is committed, as a diff in the working tree, and that is the
  human check.
- A branch must be up to date with the main branch before it merges.
- Squash is the only way to merge, and a branch is deleted when its
  pull request merges.

## Alternatives rejected
- **A local hook as the only gate.** It is skipped easily and says
  nothing about what was pushed.
- **A required reviewer on GitHub.** There is one maintainer, who has
  already read the change.
- **Merging a branch that is behind.** Two changes from parallel streams
  can each pass and fail together. Requiring the branch up to date makes
  the checks run on the combination.

## Consequences
- Nothing reaches the main branch unchecked, and each change has a
  record that can be read.
- Working alone costs one more step for every change.
- Git cannot tell that a branch was merged by squash, so cleaning up
  after a merge asks GitHub.
- A branch that falls behind must have the main branch merged into it
  before it can land, which runs the checks again.
- In an emergency the protection is turned off and on again by hand.
