# 10. The database is reached with pgx, sqlc and goose

Status: accepted, on 2026-12-13

## Context
Postgres is the only database the system supports, so nothing has to stay
portable to another. The queries are few, keyed and known in advance.

## Decision
- `pgx` is the driver and the connection pool.
- SQL is written by hand, and `sqlc` generates typed Go from it into
  `internal/storage/db`. Only `internal/storage` uses that package.
- `goose` runs numbered SQL migrations, and takes its own lock while it
  does. `sqlc` reads the schema from the same migration files, so the
  schema is defined once.
- Features particular to Postgres are used freely.

## Alternatives rejected
- **An ORM.** SQL written by hand, with types generated for it, covers
  what the queries need. One is worth looking at again only if it would
  add something; `ent` would be the candidate.

## Consequences
- A query that does not match the schema fails when the code is
  generated, not when it runs.
- Each database enum becomes a Go type, so the linter checks that the
  loader handles every value.
- `sqlc` generates a call for one query at a time. The loader sends its
  queries together, so that sending is written by hand, with the query
  text and row types `sqlc` generates.
- Generated code is committed, and a change to the schema or a query
  means generating it again.
