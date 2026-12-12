# The AI simulator

The simulator plays whole games between AI players in memory and records how
they ended. It is how a change to a player is judged. The code is in
`internal/simulator`; `cmd/simulator` is the program.

It implements no rule and chooses nothing for a player. It starts a game with
`engine.StartWithoutPregame` and makes every move with `ai.TakeTurnWith`, as
the server makes them, so a simulated game is played as a real one is.

## Running it

```
just simulate -games 240 rule random random random > ~/runs/rule-v-random.jsonl
```

**Keep records outside the checkout.** The shell creates the file before the
program is built, and a new file in the checkout makes the build record that
the code differs from its commit.

- Four players are named. A player is `random`, `rule`, or `rule` with
  settings that differ from the defaults: `rule:ReadBids=false,RuffVoid=0.5`.
  A setting is named by its field in `ai.Settings`, spelled exactly. The
  simulator sets the field and knows nothing of what it means. An unknown
  name, a value of the wrong type, a name given twice and `rule:` with
  nothing after it are errors.
- A player may have a label, one or more ASCII letters and digits before an
  `=`: `a=rule`, `b=rule:RuffVoid=0.5`. Two players are the same player only
  when kind, settings and label all match, so `a=rule b=rule rule rule` is
  three different players. A label changes nothing in how a player plays;
  it is how one configuration is seated against itself.
- `-games` is rounded up to a whole number of seating cycles.
- `-workers` is the number of games played at once. It defaults to
  `runtime.GOMAXPROCS(0)`, the cores the process may use, which inside a
  container with a processor limit is fewer than the machine has. It never
  changes the record or the report.
- `-seed` is the run's seed. The same seed, players and games give the same
  run. Without it a seed is drawn at random; the header records it and the
  last line shows it, so the run can still be repeated. A drawn seed is below
  2^53, the largest whole number many tools that read JSON hold exactly.
- The record goes to standard output; redirect it to keep it. The report for
  a person goes to standard error, so it still shows.
- `just simulate` builds the program before running it. A program started
  with `go run` does not know its commit.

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
and adds it to the report, in the order of the numbers, holding back games
that finish early. The share of wins and the running means of the report are
sums of fractions, whose last digit depends on the order of adding, so
adding in order keeps them the same as on one worker. At most 1024 games are handed out ahead of the next one due, so
a slow game or a slow reader cannot make the games held grow without limit.

Nothing else may reach a result: no unseeded randomness, nothing that
depends on timing. A lint rule limits what `internal/ai` may import. The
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

## The report

`simulator.Report` is built from the header and the games, added in order
from game 0 with `NewReport` and `Add`, and from nothing else. A record read
back would give the same report. On standard error, in order:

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
- **The neighbours:** for each player, each relation (left, opposite, right)
  and each player that sat there, the games in which it happened, the mean
  score and the share of wins of the seats that had it there, each with its
  margin. A player beside itself appears when it holds several seats.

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
will look real by chance, so a surprising result is confirmed on a new seed.
Score is sensitive and the share of wins is the goal; a disagreement between
them is a finding.

**Then:**

- A run in which any player made a faulty move is marked as not valid for
  comparison.
- A run built from code that matches no commit, or from a program that does
  not know its commit, says so first.
- **Decision times:** for each different player, the decisions it made, the
  mean time of one and the longest. A decision is one call of the turn
  function, from asking for a move to having it applied. Times are read from
  the clock, differ between two runs of one header, and are never in the
  record or the report.
- The last line gives the run's seed, the number of seatings taken in turn,
  the workers used (fewer than asked for when the run has fewer games) and
  the time on the clock, with that time divided by the games:
  `seed 1; 4 seatings in turn; 8 workers; 1.9s, 0.8 ms a game`. Neither the
  workers nor the time is in the record.

## The control checks

```
just simulate control -runs 200 -games 240 -seed 1 a=rule b=rule c=rule d=rule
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
