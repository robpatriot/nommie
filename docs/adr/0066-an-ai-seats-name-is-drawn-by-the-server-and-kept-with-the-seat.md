# 66. An AI seat's name is drawn by the server and kept with the seat

Status: accepted, on 2026-12-22

## Context
The page named an AI seat by its seat number, from four placeholder
messages, and an AI playing for someone who left as "AI for" them. Nothing
stored or sent a name. A name must be the same for every viewer and in
every list, last the game, and tell opponents nothing about how the seat
bids or plays. The lobby's and finished games' lists have no game state
from which to derive one.

## Decision
- When an AI takes a seat, the game service draws its name from a fixed
  pool of 40 names in `internal/ai`, and the seat keeps it until it is
  emptied: a change of personality keeps it. An AI that takes the seat of a
  person who left draws one too.
- The draw avoids, without regard to case, every name the table shows: the
  other AI seats' names, the humans' display names, and those of the people
  AI players stand in for. It picks once from the names left, never
  drawing again on a clash.
- The engine keeps the name as a label it never interprets, as it keeps
  the version. It is stored in `game_seats.ai_name` and sent as
  `AiPlayer.display_name`.
- The names are proper names, not translated. A name a person takes after
  the draw is told apart by the page's numbering, never by drawing again.

## Alternatives rejected
- **A fixed name per personality.** It would tell the table how the seat
  plays, and two seats of one personality would share it.
- **The page deriving a name** from the seat number or the game: the name
  would belong to the seat, not to the player in it, and every list would
  have to derive it alike.
- **Drawing again on a change of personality.** A name would change under
  players' eyes and give the change away.
- **Drawing until a free name comes up.** Its cost has no bound in
  principle, and filtering at most a handful of names from 40 is as cheap.

## Consequences
- A stand-in is named like any AI player; whom it plays for is said beside
  its name, not in it.
- Changing the pool changes no stored seat: names already drawn stay.
- Raising the API's compatibility number was needed: pages from before the
  change named the same seats differently.
