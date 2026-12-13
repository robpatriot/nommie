# 17. Streams send the game's state, never events

Status: accepted, on 2026-12-13

## Context
A page must show a game as it changes, and may be several changes behind
or newly reconnected. Announcements between server processes carry no
data, so a stream in another process learns only that a game changed.
The version this one replaced sent a state that left things out, and its
page worked out what had happened by comparing one state with the next.

## Decision
An update on a stream is the whole game as its viewer may see it, and
nothing else. Each snapshot replaces the one before. The page is never
told what happened.

- The state holds everything a page must show. Where the page shows
  something that has just passed, the state carries it: a round being
  played holds its completed tricks, and a started game holds the last
  trick of the round completed most recently.
- The engine's events stay inside the server. Storage writes a change
  from them, and a change with no events changed nothing.
- No history of events is stored. The rounds, bids, tricks and plays are
  the complete record of play.

## Alternatives rejected
- **Events on the stream,** which was the first design. A stream in
  another process could learn them only from a stored copy of them, or
  from the announcement itself, where a lost one would lose them. Both
  were weighed and dropped once it was clear that the one thing a page
  could not show from the state was a round's last trick.

## Consequences
- A page that missed any number of updates needs only the latest, so
  reconnecting needs no replay.
- Several quick changes may reach a page as one snapshot or as several.
  Each is a state the game was in.
- The page cannot animate from "what happened". What it shows of the
  recent past must be in the state, and adding such a thing means adding
  it to the engine's state and the view.
- Every update sends the whole game, which is small.
- Changes at the table leave no record: the seats hold who is there now.
