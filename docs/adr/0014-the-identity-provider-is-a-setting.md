# 14. The identity provider is a setting, and a fake one serves development and tests

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
Sign-in needs an identity provider. Development and tests cannot use
Google: they need to sign in as anyone, with no network and no person at
a consent screen. A second way to sign in, built into the server for
them, would be code that production carries and tests do not prove.

## Decision
The identity provider is named by a setting, `OIDC_ISSUER_URL`, and the
server holds one sign-in flow and no code for development or tests.

- Development and tests point the setting at `internal/fakeidp`, a small
  provider that vouches for whoever it is told to.
- Two guards keep it out of production. The server accepts a plain-http
  issuer only when its own public address is on the same machine, and
  the fake provider listens on the loopback address only, unless told
  otherwise for a container that serves a site on that machine.
- A lint rule keeps the fake provider out of the server's code.
- The server contacts the provider on the first sign-in, not at
  start-up.

## Alternatives rejected
- **A sign-in path in the server for development and tests.** A way
  around sign-in that exists in the production binary, and a flow that
  tests would exercise in place of the real one.

## Consequences
- Tests and development run the same sign-in code as production, against
  a provider that speaks the same protocol.
- A test can script faults the real provider never shows on demand, such
  as a bad signature.
- The provider being down does not stop the server starting, or stop
  people who are signed in from playing.
- The fake provider is a program of its own to run in development.
