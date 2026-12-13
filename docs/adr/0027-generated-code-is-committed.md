# 27. Generated code is committed

Status: accepted, on 2026-12-13

## Context
Three sets of files are generated: Go and TypeScript from the API's
definitions, and Go from the SQL queries. Each could be made afresh by
every build or kept in the repository.

## Decision
All generated code is committed, Go and TypeScript under the one rule.

- Each generated file keeps its generator's header, and the generated
  folders are marked so that a pull request collapses them.
- CI fails when the committed code is not what the generators now
  produce.
- Generated code is never edited by hand, and a conflict in it is
  settled by generating it again.

## Alternatives rejected
- **Generating at build time.** A fresh checkout would need every
  generator before it could build, and a change to what is generated
  would pass unseen in review.
- **Committing the Go and generating the TypeScript.** Committing is the
  norm for Go; the same rule for TypeScript avoids having two.

## Consequences
- A fresh checkout builds with the language toolchains alone.
- A change to the definitions or the queries shows its generated result
  in the same pull request.
- Every such change needs the generators run before it is committed,
  and so their versions are pinned.
