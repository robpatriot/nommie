# 24. Actions are unary calls and updates arrive on server streams

Status: accepted, on 2026-12-13

## Context
A player's page must send actions and must be told of every change to
the game it shows, and to the person's own account and waiting games,
whatever page they are on.

## Decision
- Each action is an ordinary unary call: a bid, a card, a ready mark and
  so on, one call for each.
- An action answers with the game's new version and nothing of its
  state. The stream delivers every change, the caller's own included.
- Updates arrive on server-streaming calls. A page holds one on its
  user, always, and beside it at most one more, on the game or on the
  lobby it shows.
- There are no WebSockets.

## Alternatives rejected
- **WebSockets.** A second protocol beside the calls, with its own
  framing, errors and sign-in. If a real network ever defeats the
  streams, the same protobuf messages can be carried over one, and only
  the transport would change.
- **State in an action's response.** The page would have two sources of
  the game to put in order.
- **One stream for everything.** Two streams to a tab are accepted, and
  would be merged only if that proved a problem.

## Consequences
- Calls and streams share one definition, one interceptor and one shape
  of error.
- The version an action answers with tells the page which update
  confirms its pending move.
- A browser held to HTTP/1.1 allows about six connections to a site, so
  each tab's streams count against that. HTTP/2 between the browser and
  the proxy removes the limit.
- A stream cannot carry anything from the page. Whatever the page sends
  is a call.
