# 44. The backend connects as a restricted role that the migration step maintains

Status: accepted, on 2026-12-16; amended on 2026-12-24

## Context
A backend that connects as the schema's owner can drop or alter any table,
so a fault or an injected query could destroy data or the schema. Postgres
roles belong to the whole server, not to one database, and default
privileges cover only tables made after them. Every checkout's test runs
share one server and overlap.

## Decision
- `nommie`, the superuser the Postgres image creates, owns the schema. Only
  Postgres and the migration step receive its password.
- The backend connects as `nommie_app`, which may read, insert, change and
  delete the rows of every table, with these exceptions, and nothing else.
  It may only insert into and read `admin_audit`, and only read
  `deploy_report`, `goose_db_version` and `schema_record`, which is what the
  backend's queries use. It cannot change the schema, record a migration, or
  create databases or roles, or, in its own database, temporary tables or
  large objects.
- The migration step, after applying the schema, creates the role if it is
  missing, sets its password and grants its rights, on every run, in one
  transaction. It takes the role's name and password from the backend's own
  settings, adding only the owner's.
- That transaction first revokes every right on the tables, then grants
  afresh, and resets the role's own settings, those for the server and those
  for the database, so that every deploy leaves the role as the code states
  it.
- Postgres lets every role create temporary tables and large objects. The
  transaction revokes both rights, in the database it migrates, from PUBLIC
  and from the restricted role by name.
- It also lets every role connect to `postgres` and `template1`, the
  databases each server comes with. The transaction revokes that in the same
  way, so the restricted role can connect only to Nommie's databases. This
  is a right of the whole server, unlike the others.
- It sends Postgres a SCRAM-SHA-256 verifier of the password, computed in
  Go, so no statement holds the password.
- The password is printable ASCII, and the step refuses any other before it
  changes anything. Postgres and the driver normalise other characters
  differently, so such a password might be stored and then not sign in.
- That transaction locks `pg_authid`, because runs against different
  databases of one server race to create the role, and an advisory lock
  covers one database only. It keeps its statements out of the server's log
  on failure, since one holds the verifier.
- The integration tests run the code under test as the restricted role. A
  test's own statement that needs more rights uses the owner.

## Alternatives rejected
- **A third role between the two.** It protects nothing further, since the
  migration step creates roles and so needs the superuser anyway.
- **A script the Postgres image runs to create the role.** It runs only on
  a new volume, so a new password or a new table would not be covered.
- **The role in the schema file.** A role belongs to the server, not to one
  database.
- **Default privileges.** They do not cover tables that exist already, and
  are not copied from one database to another.

## Consequences
- A new table is covered by the next migration with no extra step; a new
  password takes effect with a deploy.
- A query that needs more than row access fails in the tests, not first on
  a deployed site.
- A copy of a database does not keep the rights on the database itself, so
  the test databases, which are copies, have the right to create temporary
  tables revoked again as they are made.
- Only a superuser can use `postgres`, as `scripts/databases` does. On a
  development machine that holds for every checkout, since they share one
  server.
- Every checkout's development and test databases share the one role and
  its throwaway password.
