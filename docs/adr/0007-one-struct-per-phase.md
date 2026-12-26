# 7. A game's state is one struct per phase

Status: accepted, on 2026-12-13; amended on 2026-12-26

## Context
A game holds different things at different times: no trump until one is
chosen, no scores until a round ends, no winner until the last. The
version this one replaces used one struct with a phase flag and optional
fields, guarded by checks at run time. Its scoring function did nothing,
silently, when it met a state that did not fit together.

## Decision
`engine.State` is a sealed interface with one struct for each phase:
`Pregame`, `Bidding`, `TrumpSelection`, `Playing` and `Finished`. Each struct holds only what its phase has, so a playing
state has a trump by construction and a bidding state has nowhere to put
one.

- There is no phase for a game its last human has left. The leave gives the
  same phase with nobody playing, `engine.Empty` says so, and the game
  service deletes the game in the same transaction. So no empty game is
  ever stored, started or not.
- Scoring and dealing are not phases. They happen within the transition
  from a round's last trick to the next round's bidding.
- The linter requires every switch over the phases to name each one. A
  `default` case does not count. The same check covers the engine's other
  sealed sets: actions, events and rule errors.
- Stored rows become the right phase struct in the loader and nowhere
  else.

## Alternatives rejected
- **An `Abandoned` phase for a started game its last human left.** The game
  was kept with no result, in no list, and only an admin could remove it.
  Nobody could return to it, so there was nothing to keep it for, and every
  switch over the phases had to handle it.
- **Deleting such a game after a time.** It needs a sweeper, and a state for
  the game to be in until then.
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
