# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### Store `SITE_BACKENDS` before the next version is tagged

Every public environment's stored values need it, or the next version's
deploy is refused, and the poller does not try that version again. "Change a
value" in `docs/operator-guide.md` says how.

### Characters and a leaderboard on the stats page

- "Characters": the boldest bidder, the most cautious, the zero specialist
  and the one most devoted to a trump.
- A short leaderboard, low on the page: it is more facts than ranking.

`internal/stats` holds the terms they build on: a person's seat, an own
round and a person's game. Open points: what the leaderboard ranks
by, and how many games a person needs to be in either.

## Future ideas

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stored totals for the stats page

`GetStats` reads every finished game each time the page opens: about 0.4
seconds for 2,000 made-up games on a development machine. At about 5,000
games, where it should take about a second, consider keeping totals.

### Sharing the rules for stored values

`deploy/scripts/values` and `deploy/scripts/deploy` each write out what a
stored value may be, so the two can drift apart. Both must go on checking: a
deploy may read values that an older version stored.

### Playing a game through a deploy of one backend

The release test plays through a deploy of two backends. One is replaced by
the same rolling update, but no test plays through it.
