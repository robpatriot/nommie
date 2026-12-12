# 1. The account and settings travel on the user stream

Status: accepted, on 2026-12-11

## Context

A person's display name and settings can change in one tab or on one
device while other pages of theirs are open, and each of those pages must
show the change. Every page already holds the user stream, `WatchUser`,
open whatever it shows, beside at most one other stream. A browser limits
the connections it holds to one site.

## Decision

`WatchUser` carries the person's whole account, their `User` and their
`Settings`, in one `account` message. It is the first message of every
stream, whatever token the page sends, and it has no token of its own. The
stream remembers the last account it sent and sends another only when what
it reads differs, after an announcement that the user changed or after its
silence. Anything added to the account later, such as an admin flag
granted, reaches open pages through the same announcement alone.

## Alternatives rejected

- A stream of its own for the account: a third connection in every tab.
- A token for the account in `WatchUserRequest`: a second thing for the
  page to keep and send back, to save a few bytes at each opening.
- Settings polled by the page: slower to arrive, and a request every
  interval from every tab.

## Consequences

Every opening of the stream reads the account as well as the list. The
heartbeat's token still names the list alone. `GetMe` also returns the
settings, so a page draws with them before any stream opens.
