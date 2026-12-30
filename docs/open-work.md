# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### The deployer as one Go program

Everything that runs in the deployer's image, `deploy/scripts` but for
`deploy/scripts/publish`, becomes one Go program. The scripts hold decisions
that bash makes hard to change and slow to test, and some rules are written
twice: the form of a version, and what a stored value may be.

What the end state is:

- **One program, one image, processes of their own.** The poller stays a
  service and each deploy a container of the version it deploys (ADR 0051):
  a deploy replaces the poller, and a version is deployed by its own code.
- **Every command moves,** monitoring's included. No deploy runs monitoring
  (ADR 0060): the two parts of the program never import each other, and a
  check says so.
- **It runs the `docker` command** and reads its JSON, in one package that
  alone does so. Docker's Go library has no `docker stack deploy`, and two
  ways to reach Docker could differ. An answer of "not there" is never taken
  from a lookup that failed: what exists is listed. The registry is asked
  with `net/http`.
- **Decisions are functions,** facts in and answer out: which version to
  deploy, whether Swarm has settled, whether to hold. What acts on Docker
  does so through a small interface that a test replaces.
- **Each rule is written once, in Go,** at the end of every step too. A script
  that needs one asks the program. `values` and a deploy both go on checking
  what is stored: a deploy may read values that an older version stored.
- **These stay scripts:** `deploy/scripts/publish`, which runs in the front
  end's image, and `scripts/`, which only run other tools in order.
- **The image holds no scripts and no shell:** the program, the `docker`
  command with Compose, and the files a deploy reads.

What must not change, because a deployer or poller of another version relies
on it:

- the commands and flags of the deployer, and the exit codes of `check`;
- the variables passed with `-e`, and a stop signal ending a deploy that
  then releases its lock;
- the names and contents of the lock, the stored values and the two records
  of deploys, the names of containers, and every `nommie.` label;
- until step 5, `/deploy/built-from`, which a poller from before step 3 reads
  by running `cat` in the new version's image.

The steps, each a unit with its own plan and pull request, the site
deployable after each. A step keeps its number when an earlier one is done:

- **Step 2.** The program, with the rules shared by the commands, and
  `status`, `check`, `values`, `lock` and `resume`. The scripts that are left
  ask it. An ADR records one program and the use of the `docker` command.
- **Step 3.** The poller. Then a tagged version is deployed to a real
  environment before the next step.
- **Step 4.** `deploy`, `down`, what only they use, and the entry point. Then
  a tagged version again.
- **Step 5.** Monitoring, and the image without a shell. A poller from before
  step 3 needs `cat` in the image, so every environment that polls runs a
  version from step 3 or later first. Nothing is rolled back to an earlier
  one: no rollback is made before go-live.

In steps 2 to 5:

- First list what the script does, from its comments, the ADRs and its tests.
  Each item is carried over, or dropped by agreement.
- The tests of `internal/deployscripts` that run the script run the program
  first, unchanged where they can be: they stand in for the `docker` command,
  which it runs too. Once they pass, unit tests replace them, and the rest is
  cut as "Fewer tests" says.

Open points, each for the plan of its step:

- Step 2: how a script outside the image asks the program. `go run` needs Go,
  which the workflow that publishes a version does not set up. And
  how `scripts/staging reset` takes the deploy lock, which it holds beyond
  the take-down.
- Step 4: `docs/test-speed.md` deploys a tag that is not the image's own by
  calling `deploy/scripts/deploy`, and a test of the staging check runs that
  script for an environment with secrets missing. Both need another way.

### Fewer tests

Test lines outnumber hand-written code by far, and every change pays for
them. `internal/deployscripts`, some 23,400 lines, is next, cut to what "What
earns a test" in `docs/testing.md` asks for. The tests of a script that moves
into Go are cut in the step that moves it; those of the scripts that stay, as
a unit of their own. Each pull request's description lists the protection
given up. What is to go is listed and agreed before anything is deleted, with
the unclear cases asked about. Before a test goes because another covers it,
plant the fault and see the other catch it.

The rule decides what goes, not a target. Areas cut by it have kept between
half and three quarters of their lines. The rest, some 38,000 lines, is left
as it is until this is done.

When two layers test the same rule, name the test that stays before cutting
the other, or both go. A test folded into a broader one goes only once the
broader one checks what it did.

In `internal/deployscripts`, the tests that a deploy is refused over missing
values or images, that `resume` is refused with no stack, and those of
monitoring's command are the only ones of their rules: the staging check
leaves these to them.

Three stand-ins for the notifier in the tests of `internal/api`, each with a
server set-up of its own, could be one.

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

### Playing a game through a deploy of one backend

The release test plays through a deploy of two backends. One is replaced by
the same rolling update, but no test plays through it.
