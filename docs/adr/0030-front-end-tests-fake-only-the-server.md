# 30. Front-end tests replace only the server

Status: accepted, on 2026-12-13

## Context
The tests of the version this one replaces put stand-ins in place of a
component's own helpers, in 67 places. Each piece was tested alone and
nothing tested that the pieces worked together, so tests passed while a
feature was broken, and failed when code was reorganised with no change
in behaviour.

## Decision
- A test of something on screen runs the real components, helpers, live
  state and connection code. Only the server is replaced, at the network
  boundary.
- One fake server speaks the real protocol, streams included, on
  Connect's in-memory transport. A test writes the server's side as
  handlers of the generated services.
- A test is written as a player's experience: the server sends a state,
  the player acts, the server receives the action and replies, and the
  screen shows the result.

## Alternatives rejected
- **Stand-ins for the app's own modules.** This is what let broken
  features pass.
- **Intercepting `fetch`.** The tests would have to build Connect's
  framing of streams and errors by hand.

## Consequences
- A test survives a reorganisation of the code that changes nothing on
  screen.
- The fake shares the generated types, so it cannot send a message of
  the wrong shape. Nothing stops a test sending a state the real server
  never produces.
- Connect's own encoding over HTTP is not exercised by these tests. It
  is left to tests in a real browser against the real server.
