---
paths: "/plans/**"
---
# Plans

A plan is the whole handover from design to implementation, written for an
implementer who has seen none of the design discussion. One plan for each unit of work, at
`plans/<branch>.md`.

## What a plan holds

Under these headings, in this order:

- **Goal:** what the unit is for, in a few sentences.
- **Acceptance criteria:** each one a behaviour that a test or a named check
  could show. The test engineer writes the tests from these, so a criterion
  that needs the code read to be understood is not finished. Not every
  criterion gets a test: "What earns a test" in `docs/testing.md` decides.
- **Decisions:** each with its reason and the alternatives rejected. Mark
  with "ADR" each one that `docs/adr/README.md` says deserves a record. A
  decision that changes a merged record is marked "ADR, amends record N" or
  "ADR, supersedes record N", as that file says.
- **Affected:** the files and areas that change, in two parts.
  - **Binding:** what is built as written: the interfaces other code or a
    caller sees, the behaviour, and what must not change.
  - **Suggested shape:** the code and layout the design proposes. It was
    written from reading the code, and none of it has been compiled or run.
- **Open questions:** what is not settled. The implementer asks each one
  before starting and never guesses.
- **Tasks:** a checklist. The implementer ticks each task as it is done.
- **Notes:** empty at first. Implementation adds the decisions agreed since
  the plan was written and, if the work stops stuck, what was tried and
  where it stands.

## Rules

- The acceptance criteria, the decisions and "Binding" bind the
  implementer: departing from any of them is a decision the plan does not
  settle. The suggested shape is followed where it works. The implementer
  departs from it where it does not work, or where something simpler meets
  the same criteria and decisions, without asking, and records each
  departure and its reason in Notes.
- A plan stands on its own. It names real paths and states each decision in
  full; it never refers to a discussion.
- A plan is public for good: the repository is public and GitHub keeps
  every commit pushed to a pull request. No secrets and no personal data.
  It is impersonal, like everything written to the repository.
- A plan never reaches `main`. The commit that goes up for the pull request
  removes it, and CI runs `scripts/check-no-plans`.
