# Architecture decision records

Each file here records one decision of lasting significance: what was
decided, why, and what was rejected.

## What gets a record

A decision gets one when both hold:

- it is costly to reverse: it shapes several packages, the data that is
  stored, the API, or how the system is deployed and run;
- the code cannot show its reason.

How the system behaves belongs in the topic documents under `docs/`, not
here. A choice that the code makes plain, or that is cheap to change, needs
no record.

## Form

One file for each decision, named with the next number and a short title:
`0001-short-title.md`. Numbers are never used again. Another branch may
take the same number first: choose the number again after the last merge
of `origin/main` into the branch, before the pull request goes up.

```
# 1. Short title

Status: accepted, on 2026-01-31

## Context
What forced a choice, and the constraints on it.

## Decision
What was chosen, stated as a rule.

## Alternatives rejected
Each one, with the reason.

## Consequences
What this makes easy, what it makes hard, and what it rules out.
```

## Rules

- A record describes what was built. Write it when the work is finished,
  not when the decision is first taken.
- A record is not edited once merged, except for its status. A decision
  that changes gets a new record, and the old one's status becomes
  "superseded by" with the new record's number.
- Code and other documents do not need to cite a record. A comment states
  its rule itself.
