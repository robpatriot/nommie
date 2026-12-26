# 73. A locked game opens by a code the server makes, and remembers who gave it

Status: accepted, on 2026-12-26

## Context
A host may want a game for their friends alone. Every signed-in user could
open every game, and a game's address is its number, so hiding a game from
the lobby would keep out nobody who tried numbers. A page reads a game over a
stream it opens again whenever the connection drops, and a person may use
several devices.

## Decision
- A game may be locked when it is created. The lobby lists it like any
  other, and it opens, to watch or to play, only to people who have given its
  code.
- The server makes the code: four characters, stored as they are. The people
  seated see it until the game is finished, and the invite link carries it.
- The code is given once, in a call of its own, and the server keeps a row for
  each person and game. No other call carries a code. A person with a seat
  and an admin need no row.
- When the host removes a person, the code changes and that person's row
  goes, in the removal's transaction.
- Guesses are not limited beyond the limit on calls.
- The game service decides who may open a game. The engine knows nothing of
  locks.

## Alternatives rejected
- **A password the host chooses.** People reuse passwords, so it would have to
  be stored hashed, and could then be neither shown nor put in a link.
- **The code sent with every call.** The page would have to keep it, on each
  device, for every reconnection.
- **A code only to take a seat,** with watching open to all. It is harder to
  explain what is locked, and saves only the check on reading.
- **A list of invited people.** It needs people to be found and invitations
  stored and answered.
- **A longer code, or a limit on each person's tries.** Four characters are
  easy to read out. There are 786,432 codes, which one address could try in
  under five hours. That is accepted: a guess needs a signed-in user, a guest
  who takes a seat can be removed before the start, and one who watches is
  never sent a hand.

## Consequences
- A removal ends every invite link already sent.
- Someone who guesses a code and only watches is not seen, and cannot be
  removed.
- The host cannot keep an admin out.
- The code must reach no log, so no error holds one. It is in an address's
  query, so a proxy that logged addresses would record it: Caddy keeps no
  access log.
