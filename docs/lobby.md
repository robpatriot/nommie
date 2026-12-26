# The lobby

The page at `/`. The code is in `web/src/lobby`. What the server sends is in
`docs/live-updates.md` ("The lobby stream"), and how the page holds it in
`docs/live-state.md`.

- "Recently finished" is fetched once as the page opens, not by the lobby's
  stream, and the panels fed by the stream do not wait for it.
- The search is made in the browser, so it finds no game left out of a list
  cut short.

## The limit on live games

A person may be in 20 live games, those not yet started or in progress
(`gameservice.MaxLiveGames`). In 20, creating a game, joining one and taking
an AI player's seat are each refused with `TOO_MANY_GAMES`.

- **What counts is a seat,** not being the host: every live game in which a
  seat is the person's, one they play or one an AI player plays since they
  left a started game. Finished games do not count, nor does a seat left
  before the start.
- **Rejoin is never refused by the limit:** the seat counted all along.
- **The limit is exact.** The count is made with the person's row in `users`
  locked, so of two requests at once the second counts the first one's game.
  The game, if there is one, is always locked before the person, so two
  requests cannot wait on each other.

## Join, Rejoin and Delete

The lists leave out a game's version, so that a move changes no list, but
each of these calls needs it. So each takes the game from the games'
registry, which opens its stream, waits for the first snapshot and acts on
that (`lobbyActions.ts`). The snapshot is newer than the card, so it decides
which call is made, if any.

- A locked game is known to be closed to the person only then, and the page
  goes to the game, which asks for the code.
- One action is in hand at a time, across every card, so that two presses
  cannot seat a person at two tables.
- After a Join or Rejoin the lobby lets go of the game only once it is left,
  so the room takes the stream already open.
