# 18. The page decides when a stream is dead, and never gives up

Status: accepted, on 2026-12-13

## Context
A connection can go silent without closing, and a browser then reports
nothing. In the version this one replaced, a page went stale after a
network outage and stayed so: it reconnected only when the browser
reported the connection closed, had no timer of its own, gave up for
good after ten attempts, and never fetched the state again as a check.

## Decision
- The server sends a heartbeat after a set silence, and the page tears
  down a stream it has heard nothing from for longer, whatever the
  browser reports.
- The page retries for ever, with a capped back-off.
- The heartbeat carries the current version, so a page that missed an
  update learns of it within one interval.
- A stream's session is looked up once, when it opens.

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
- A page recovers from any outage without a reload.
- Each open stream costs one small query at each silence.
- A stream that failed just after its first message, every time, would
  be retried at the shortest wait with no indicator shown. Only a fault
  in the server does that, and the server logs each failure.
