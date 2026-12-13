# 5. Every rule lives in one pure engine package, the pregame included

Status: accepted, on 2026-12-13

## Context
The rules of the game are needed in many places: the server deciding
whether a move is allowed, the AI players choosing one, the simulator
playing whole games, the snapshot sent to a page, and the lists of games
waiting on someone. The version this one replaces worked out whose turn
it is, who won the bidding, the scores and the follow-suit rule in three
to five places each, across its services, its queries and its page. The
copies disagreed, and one gave a wrong answer for who leads the first
trick.

## Decision
`internal/engine` holds every rule, and no other package works one out.

- It is pure. It imports only a short list of standard-library packages,
  reads no clock, generates no randomness and does no I/O. The same
  inputs always give the same result.
- Two functions change a game. `Apply` takes a state, a seat and a move
  in the card game. `ApplyTable` takes a state, a player and a change to
  who sits where, since a person changing the table may hold no seat yet.
  Each returns the new state and a list of events, or a rule error.
- Everything else is derived from the state by functions of the same
  package: who is to act, the legal actions, what a viewer may see, the
  scores, and which seat a player holds.
- The pregame is part of it. Joining, readiness, AI seats and starting
  are actions on the same state machine, so one set of rules runs from a
  game's creation to its end.
- The state carries everything a rule needs, the game's seed and the
  results of completed rounds included.

A lint rule holds the engine to its list of imports. Another keeps the
engine out of the generated query code, so that code knows rows and not
the game.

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
- A rule changes in one place, and the server, the AI players and the
  simulator cannot differ on it.
- The engine can be tested and simulated with no database, and a game
  replays exactly from its seed and its moves.
- Whatever needs the time or a random value gets it outside the engine:
  storage stamps when things happened, and the game's seed is generated
  when the game is created.
- The engine returns rule errors of its own, since it may import nothing
  generated. The API translates them at its boundary.
- No tool can recognise a rule written in another package. The engine
  answers each question a server package has in one call, which removes
  the reason to write one, and review covers the rest.
