# 18. The page decides when a stream is dead, and never gives up

Status: accepted, on 2026-12-13; amended on 2026-12-24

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
- A stream ends with its session. Each server process keeps one list of
  its open streams and looks up all their sessions together: those of a
  user when the end of one is announced, a stream's own as it joins the
  list, and every one each five minutes, in one query. The end is
  announced in the transaction that deletes the session.
- A stream whose session has ended is ended cleanly. The page opens it
  again, and the answer to that request says whether the browser is signed
  in.

## Alternatives rejected
- **Trusting the browser to report a dead connection.** On a silent
  drop it often never does.
- **Giving up after a number of attempts.** The page then stays stale
  until someone reloads it.
- **Looking the session up at each heartbeat, or by a timer of each
  stream's own.** A query for every open stream every interval, which grows
  with every open tab. A heartbeat also never comes while a game is busy,
  since every message puts it off.
- **Looking every session up each minute.** The interval matters only for
  an announcement that was lost and a session that ran out by itself.
- **Announcing the end after the commit,** as a game's change is. It can
  fail alone, and the streams would go on until the next timed look.
- **Ending the stream with an error that says nobody is signed in.** A tab
  would show sign-in after another tab of the same browser had signed in
  again.
- **Ending a stream whose session could not be looked up.** The session may
  well be valid, and a database out of reach would cut every page off.

## Consequences
- A page recovers from any outage without a reload.
- Each open stream costs one small query at each silence. The timed look at
  the sessions costs one for each process, however many streams it holds.
- Signing out ends what every browser holding the session shows, whichever
  process serves it, and a lost announcement delays that by five minutes at
  most.
- A stream that failed just after its first message, every time, would
  be retried at the shortest wait with no indicator shown. Only a fault
  in the server does that, and the server logs each failure.
