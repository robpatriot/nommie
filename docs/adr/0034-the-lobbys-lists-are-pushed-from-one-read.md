# 34. The lobby's lists are pushed on their own stream, from one read for each process

Status: accepted, on 2026-12-13; amended on 2026-12-25

## Context
The lobby shows a person their own games, the games they could join and
the games they could watch. The version this one replaced fetched one
list of every game every five seconds and divided it in the browser.

## Decision
- A stream, `WatchLobby`, sends all three lists when it opens and
  whenever they change. A page holds it only while it shows the lobby.
- Each server process reads the games once for every lobby stream it
  holds, and divides that read for each caller in memory.
- A change that may alter a list sets a mark on the game's one
  announcement, and each process then reads again, at most once a
  second.
- A person's own games travel on this stream and not on the user stream.
- The games to join and the games to watch are each cut to the newest 200,
  and the server sends totals that count every game. The page searches the
  games it was sent, and says when a list is cut short.

## Alternatives rejected
- **Polling.** A request from every open lobby every few seconds,
  whether or not anything changed.
- **A person's own games on the user stream.** They are shown only in
  the lobby, and every change to one is already a change to a public
  list. On the user stream they would go to every page, and every move
  would have to wake everyone seated.
- **A separate announcement that the lobby changed.** The change is one
  event, and one announcement cannot be half sent.
- **A new stream waiting for a fresh read.** A page would wait up to a
  second for its lists. It is sent the process's latest read at once
  when that read can be trusted.
- **Pages of the lists.** The server would follow which page each lobby
  shows, of lists that shift as games start and fill, and would have to
  search as well, since a page of a list cannot be searched in the browser.
  That is worth building when lists longer than 200 are ordinary.
- **Sending only what changed.** The first message would still grow with the
  number of games, and the page would have to keep the lists in step.

## Consequences
- The cost of a change is one read for each process, whatever the number
  of lobbies open.
- An entry says nothing of how play stands, so a move changes no list.
- Each change sends the lists again, so nearly every change reaches every
  lobby open. The cut bounds how much is sent, not how often.
- Beyond 200, a list and its search miss the older games. Those are reached
  by their link.
