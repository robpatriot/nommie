# 43. Credentials are read only from files, in every environment

Status: accepted, on 2026-12-16

## Context
The site has four credentials: the database owner's password, the
restricted role's password, the Google client's secret and the Cloudflare
token. Swarm keeps secrets encrypted and gives each to a container as a
file. An environment variable is shown by `docker inspect` and is visible
to anything that can read the process's environment. A path that only
production takes is a path that only production tests.

## Decision
- The server and the migration step read each credential only from the
  file that a `_FILE` setting names: `DATABASE_PASSWORD_FILE`,
  `DATABASE_OWNER_PASSWORD_FILE` and `GOOGLE_CLIENT_SECRET_FILE`. There is
  no fallback to a plain setting, in development and the tests too.
  Postgres and Caddy read theirs from files as well.
- Line breaks at the end of a file are removed; nothing else is. A file
  that is missing, unreadable or blank is refused, and the error names the
  setting, never its value or the file's contents.
- `DATABASE_URL` holds no password and is refused when it does. It names
  the server, the database and the restricted role; the password is joined
  to it when it is read.
- In a stack, each credential is a swarm secret named `<stack>_<name>`,
  declared external and made before the first deploy. Development's and the
  tests' credentials are committed throwaway files in
  `deploy/dev-secrets/`; local staging's are throwaway secrets that
  `scripts/staging` makes.

## Alternatives rejected
- **Accepting either a plain value or a file.** Development would take the
  plain path and leave production's untested.
- **The whole database URL as a secret.** The password would be written a
  second time, so the two could disagree, and the URL, which is no secret,
  could not be rewritten for each worktree.

## Consequences
- No inspection of a container shows a credential.
- To replace a secret, the stacks are removed, the secret made again and the
  site deployed, under a minute down. The owner's password is taken by
  Postgres only when its volume is new.
- The fake identity provider is the exception: it is a test tool, and takes
  the client secret as a flag.
