# The AI simulator

The simulator plays whole games between AI players in memory and records how
they ended. It is how a change to a player is judged. The code is in
`internal/simulator`; `cmd/simulator` is the program.

It implements no rule and chooses nothing for a player. It starts a game with
`engine.StartWithoutPregame` and makes every move with `ai.TakeTurnWith`, as
the server makes them, so a simulated game is played as a real one is.

## Running it

```
just simulate -games 240 -o ~/runs/reckoner-v-random.jsonl reckoner random random random
```

**Keep records outside the checkout.** The program creates the file after
it is built, so a record does not mark its own run as built from modified
code, but a new file in the checkout marks the next build so, and an
untracked file blocks the cleanup of a worktree.

**Output is short by default, and detail is asked for by a flag that
narrows it.** The output is read after every run, often by an agent.

- Four players are named. A player is any personality's label, as
  `ai.Personalities` lists them (`reckoner`, `strategist`, `tactician`, `heuristic`, `random`), played as the server
  plays it; or `reckoner` with settings that differ from the defaults:
  `reckoner:SideLength=0.6,RuffVoid=0.5`. Only `reckoner` takes settings.
  A setting is named by its field in `reckoner.Settings`, spelled exactly. The
  simulator sets the field and knows nothing of what it means. An unknown
  name, a value of the wrong type, a name given twice and `reckoner:` with
  nothing after it are errors.
- A player may have a label, one or more ASCII letters and digits before an
  `=`: `a=reckoner`, `b=reckoner:RuffVoid=0.5`. Two players are the same player only
  when kind, settings and label all match, so `a=reckoner b=reckoner reckoner reckoner` is
  three different players. A label changes nothing in how a player plays;
  it is how one configuration is seated against itself.
- `-games` is rounded up to a whole number of seating cycles.
- `-workers` is the number of games played at once. It defaults to
  `runtime.GOMAXPROCS(0)`, the cores the process may use, which inside a
  container with a processor limit is fewer than the machine has. It never
  changes the record, the report or the bid table.
- `-seed` is the run's seed. The same seed, players and games give the same
  run. Without it a seed is drawn at random; the header records it and the
  last line shows it, so the run can still be repeated. A drawn seed is below
  2^53, the largest whole number many tools that read JSON hold exactly.
- `-o FILE` writes the record to that file, replacing one that exists.
  The file is created once the arguments have been read and before the
  first game; a run refused for its arguments leaves it untouched. Without
  `-o` no record is kept. A run that is interrupted or fails leaves the
  record cut short.
- The report goes to standard output. Standard error holds nothing on a run
  that succeeds.
- `-neighbours` adds the table of neighbours to the report. It adds nothing
  when the four seats hold one player.
- `just simulate` builds the program before running it. A program started
  with `go run` does not know its commit.

## Measuring a change cheaply

Playing games and keeping records cost nothing to a reader; only what is
printed and read back does. **Never play fewer games or fewer runs to
shorten the output.** Shorten what is read instead.

- Keep every record, outside the checkout, so that detail can be asked for
  later without playing or reading anything twice.
- Read one line for each comparison: the changed player's row from
  `compare`, the row marked `*`. Read more only when that row surprises.
- Ask for a bid table only when a decision depends on it, and then with
  one cut and one player.
- Never read a record file. It is read by `compare`, `bids` and `worth`.
- When filtering output with a shell tool, check the filter on one run
  before using it on many: a filter that picks the wrong line loses the
  figures of every run it was used on.

Of this document, a measurement needs "Running it" and "Comparing two
runs", and of "The report" the part up to and including the paragraph
"Reading it". "Bids against tricks" is read when a bid table is wanted,
and "The valuation against tricks" when a table of worth is.
"What decides a game", "The record" and "The control checks" matter only to
a change to the simulator or a doubt about it.

## What decides a game

A game is a pure function of the run's header and the game's number.

- **Its seed** is a SHA-256 hash of a fixed label, the run's seed and the
  game's number. The seed decides the first dealer, the cards of all 26
  rounds and, through the seed the turn function derives for each decision,
  every random choice a player makes. Each game has fresh cards, so games
  are independent of one another.
- **Its seating** is taken in turn from a fixed list of every different way
  to seat the four players: game `g` takes entry `g mod` the length of the
  list. Four different players give 24 seatings. Copies of one player give
  fewer, since swapping two copies changes nothing: one player with three
  copies of another gives 4, two against two gives 6.
- Over a whole number of cycles every player holds each seat equally often
  and has each other player to its left, to its right and opposite equally
  often.

**The number of workers reaches no result.** Workers share nothing: a game
builds its players afresh from the header. One goroutine writes every game
and adds it to the report and the bid table, in the order of the numbers, holding back games
that finish early. The share of wins and the running means of the report are
sums of fractions, whose last digit depends on the order of adding, so
adding in order keeps them the same as on one worker. At most 1024 games are handed out ahead of the next one due, so
a slow game or a slow reader cannot make the games held grow without limit.

Nothing else may reach a result: no unseeded randomness, nothing that
depends on timing. Lint rules limit what `internal/ai` and the packages under it may import. The
game loop reads the clock around each turn to time decisions, and those
readings go only to the decision times, never to a game or the report. A
test runs a game with the clock stopped at another date and finds the same
record and report.

**Identical replay is promised only under the same commit, Go version and
processor type.** Go may give a different last digit for the same arithmetic
on another processor type, which can change a choice between two nearly
equal options. The header records all three.

## The record

One JSON object on each line.

The first line is the header, everything constant across the run:

| Field | Holds |
|---|---|
| `format` | The layout of the record. |
| `build` | The commit, whether the code differed from it, the Go version and the processor type. `modified` is also true when the commit is not known. |
| `players` | The four players in the order named, each with its name, its label (absent when it has none), its kind and every setting, the defaults included. Seating follows from this order. |
| `seed` | The run's seed. |
| `games` | The number of games. |

Then one line for each game, in order:

| Field | Holds |
|---|---|
| `game` | The game's number, from 0. |
| `scores` | The final score of each seat. |
| `winners` | The seats the engine names as winners; several when the top score is shared. |
| `faults` | For each seat, the moves its player failed to make legally, each replaced by a fallback. Absent when there were none. |

A game's seed, seating, bids and cards are not stored: they follow from the
header and the number, and playing the game again recovers them. The scores
are kept to find games worth examining and to check that a game replays
identically.

A record with fewer game lines than its header says was cut short. It never
has a gap: its games are 0 to some number, in order.

- **An interrupt** stops games being begun. The games in play are finished
  and every game begun is written. With the sampling player that wait may
  last as long as one game.
- **A failed game** ends the run. The games before the lowest-numbered failed
  game are written and its error is returned; later games already played are
  dropped.
- **A failed write** ends the run, and nothing more is written.

A header is checked before it is played: its format, its players and that
its games are a whole number of seating cycles. Asking for a game whose
number is outside the run is an error.

**Reading a record back.** `OpenRecord` reads and checks the header, and
`Next` returns the games one at a time, so a record is never held in memory
whole. The reader is strict about content and not about layout: a record is
a stream of JSON values separated by white space, and one value to a line
is not required. It refuses, with the number of the game that was due:

- a header or a game with a field no header or game has, so that a record
  of another layout is not half read;
- a header that fails the checks made before a run;
- a record cut short, with a gap or a repeat, or with anything but white
  space after the last game its header counts. Part of a seating cycle is
  not balanced, so an incomplete record is not read as far as it goes;
- a game naming no winners, more than four, a seat that does not exist or
  one seat twice.

An older record read under newer code gives a setting added since then the
value zero, not its default: compare records only under the commit that
wrote them.

## The report

`simulator.Report` is built from the header and the games, added in order
from game 0 with `NewReport` and `Add`, and from nothing else, so a record
read back gives the same report. On standard output, in order:

- A run built from code that matches no commit, or from a program that does
  not know its commit, says so first.
- **The count of games** and **the standings:** for each different player,
  the seats it held, its mean final score, its share of wins and its faults.
  The share of wins is for each seat held: wins divided by seats, so the
  column adds up to 100% only when every player holds one seat. A game won
  jointly counts as an equal share for each winner.
- **One line on the seatings:** how many the run took in turn and how many
  games each was used for. A whole run uses each equally; the counts are
  listed if they ever differ.
- **The pairs,** when there are two or more different players: for each
  pair, first less second, the mean difference in score with its margin and
  standard deviation, and the mean difference in share of wins with its
  margin. A positive difference favours the first.

**One number for each game.** The scores at one table depend on one
another, so a pair's difference is taken within each game: the mean score
of the first player's seats less the mean of the second's, and the first's
share of the win for each seat it held less the second's. The games are the
sample.

**The margin** is the 95% margin of error, `1.96 × deviation / √n`, with
the deviation's divisor `n−1`. Games are independent, so this is the
ordinary interval. In theory the balanced seating makes it slightly too
wide; the control check shows no widening that can be seen. A sample of fewer than two games has no margin, shown as `n/a`.
The deviation of a score difference says how many games a wanted margin
needs: `n = (1.96 × deviation / margin)²`. Four times the games halve the
margin.

**Reading it.** If the interval, the mean plus or minus the margin, contains
zero, the run has not shown a difference. About one comparison in twenty
will look real by chance. Score is sensitive and the share of wins is the
goal; a disagreement between them is a finding.

- A result is confirmed on a new seed before it is kept, not only a
  surprising one.
- A change to a player's code is compared only behind a setting in
  `reckoner.Settings`: two commits are never compared, so the old and the new
  play must both be reachable from one build.
- The bid tables show where to look; the paired difference in score
  decides. `mean tricks` overstates what a hand is worth, because a player
  past its bid takes every trick it can. A calibration made against copies
  moves again once every seat has changed, so it is repeated until it
  settles.

**Then:**

- A run in which any player made a faulty move is marked as not valid for
  comparison.
- **The neighbours,** only with `-neighbours` and after a blank line: for
  each player, each relation (left, opposite, right) and each player that
  sat there, the games in which it happened, the mean score and the share of
  wins of the seats that had it there, each with its margin. A player beside
  itself appears when it holds several seats. They check the seating, not a
  change to a player. `Report.Neighbours` always holds them;
  `Report.PrintNeighbours` prints them.
- **The bid table** with no cut, one row for each player (see below), after
  a blank line.
- **Decision times,** after a blank line: for each different player, the
  decisions it made, the mean time of one and the longest. A decision is
  one call of the turn function, from asking for a move to having it
  applied. Times are read from
  the clock, differ between two runs of one header, and are never in the
  record or the report.
- The last line gives the run's seed, the number of seatings taken in turn,
  the workers used (fewer than asked for when the run has fewer games) and
  the time on the clock, with that time divided by the games:
  `seed 1; 4 seatings in turn; 8 workers; 1.9s, 0.8 ms a game`. Neither the
  workers nor the time is in the record.

## Bids against tricks

`simulator.BidTable` counts every bid of a run against the tricks the
bidder then won. A sample is one seat in one round, 104 to a game, and
belongs to the different player that held the seat. The table holds the
full cross-count, every combination of player, hand size, position in the
order of bidding (1 bids first, 4 is the dealer), whether the bidder chose
trump, whether the round had a trump suit, bid and tricks that occurred,
so any cut is printed from it. `Run` returns it beside the report; it is
not a part of the report, since the record does not hold the bids.

The samples are read from the engine's events in the game loop, never
worked out: `RoundStarted` gives the round, the nth `BidMade` is position
n, `TrumpChosen` names the chooser and the trump, `RoundScored` gives each
seat's bid and tricks. A bid a fallback made for a faulty player is the bid
the engine recorded.

**The table** begins with a line saying what the columns mean. A row is
one group of a player's samples: `n`, the share made, the shares whose bid
was above the tricks (`high`) or below (`low`) by 1, 2 and 3 or more, the
mean bid, the mean tricks, and `lost`, the mean points short of making the
bid (the bid plus 10 less the round's score, 0 for a bid made). Shares are
given with `n` and no margin: the samples of one game are not independent.

```
just simulate bids -by hand,chose -player a=reckoner ~/runs/base.jsonl
```

`simulator bids RECORD` plays a kept record's games again and prints the
table. `-by` cuts each player's samples by any of `hand`, `position`,
`chose` and `trump`, joined by commas, in the order given; `-player` keeps
one player, named as for the run; `-each-bid` adds a row for each bid
value above the row for all of a group; `-workers` is as for a run. The
first line marks a build that matches no commit, the record's or the
program's; the second gives the games and the seed. A run with faulty
moves is marked last.

**Replay.** `simulator.Replay` plays a record's games on the workers and
returns the report and the table that `Run` returned. 2400 games of
Reckoner replay in seconds, so the counts are not stored. It refuses a
build whose commit, Go version or processor type differs from the
header's before playing; a modified build is replayed. It reads the record
to its end and refuses a game whose scores, winners or faults differ from
the game played again, and anything the record reader refuses.

## The valuation against tricks

`simulator worth` sets the chance Reckoner gives each card at the deal of
winning a trick against how often the card then won one. It is a
diagnostic: how often a card won includes what the player chose to do with
it, so it shows where the valuation is wrong and never decides what is
kept. `-player` names a player by the label it was played under, so the
record must have been played with that label. The record replays only under
the build that played it: play it again before reading it at another.

A sample is one card dealt to a seat a Reckoner holds, in one round; a
random player's seat gives none. The sample won when its seat played it to
a trick the seat won. Its chance is what `reckoner.Player.DealWorth`
returns: the valuation under the round's trump, taken once trump is chosen
and before any card is played, scaled by `FollowDiscount` for a seat that
did not choose trump, as the bidding scales such a hand; a certain winner
stays at 1. The scaling by the
bids made earlier is left out, since it depends on the order of bidding,
not the card. The hands, the chooser, the trump and the cards that won are
read from the game as it is played.

Each card has three kinds:

- **suit**: `trump`, `side` (another suit, in a round with a trump suit) or
  `plain` (any card, with no trumps);
- **rank**: the higher cards of its suit not in the same hand, `top` for
  none, `second` for one, `third` for two, `low` for more; with the ace and
  queen in one hand, the queen is `second`;
- **length**: the cards of its suit in the hand, itself included: `1-2`,
  `3-4`, `5+`.

**The table** begins with a line saying what the columns mean. A row is one
group of a player's samples: `n`, `given` the mean chance, `won` the share
that won, and `diff`, `won` less `given`. As for bids, no margin is given:
the cards of one hand are not independent.

```
just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner ~/runs/base.jsonl
```

`simulator worth RECORD` plays a kept record's games again, as `bids` does,
and prints the table. `-by` cuts the samples by any of `hand`, `chose`,
`suit`, `rank` and `length`, joined by commas, in the order given;
`-player` keeps one Reckoner, named as for the run; `-hands MIN-MAX` keeps
the hand sizes from 2 to 13 between them, and the rows pool them unless
`hand` is a cut; `-workers` is as for a run. The first line and the last
are as for `bids`. A record with no Reckoner, and a `-player` that names a
random player, are refused before any game is played.
`simulator.ReplayWorth` makes the same checks as `Replay`.

## Comparing two runs

```
just simulate -games 2400 -seed 1 -o ~/runs/base.jsonl a=reckoner reckoner reckoner reckoner
just simulate -games 2400 -seed 1 -o ~/runs/side-length.jsonl a=reckoner:SideLength=0.6 reckoner reckoner reckoner
just simulate compare ~/runs/base.jsonl ~/runs/side-length.jsonl
```

Two runs on one seed, with the same games and the same players but for one,
are the same games with one thing changed: the same cards, the same seats
and the same opponents. `simulator compare FIRST SECOND` reads two kept
records in step, a game of each at a time, pairs them game by game and
writes the comparison to standard output. It plays no game. The baseline
is played once and kept, and compared with as many candidates as wanted.

**What must match.** The runs must have the same seed, the same games, the
same commit, Go version and processor type, the same seating pattern, and
exactly one different player whose kind or settings differ. Anything else
is refused: a mistyped opponent, or a change of code mixed with a change of
settings, would otherwise print a plausible number. Runs built from
modified code are compared and marked, as a run is.

**The seating pattern** is which of the four named players are the same:
`a=reckoner random random random` is 0,1,1,1 and `random a=reckoner random random`
is 0,1,0,0. It decides the cycle of seatings, so two runs give each seat to
corresponding players only when their patterns are equal. Labels are not
compared and change nothing in play. **Name the player under test as a
different player from its opponents, with a label**, as in
`a=reckoner reckoner reckoner reckoner`: without one, `reckoner reckoner reckoner reckoner` is one player in
four seats, and changing one seat changes the pattern.

**The table** has a row for every different player, the changed one first
and marked `*`, then the others in the order first named. Each row gives
the player's name in each run, its mean score in each run (`score 1`,
`score 2`), the difference with its margin and deviation, its share of wins
in each run and the difference in share with its margin. Differences are
the second run less the first, so the first file is the baseline and a
positive difference favours the change. Scores are not zero-sum: the
opponents' rows show whether the changed player gained by its own play or
at the others' cost.

As in the report, a player's number for a game is the mean over the seats
it held, and the games are the sample, so the margin is the ordinary 95%
margin. The same games on both sides take out the luck of the cards, which
is most of a game's spread: a paired difference has a far smaller deviation
than the difference between two players within one run, and needs far
fewer games for the same margin. The first line marks runs built from
code that matches no commit; the last line marks a comparison in which
either run made a faulty move as not valid.

## The control checks

```
just simulate control -runs 200 -games 240 -seed 1 a=reckoner b=reckoner c=reckoner d=reckoner
```

`simulator control` plays `-runs` runs (default 100) of the four players,
each of `-games` games on all the workers, and writes no record. Run `r` has
its own seed, from the first 8 bytes of `SHA-256("nommie/simulator/control/v1",
seed, r)`, so the same arguments give the same result on any number of
workers. A seed that was not given is drawn and printed.

For each pair of different players and each of score and wins, it counts the
runs whose interval lay wholly above zero, contained zero, or lay wholly
below. It gives no verdict and exits 0 whatever the counts:

- **No false difference:** one player under several labels should contain
  zero in about 95 runs of 100.
- **A real difference is found:** a strong player against a weak one should
  lie above zero every time.

Four copies of one player, labelled or not, are an error: there is no pair.
The check is not run in CI. Its counts change whenever a player's play
changes, and tests do not judge play.
