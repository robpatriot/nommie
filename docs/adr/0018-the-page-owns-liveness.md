# 18. The page decides when a stream is dead, and never gives up

Status: accepted, on 2026-12-13

## Context
A connection can go silent without closing, and a browser then reports
nothing. In the version this one replaced, a page went stale after a
network outage and stayed so: it reconnected only when the browser
reported the connection closed, had no timer of its own, gave up for
good after ten attempts, and never fetched the state again as a check.
Its server also registered a subscriber after building the snapshot, so
a change between the two was lost.

## Decision
- **The server sends a heartbeat after a set silence, and the page tears
  down a stream it has heard nothing from** for longer, whatever the
  browser reports.
- **There is no final state.** The page retries for ever, with a capped
  back-off varied at random. The tab becoming visible and the browser
  coming online only speed a retry up.
- **Reconnecting is opening the stream again** with the version last
  seen. The server answers with a snapshot, or with a heartbeat when
  that version is still current.
- **The heartbeat carries the current version,** so a page that missed
  an update learns of it within one interval. At each silence the server
  reads the version and sends the snapshot if the game has moved on,
  which covers a lost announcement.
- **The stream watches for announcements before it reads the game,** so
  a change that commits between the two is not missed.
- **The server never sends an older version on a stream,** and the page
  keeps a check of its own.
- **The server's snapshot always wins** over what the page has shown
  ahead of it. A pending move is kept apart from the server's state.
- **A stream's session is looked up once, when it opens.**

## Alternatives rejected
- **Trusting the browser to report a dead connection.** On a silent
  drop it often never does.
- **Giving up after a number of attempts.** The page then stays stale
  until someone reloads it.
- **Looking the session up at each heartbeat.** A query for every open
  stream every interval. A stream that outlives its session shows a
  person's own game on a browser they had signed in on, and any action
  is still refused, because every call looks the session up. Worth
  another look if signing out everywhere, or removing a user at once, is
  ever built.

## Consequences
- A page recovers from any outage without a reload, and a lost
  announcement delays an update by one interval at most.
- Each open stream costs one small query at each silence.
- The timings are constants on both sides, tested on a fake clock.
- A stream that failed just after its first message, every time, would
  be retried at the shortest wait with no indicator shown. Only a fault
  in the server does that, and the server logs each failure.
