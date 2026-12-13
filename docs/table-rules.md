# Rules of the table

The specification of who sits where in a game, from its creation to its
end. `docs/game-rules.md` is the specification of play. A change to a rule
here starts in this document, and the engine's specification tests are
written from it.

## Seats

- The person who creates a game sits in the first seat and is its host.
- Someone who joins takes the lowest free seat. Nobody chooses a seat.
- When no seat is free and an AI holds one, a person may take the
  lowest-seated AI's place. It needs no approval from the host.
- Nobody is seated without asking to be.
- Nobody holds two seats in one game.

## Before the start

- The host may add an AI to the lowest free seat, change or remove an AI,
  and remove another player. A removed player may join again.
- Each human marks themselves ready, the host included. An AI is always
  ready.
- A change to who is at the table clears every other human's ready mark:
  a join, a leave, a removal, and an AI added, removed or changed. Whoever
  made the change keeps their own. Setting an AI to what it already is
  changes nothing.
- The host starts the game, and may once four seats are filled and every
  human is ready. Nothing starts by itself.
- When the last human leaves a game not yet started, the game is gone.

## The host

- When the host leaves, the role passes to the human seated longest among
  those still playing. This holds before and after the start.
- A former host who returns does not get the role back.

## After the start

- A human who leaves is replaced by an AI, which plays on with their
  hand, bid and score. The seat stays theirs.
- Only that person may take the seat back, at any time and any number of
  times while the game is in progress. They keep their place in the order
  of who has been seated longest.
- Until they return they see the game as a spectator does.
- When the last human still playing leaves, the game is abandoned. A human
  who left earlier does not count, and nor does anyone watching.
- An abandoned game has no result. Nobody may leave it, return to it or
  join it.
- A finished game is read-only. Nobody may leave it or return to it.

## Watching

Anyone signed in may watch any game. Only a seated player sees a hand, and
only their own.
