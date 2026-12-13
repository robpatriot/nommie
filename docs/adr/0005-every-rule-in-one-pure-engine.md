# 5. Every rule lives in one pure engine package, the pregame included

Status: accepted, on 2026-12-13

## Context
The rules of the game are needed by the server, the AI players, the
simulator, the snapshot sent to a page and the lists of waiting games.
The version this one replaces worked out whose turn it is, who won the
bidding, the scores and the follow-suit rule in three to five places
each, across its services, its queries and its page. The copies
disagreed, and one gave a wrong answer for who leads the first trick.

## Decision
`internal/engine` holds every rule, and no other package works one out.

- It is pure: no clock, no randomness, no I/O. The same inputs always
  give the same result.
- The pregame is part of it. Joining, readiness, AI seats and starting
  are actions on the same state machine, so one set of rules runs from a
  game's creation to its end.

## Alternatives rejected
- **Rules worked out where they are needed,** in services, queries and
  the page. This is what produced copies that disagreed.
- **The pregame as service code outside the engine.** Who may join, who
  may start and what a leave does are rules like any other, and would
  then have a second home.
- **A check that server packages may hold a state but not look inside
  it.** It would guard two small packages and needed an exception before
  it was built. It is worth adding if a rule is ever found outside the
  engine.

## Consequences
- The server, the AI players and the simulator cannot differ on a rule,
  and a game replays exactly from its seed and its moves.
- Whatever needs the time or a random value gets it outside the engine.
- No tool can recognise a rule written in another package. The engine
  answers each question a server package has in one call, which removes
  the reason to write one, and review covers the rest.
