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
- `-games` is rounded up to a whole number of seating cycles.
- `-seed` is the run's seed. The same seed, players and games give the same
  run. Without it a seed is drawn at random; the header records it and the
  summary shows it, so the run can still be repeated. A drawn seed is below
  2^53, the largest whole number many tools that read JSON hold exactly.
- The record goes to standard output; redirect it to keep it. A summary for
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

Nothing else may reach a result: no clock, no unseeded randomness, nothing
that depends on timing. A lint rule limits what `internal/ai` may import.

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
| `players` | The four players in the order named, each with its name, kind and every setting, the defaults included. Seating follows from this order. |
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

A record with fewer game lines than its header says was cut short. An
interrupt stops a run between games, and the games already played are
written.

A header is checked before it is played: its format, its players and that
its games are a whole number of seating cycles. Asking for a game whose
number is outside the run is an error.

## The summary

For each different player: the seats it held, its mean final score, its
share of wins and its faults.

- The share of wins is for each seat held: wins divided by seats. A player
  in three seats of every game shows the share one of its seats won, so the
  column adds up to 100% only when every player holds one seat.
- A game won jointly counts as an equal share for each winner.
- A run in which any player made a faulty move is marked as not valid for
  comparison.
- A run built from code that matches no commit, or from a program that does
  not know its commit, says so first.
- The last line gives the run's seed, the number of seatings taken in turn,
  and the time taken. The time is not in the record.
