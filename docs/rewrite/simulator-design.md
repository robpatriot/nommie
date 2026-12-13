# The AI simulator: design

**Status:** the design is agreed. Steps 1 to 5 of the build order in
section 12, the first version, are built, and `docs/simulator.md` describes
it; the rest is proposed, and is built only when work on a player is
blocked for want of it. D-31
holds the decisions. Delete this file with the rest of `docs/rewrite/`, once
what is left of it has been built or dropped.

**Sources merged:** the brief for this design and the discussion of it; D-12,
D-14, D-30 to D-32, D-51, O-30 and O-33; `docs/setup/ai-players-stream.md`,
which states what the AI players need from the simulator;
`v2-reference/v2-behaviour-ai.md` section 6 and `v2-audit.md`; the code of
v2's `packages/ai-simulator`; and `internal/ai` as it stands, with the rule
player, its settings and `TakeTurnWith`.

## 1. What it is

A command-line program, `cmd/simulator`, with no database and no server. It
plays complete games between AI players in memory, on every core, and reports
what happened with a margin of error. It is the only way a change to an AI
player is judged (D-31).

It implements no rule and makes no choice for a player. It starts games and
applies moves through the engine, which is built, and reaches players only
through the turn function of `internal/ai`, so a simulated move is made
exactly as a production move is.

The first version is deliberately plain: play N games between the players
named, seat them in a fixed rotating pattern, and report. It is complete
when the AI players stream can restart: two configurations compared on the
same deals, and bids set against tricks won. Sections 2 to 6 describe it.
Section 7 lists what is added later, and when.

## 2. A run

`simulator -games N -seed S A B C D`

- **A player** is named on the command line as a kind (`random`, `rule`)
  and, for the rule player, any settings that differ from the defaults,
  given by field name. The simulator fills in the settings struct and knows
  nothing of what a field means. An optional label before it, `a=rule`,
  makes two copies of one configuration two different players; this is how
  one player is seated against itself under two names.
- **The header** records everything constant across the run: the commit the
  program was built from and whether the tree was clean, the Go version and
  processor type, each player's kind, label and full settings, the master
  seed and the number of games.
- **A run from an unclean tree is allowed and marked** in the header and in
  every report. A fixed line-up for regression checks requires a clean
  tree.
- **Each game** has a number. Its seed is `SHA-256(label, master seed, game
  number)`; the seed fixes the first dealer and all 26 rounds of cards. Its
  seating is taken from the pattern in section 3 by the game number. Neither
  is stored.
- **Every game gets fresh cards,** so games are independent of each other.
- **The record** is the header and one short line for each game: the four
  final scores, the winners as the engine names them, and any faults. The scores are not needed to replay a game.
  They are kept to find games worth analysing and to prove determinism: a
  replay that gives different scores has found a bug.
- **The record is written only to a file named with `-o`,** with the header
  as its first line; without it no record is kept. A record on standard
  output with a forgotten redirect would put about 60 bytes a game in front
  of whoever reads the output, often an agent. The report goes to standard
  output. Do not keep records in a worktree: a new file marks the next
  build as modified, and an untracked file blocks its cleanup.
- **A record cut short is evident:** it has fewer game lines than its header
  says.

## 3. Seating

Seating follows a fixed pattern, not chance.

- Four different players can be seated 24 ways. Game `g` takes arrangement
  `g mod 24`. When players repeat, the cycle is shorter: 4 for one player
  among three copies of another, 6 for two against two.
- The number of games is rounded up to a whole number of cycles, so every
  player holds each seat equally often and has each other player to the
  left, to the right and opposite equally often.
- With fresh cards and a first dealer chosen from the seed, the four seats
  are equivalent, and only the six circular orders matter. All 24 are cycled
  anyway: it costs nothing and would expose a seat bias if a bug ever
  introduced one.
- Every report says, in one line, how many arrangements were used and how
  often (each count listed if they ever differ), and shows each player's
  results broken down by who sat to the left, to the right and opposite.

## 4. Determinism

A game is a pure function of the header and the game number.

- All chance comes from the game seed. The turn function already derives a
  separate seed for each decision from the game seed, the phase, the round,
  the trick and the seat. This is kept in place of one stream for each
  player: a move does not depend on how many numbers earlier moves drew, and
  a retried move in production agrees with the first attempt. Tie-breaks and
  Monte Carlo sampling draw from that generator and nothing else.
- Not allowed in a player: the clock, the package-level random functions,
  iteration over a map where the order can reach a result, and anything
  that depends on goroutine timing. A lint rule on `internal/ai` bans the
  imports; the replay tests catch the rest. The simulator's game loop reads
  the clock around each turn to time decisions, and no reading of it may
  reach a result: a test runs a game with the clock stopped at another date
  and compares the record and the report.
- Production already follows the same rule, because the server calls the
  same turn function.
- Workers share nothing. Finished games are held and written in the order
  of their numbers, and added to the totals in that order: the share of wins
  is a sum of fractions, whose last digit depends on the order of adding. So
  the number of workers cannot change a byte of the record or the summary.
- Timing is reported on the console and never written to the record.

**Identical replay is promised on the same processor type and Go version,
and no further.** Go may give a different last digit for the same decimal
arithmetic on another processor type, and its sort does not promise the
order of equal items between versions. Either could change a choice between
two nearly equal options. Players are given no arithmetic rule to prevent
it; the header records both, and unpack refuses on a mismatch. This machine
and CI share a processor type, so the pinned record in section 6 still
proves that nothing depends on one machine. The one rule for players: a tie
is broken by a fixed order or the seeded generator, never by the order a
sort happens to give. The rule player already does this.

## 5. What is reported

- **Winning is the goal; score is a stand-in.** For each pair of players the
  report gives the difference in share of wins, with a tie split among the
  joint winners (the engine names them), and the difference in final score.
  Win share is the truth but noisy. Score is sensitive, but a player that
  takes sensible risks when behind can win more while scoring less. Both are
  shown, and a disagreement between them is a finding.
- **Each difference is taken within a game,** one number for each game,
  because the scores at one table affect each other. With three copies of
  one player, the copies are averaged first.
- **Each difference has a 95% interval.** Games are independent, so it is
  the ordinary one. The fixed seating pattern makes it slightly too wide,
  never too narrow.
- **The number of games is fixed before the run.** Running until a result
  looks significant is not offered, because it manufactures effects. Four
  times the games halves the interval.
- **Faults.** The turn function reports a move it had to replace. Faults are
  counted for each player, and a run with any is marked as not valid for
  comparison.

**Two runs compared.** Two runs with the same master seed, the same number
of games and the same players in all seats but one kind are the same games
with one thing changed: the same cards, seats and opponents. The simulator
pairs them game by game and reports the difference with its interval. This
is how two configurations are compared on the same deals, and it needs far
fewer games than two unrelated runs. It refuses to pair runs that do not
match.

**Bids against tricks.** One sample for each bid made: for each bid value,
how often it was hit, missed high (bid more than taken) and missed low, by
1, 2 and 3 or more, and the points each miss cost against making the bid.
Cut by hand size, by position in the bidding order (a seat number carries no
meaning once seating rotates), and by trump situation: chose trump or did
not, and a trump suit or no trumps. The full distribution, never only an
average, with the sign convention printed above the table. Counted in whole
numbers during the run and not stored: `simulator bids` plays a kept
record's games again, which takes seconds and checks every game against its
recorded scores. A run prints the table with no cut, one row for each
player; detail is asked for by flags that narrow it.

**Reading a report.** If the interval for a difference includes zero, the
run has not shown a difference. About one comparison in twenty will look
real by chance, so a surprising result is confirmed on a new master seed.

**What this cannot show.** A difference is measured at tables where the two
players meet. It can hide a player that only exploits one opponent, or three
players that each beat one of the others. The opponent pool of section 7
addresses that.

## 6. Tests and speed

Two control checks show that the intervals can be trusted. They are run as
commands, since they are statistical:

- **No false difference:** one player under two labels shows none, and over
  many master seeds the interval contains zero about 95 times in 100.
- **A real difference is found:** the rule player is reported as better than
  the random player.

Tests, none of which examines how a player chooses (`docs/testing.md`,
"Writing tests"):

- one worker and many workers give byte-identical records;
- every game of a small run replays to its recorded scores;
- the record of a small fixed run is pinned in the repository, so CI, which
  runs on another machine, fails if the result differs there or under a new
  Go version;
- every arrangement, seat and neighbour is used equally often;
- a test-only player that reads an unseeded source is caught;
- the interval arithmetic is checked against worked examples.

Speed: one worker for each core. Games are handed out in order, and at most
a fixed number are handed out ahead of the next one to be written.
Measure before optimising. A game has about 870 decisions. With players that
decide in microseconds, tens of thousands of games take seconds to minutes
and more games is the first answer to noise. The rule player takes about 50
microseconds a decision. The 50 ms allowed a sampling player (D-31) was a
guess, made before any player was measured; a player that slow, up to 40
seconds a game on one core, could not afford more games, and the paired
comparison above and the replayed deals of section 7 would be what make a
result reachable. The
console reports the time each player takes for a decision; the record does
not hold it.

## 7. Added later

None of these changes how a game is run or what the record holds.

**After the first version, as separate steps**

- **Unpack,** for loss diagnosis. `simulator unpack <run> <game>`:
  1. Refuse unless the program was built from the header's commit, with the
     same Go version and processor type.
  2. Replay the game and refuse unless the final scores match the record.
  3. Write a public layer (every deal, bid, trump choice, card played, trick
     winner and round score, from the engine's events) and a private layer
     (at each decision, the view the player was given and the score it gave
     every legal choice; see section 8).
  4. In two forms: text laid out for a person or a language model, and JSON
     for tools. A round can be selected, because a whole game is long.

  Built first as a plain dump of one game, short by default: a line for
  each round, and the play of one round on request. The scores behind each
  decision wait until a player needs them.
- **Outliers.** A list of the games a player lost and those in which its
  score was furthest from its own average, as the games to unpack. Once
  deals are replayed, the measure becomes the score less what others made
  in the same seat with the same cards.
- **More measures,** as the AI work reaches the stage that needs each: how
  often a bid that led the bidding was then outbid, by hand size, tricks
  left unclaimed and the number still to bid; and for styles, how high each
  player bids, what it chooses as trump and how often it leads trumps. Each
  is counted during a run like the bid table.
- **Saved runs over time:** named fixed line-ups for regression checks, and
  a line-up's results over time. One program holds one version of the
  code, so an earlier version is compared through its saved run on the same
  master seed, not seated at the same table.

**When the two-run comparison is not enough**

Testing a switch with and without, and trying a number, are two-run
comparisons, so the first version already serves them. These are
conveniences and refinements on top:

- **An opponent pool:** a named list of players from which the other seats
  are drawn by the seed, so that an idea is not judged only against copies
  of itself. A pool is recorded in the header and never changes under its
  name; results are compared only within one pool. It includes the current
  best player, crude players (D-31) and, once they exist, the memory
  levels. Its members are chosen by the AI work.
- **Batches:** *switch off* (the full player less one idea, for each idea)
  and *build up* (the bare player plus one idea), run as a set and shown
  side by side, and a sweep over one or two settings. An idea that adds
  nothing alone but costs something when removed works only in combination.
  Every combination of every idea is not run. A winner is confirmed on a
  different master seed.
- **Replayed deals within a run:** the same cards under each arrangement,
  with the deal as the unit of measurement. Worth building when a player is
  slow enough that games are scarce.

**With the AI work's memory function**

- **The memory dial:** any player at any memory setting, perfect included,
  set for each seat and recorded in the header.

## 8. Needed from the player interface

Already there: `ai.TakeTurnWith`, which takes a player for each seat, so the
simulator seats players no host can choose and still makes each move as
production does; `NewRulePlayer` and `Settings`, which is every switch and
number in one struct; a seed for each decision; and a lint rule that limits
what the package may import, which holds the determinism rule of section 4
as far as an import list can.

Still needed:

1. **The scores behind a decision,** for unpack. D-30 settles the means:
   each decision scores every legal choice and takes the best, so a
   replayed position can be scored again and nothing is stored. Anyone with
   the code could do that by hand; unpack does it because it already has
   each position in hand, and its reader may be a language model that
   cannot run code. Needed: a function in `internal/ai`, beside
   `TakeTurnWith`, that takes the same state and players and returns the
   scored choices for the move due. It builds the view and derives the seed
   as the real move does, so the scores shown are the ones the move was
   chosen from, and the simulator never learns how a view or a seed is
   made. A player with no scores to offer, such as the random player,
   returns none. Made with unpack, by agreement with the AI work.
2. **Memory as a dial outside the player.** The view builder applies a
   memory setting before the player sees the view. A forgotten card cannot
   be expressed in today's `PlayingView`, whose completed tricks are exact,
   so the view a player receives needs a type that can say "not
   remembered". Made by the AI work, which has put the medium and weak
   levels after a strong player; until then every player has perfect
   memory.

The engine needs no change: `StartWithoutPregame`, `Apply`, `ViewFor`, `Deal`
and the events are enough. `TakeTurnWith` requires each seat to hold an AI
in the state, whatever its labels say.

## 9. Where the sources disagreed

| Point | Sources | Settled as |
|---|---|---|
| Random streams | The brief: one stream for each player. The code: one seed for each decision. | A seed for each decision (section 4). |
| What is stored | D-31: record every action. The brief: little beyond final scores. | Final scores only; replay recovers the rest. D-31 changes to match. |
| Seating | D-31: rotate seats. The brief: six circular orders, balanced. | A fixed cycle through every arrangement (section 3). |
| "Seat" in bid calibration | The brief and v2 cut by seat. | Position in the bidding order. |
| Memory level | D-01 drops the 0 to 100 level. The brief wants any player at any level. | Hosts choose a difficulty; the dial behind it is internal. Its shape belongs to the AI work. |
| The engine | The brief: being ported in parallel. The handover: finished. | Finished; the simulator calls it. |
| Earlier versions | The brief: line-ups against earlier versions. | Saved runs compared across commits (section 7). |
| Reference player | An earlier plan: build a second simple player with the simulator, from v2's Heuristic. | Not built. The rule player and the random player are the first two, and D-30 no longer treats v2's players as a foundation. |
| Same deals for both sides | The AI stream: both sides of a comparison play the same deals. This design: fresh cards for each game. | Both. Each game in a run has fresh cards; two runs on one master seed are the same games, paired (section 5). |
| When bids are set against tricks | This design had it after unpack. The AI stream needs it to restart. | In the first version. |
| A player's explanation | An earlier answer here: a sink given to each decision, holding named numbers, weighed options and a summary. D-30: nothing stored; score a recorded position again. | D-30 (section 8). Named numbers and a summary can be added to what the scoring returns if diagnosis needs them. |
| The random player in a pool | An earlier answer here: not a member. D-31: the pool includes crude players. | Crude players are in. Whether the random player is one of them is the AI work's choice; the rule player beat it in 149 games of 150, so such tables say little. |
| Headline measure | v2: win rate. An earlier draft of this design: score. | Both (section 5). |

## 10. From v2

**Kept:** the calibration table of bid against outcome; the cuts by hand
size and by trump; the split between the player who chose trump and the
rest; the frequency of each trump choice; the rate of bids made; a stated
sign convention; one line for each game; a random player as the floor. The
statistical care v2 did take was over the fairness of the deal, and the
engine carries its equivalent.

**Mistakes not to repeat**

- Fixed seats; a dealer of `(round - 1) % 4`, so seat 0 always dealt first
  and seats dealt unequally.
- A fixed seed replayed one identical game N times; otherwise seeds came
  from the operating system and a run could not be repeated.
- Perfect memory always, so difficulty could not be measured.
- Player instances seeded from the operating system and reused across games,
  unlike production.
- No card plays recorded and no replay, so nothing could be diagnosed.
- A tied game credited to one seat in the file and to every tied seat on the
  console.
- Timestamps and durations inside each game's record.
- No margins of error; win rates pooled across seats.
- The simulator rebuilt state itself, set the first leader by hand and
  recomputed round scores: rules implemented outside the engine.
- AI output applied "without validation"; an AI error aborted the game.
- Analysis split between a Python script and a Rust module that was never
  compiled; a flag that was parsed and ignored; a field for custom metrics
  that nothing filled; a table shown only when a threshold was crossed.
- No tests. The saved results were one game, and calibration figures quoted
  in the AI code could not be reproduced.

**Dropped**

- Storing every action of every game: replay does it for nothing.
- A separate analysis script: one program and one language (D-03).
- Output options (compression, two formats, detail levels): one format.
- Random seating: a fixed pattern balances exactly.
- Running until significant, and a mode that plans the number of games: the
  interval says what a run showed.
- Every combination of ideas in an ablation: the cost doubles with each
  idea.
- An automatic optimiser: a sweep comes first.
- Rating scales such as Elo: with a handful of designs, direct differences
  with intervals say more.
- One player object living through a game: players stay stateless, as in
  production.

## 11. Open questions

1. **How many games a result needs** is not known until the first run shows
   how much scores vary. Expect thousands, not hundreds, for small
   differences in an unpaired run, and fewer for two paired runs.
2. **What makes up the first opponent pool.** The AI work chooses, when a
   pool is built.

## 12. Proposed build order

Each step ends with something that runs.

1. **One run:** the determinism rule in `internal/ai`, naming players and
   settings, the header, the seeds, the seating cycle, a serial run, the
   record, and the replay and balance tests.
2. **Parallel runs,** with the identical-record test and the pinned record.
3. **The report:** differences in win share and score with intervals, the
   breakdown by neighbours, faults, decision times, and the two control
   checks.
4. **Two runs compared,** paired game by game.
5. **Bids against tricks.**
6. **A dump of one game,** short by default: a line for each round, the
   play of one round on request. The scores behind each decision later.
7. **Outliers, more measures and saved runs over time,** each as it is
   needed.
8. **Pools, batches and replayed deals.**
9. **The memory dial,** once the AI work supplies the memory function.

Steps 1 to 5 are the first version, after which the AI players stream
restarts. Everything after it is built only when work on a player is
blocked for want of it; until then the opponent pool is line-ups written
down. Step 9 waits on the AI work.
