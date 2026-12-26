# 4. One call deletes a game for its host and for an admin

Status: accepted, on 2026-12-12; amended on 2026-12-26

## Context
A host may delete their game until it is finished. An admin
may delete any game in any state, and that deletion must be recorded in
the audit log. The two are the same operation under different
permissions, and the game service already decides who may delete.

## Decision
`GameService.DeleteGame` serves both. The game service applies the host's
rule first. Only if that refuses does it read, inside its own transaction,
whether the caller is an admin; if so, the deletion goes ahead and is
recorded in the audit log in the same transaction. An admin deleting their
own running game as its host is not recorded: the log holds exactly what
the admin role alone made possible. Whether the caller is an admin is
read by the game service, not passed in from the session, so who may
delete is decided in one place.

## Alternatives rejected
- **A separate `AdminService.DeleteGame`, always recorded.** Two calls
  doing the same thing, and the page would have to choose between them.
  An admin's deletion of their own game would be recorded or not according
  to which button they pressed.
- **Passing the caller's admin flag from the session.** The rule would
  then be split between the handler and the game service.

## Consequences
- The page has one delete button. It shows it to an admin on every game.
- Everyone who is not an admin is answered exactly as before: `NOT_HOST`,
  or `GAME_OVER` for a game that is over.
- An admin's deletion still needs the game's current version, like every
  action on a game.
- `internal/gameservice` remains the only code that opens a transaction for
  a game, and writes the deletion's audit row itself.
