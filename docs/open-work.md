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

### What a review of the front end found

In this order, each a unit of its own unless it says otherwise:

- **A stream that died while the tab slept is replaced on waking.** With its
  stream cut in silence, a tab woken after 2 seconds took about 24 to open
  another, since only the 25-second silence limit ends it. Suggested: on
  waking, replace any stream silent for longer than the ten-second heartbeat.
- **Page titles, a site icon, and the focus after moving between pages,** as
  one unit. Every page is titled "Nommie", there is no icon, and the focus
  falls to the body after a choice in the header's menu.
- **Small ones,** taken as wanted: load only the chosen language's messages
  (about 49 KB less); inputs set at 14px, at which iOS zooms the page; the
  confirmation of a delete in the danger colour; the "Score sheet" control,
  21px high; the guide, 1px too wide at 320px; and `docs/testing.md` and
  the help of `scripts/test`, which name `src/App.test.tsx`, a file that does
  not exist.
- **The table on a phone, last.** In Chromium's emulation at 390 by 664, with
  a 13-card hand, bidding scrolls the table and shows 6 cards whole, and on
  the first turn to play neither the trick nor the Play button is on screen.
  Nobody has reported it: check it on a real phone before designing anything.

## Future ideas

### Reporting the page's crashes to the server

A page that crashes tells only the person looking at it. A report would need
a new API call with a rate limit, and care over personal data: an error's
text may hold what was typed.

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
