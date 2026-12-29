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
another covers it, plant the fault and see the other catch it. The targets are estimates, to be corrected
by the first unit:

| Area, in order | Test lines | Target |
|---|---|---|
| `internal/api` and `internal/gameservice` | 21,800 | 11,000 |
| The simulator, `internal/simulator` and `cmd/simulator` | 7,700 | 2,000 |
| `internal/stagingcheck`, monitoring first | 8,100 | 5,000 |
| `internal/deployscripts` | 23,400 | 10,000 |
| The front end | 40,000 | 25,000 |

The rest, some 38,000 lines, is left as it is until these are done.

Where to start in `internal/api`:

- `gamerename_integration_test.go`, `gamedelete_integration_test.go`,
  `privategames_integration_test.go` and `toomanygames_integration_test.go`
  prove the game service's rules again. `gameerrors_integration_test.go`
  covers every action at once, and stays.
- Most of `reckoner_integration_test.go` is covered by
  `aipersonality_integration_test.go`, and most of
  `announce_integration_test.go` by `userannounce_integration_test.go`. The
  test that a failed announcement does not fail the call is not.
- Three stand-ins for the notifier, each with a server set-up of its own,
  could be one.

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

### What a review of the front end found

In this order, each a unit of its own unless it says otherwise:

- **Small ones,** taken as wanted: load only the chosen language's messages
  (about 49 KB less); inputs set at 14px, at which iOS zooms the page; the
  confirmation of a delete in the danger colour; the "Score sheet" control,
  21px high; the guide, 1px too wide at 320px; the game room, 1px taller than
  the window, so that it scrolls; and `docs/testing.md` and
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
