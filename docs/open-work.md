# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### Fewer tests

Test lines outnumber hand-written code by far, and every change pays for
them. Each area is cut to what "What earns a test" in `docs/testing.md` asks
for, as a unit with its own pull request, whose description lists the
protection given up. What is to go is listed and agreed before anything is
deleted, with the unclear cases asked about. Before a test goes because
another covers it, plant the fault and see the other catch it.

| Area, in order | Test lines | Target |
|---|---|---|
| `internal/deployscripts` | 23,400 | 10,000 |
| The front end: `game`, `lobby` | 16,900 | 10,000 |
| The front end: `app`, `table`, `live`, `api` and the small folders | 12,200 | 8,000 |

The targets are estimates made without reading the tests, and stand until
each area is read. They are likely to be too low: `internal/api` and
`internal/gameservice`, cut by the rule, keep three quarters of their lines,
not the half once estimated, and `internal/stagingcheck` two thirds. The front
end's other folders, cut by the rule, keep half. The rule decides what goes,
not the target. The rest, some 38,000 lines, is left as it is until these are
done.

In the front end's folders still to cut, the tests of connecting again, missed
updates and a move that is out are kept in full, as are those of signing out
and of who may see a private game.

When two layers test the same rule, name the test that stays before cutting
the other, or both go. A test folded into a broader one goes only once the
broader one checks what it did.

In `internal/deployscripts`, the tests that a deploy is refused over missing
values or images, that `resume` is refused with no stack, and those of
monitoring's command are the only ones of their rules: the staging check
leaves these to them.

Three stand-ins for the notifier in the tests of `internal/api`, each with a
server set-up of its own, could be one.

Open point: whether the decisions of `deploy/scripts/deploy` and
`deploy/scripts/poll` move into Go before their tests are cut, so that plain
unit tests replace runs of a whole script.

### Store `SITE_BACKENDS` before the next version is tagged

Every public environment's stored values need it, or the next version's
deploy is refused, and the poller does not try that version again: the one
running there is from before it checked what a version needs. "Change a
value" in `docs/operator-guide.md` says how.

### Characters and a leaderboard on the stats page

- "Characters": the boldest bidder, the most cautious, the zero specialist
  and the one most devoted to a trump.
- A short leaderboard, low on the page: it is more facts than ranking.

`internal/stats` holds the terms they build on: a person's seat, an own
round and a person's game. Open points: what the leaderboard ranks
by, and how many games a person needs to be in either.

### The table on a phone

In Chromium's emulation at 390 by 664, with a 13-card hand, bidding scrolls
the table and shows 6 cards whole, and on the first turn to play neither the
trick nor the Play button is on screen. Nobody has reported it: check it on a
real phone before designing anything.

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
