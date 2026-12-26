# 15. Who may sign up, and the first admin, come from settings

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
The site is for a small group that changes slowly. Someone must decide
who may create an account, and the first admin has to come from
somewhere, since an admin is otherwise made by another admin.

## Decision
Both are settings read from the environment, and neither is copied into
the database.

- `ALLOWED_EMAILS` gates the creation of an account and nothing else.
  Unset, anyone with a verified email may sign up. It is not checked
  again at later sign-ins, so removing an entry locks nobody out. A
  malformed entry stops the server starting.
- There is no flow to ask for access. A person not on the list is told
  that access is restricted.
- `ADMIN_EMAIL` names one bootstrap admin, and acts only while no user
  is an admin. The person who then signs in with that email becomes
  one, whatever the allowlist says. The check and the grant are one
  transaction.
- The admin is made at sign-in and not at start-up, because an account
  needs the person's identity from the provider.
- Every further admin is granted and revoked on the admin page.

## Alternatives rejected
- **Entries copied into a table.** The earlier version did so, and the
  table only ever grew.
- **An allowlist managed on the admin page.** No restart to add a
  person, but more to build. Put off.
- **Single-use invite links.** Useful when a person's address is not
  known in advance. Put off likewise.
- **A form to ask for access.** Something for bots to submit.

## Consequences
- Nothing extra is built, and nothing in the codebase names a person.
- Adding a person means changing a setting, which replaces the backends, so
  a restart must cost players little.
- If the last admin is ever removed, `ADMIN_EMAIL` takes effect again.
  That is the way back.
