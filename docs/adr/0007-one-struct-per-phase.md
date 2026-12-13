# 7. A game's state is one struct per phase

Status: accepted, on 2026-12-13

## Context
A game holds different things at different times: no trump until one is
chosen, no scores until a round ends, no winner if it was abandoned. The
version this one replaces used one struct with a phase flag and optional
fields, guarded by checks at run time. Its scoring function did nothing,
silently, when it met a state that did not fit together.

## Decision
`engine.State` is a sealed interface with one struct for each phase:
`Pregame`, `Bidding`, `TrumpSelection`, `Playing`, `Finished` and
`Abandoned`. Each struct holds only what its phase has, so a playing
state has a trump by construction and a bidding state has nowhere to put
one.

- Abandoned is a phase of its own and not a kind of finished. An
  abandoned game has no final scores and no winner, and cannot be read as
  a completed game.
- Scoring and dealing are not phases. They happen within the transition
  from a round's last trick to the next round's bidding.
- The linter requires every switch over the phases to name each one. A
  `default` case does not count. The same check covers the engine's other
  sealed sets: actions, events and rule errors.
- Stored rows become the right phase struct in the loader and nowhere
  else.

## Alternatives rejected
- **One struct with a phase field and a validation method** called after
  every change. Less code, but it depends on the validation never being
  skipped.

## Consequences
- A function that needs a trump takes a `Playing` state, and the compiler
  refuses any other.
- Adding a phase, an action, an event or a rule error fails the lint at
  every switch that does not yet handle it.
- Go's protection is weaker than a true sum type. Code inside the engine
  can still build a value that makes no sense within a phase. Property
  tests that play whole games cover what the types cannot.
