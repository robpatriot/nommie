# The AI players stream: brief, state and what is left

This is the working record of the stream that builds the AI players. A new
session reads it before proposing the next unit. D-30 and D-31 in
`docs/rewrite/decisions.md` are the authority on the design; this document
holds the brief, the reasoning agreed along the way, what exists, and every
idea still to be tried.

## The brief

- **Goal:** one strong AI player, good enough to give a good human player a
  real contest. Beside it, any other AI players, with no limit on their
  number, how they play or how strong they are: the three v2 players
  first.
- `docs/game-rules.md` is the authority on the rules.
- The v2 players are not a foundation for Reckoner. They rarely win, but
  often come close. Three of them, Strategic, Tactician and Heuristic, are
  ported as opponents ("Porting three v2 players").
  `docs/rewrite/v2-reference/v2-behaviour-ai.md` describes how they play,
  and is read for ideas worth keeping and mistakes to avoid.
- **Make Reckoner as strong as it can be**, with every idea that proves
  useful, and measure what each is worth.
- **Test every idea.** An idea that proves worthless is reported and
  removed, not kept on faith.
- A player's name must not describe how it plays: a label such as "bold"
  gives opponents free information. Naming is decided with the styles
  (O-30).
- How the players plug into the server is out of scope. The simulator is a
  separate stream; where an idea needs something from it, state the need.

## What was agreed, and why

1. **Only the basics are built before the simulator exists.** Nothing can
   be measured without it, and tests may not judge how a player plays.
2. **A strong player with perfect memory comes first.** The medium and weak
   levels (O-33) wait for it.
3. **No AI player ever targets an individual opponent.** While its own bid
   can be made, a player counts only its own score. Spoiling once its own
   bid is lost, so that as few opponents as possible make theirs, was
   measured and removed: see "Measured and removed". The rule against
   targeting one opponent stands.
4. **Players are measured against other AI players only.** No record of
   human games exists. To make that safer: a varied opponent pool with
   crude players in it, and an opponent tuned to beat the candidate, since
   whatever it finds is a real weakness. Several ideas below are claims
   about how people play, and games against AI players cannot confirm them.
   Reconsider when games on the live site give data.
5. **A decision takes about 50 ms at most on one core**, and works to a
   fixed amount of work, never a time limit: a time limit would stop a game
   replaying identically.
6. **Bidding: the two cases are never merged into one estimate of tricks.**
   A bid is scored as the bid that wins the choice of trump and as a bid
   under someone else's trump. It takes the first score when no earlier bid
   equals or exceeds it, and the second otherwise. An estimate of the
   chance that a later bidder goes higher was measured and removed (see
   "Measured and removed"); it waits for measured frequencies of being
   outbid.
7. **Switches are kept light.** A piece of reasoning gets a switch only
   while its worth is in doubt, and the switch is deleted once it is
   measured. The simulator compares any two configurations and knows
   nothing of switches. No switch exists at present.
8. **No stored trace of a player's reasoning.** Games replay identically,
   so a decision can be re-run. Each decision scores every legal choice
   before choosing, so those scores can be read on a recorded position.
9. **Sampling card play is measured, and goes into Reckoner.** Dealing out
   the unseen cards at random and playing each deal through is the usual
   method in strong programs for bridge, skat and spades. Here it is only
   as good as the player used inside the playing-through, it must guess
   how opponents chase their bids, and it never values a play made to find
   something out. Even so, a throwaway prototype gained 8 to 15 points in
   every line-up ("Sampling card play, measured"). It is built into
   Reckoner's card play, not as a new personality: the name names a player,
   not a technique (`docs/adr/` holds the record), and the stronger play
   arrives as Reckoner 2.0, a major version, agreed on 2026-12-16. Today's
   play stays in the code as the player inside the playing-through, so it
   could later be offered as a weaker level (stage 6).
10. **Adjusting risk to the standings comes last.** Over 26 rounds, the
    best expected score is close to the best chance of winning until the
    final rounds.
11. **The simulator is finished before this stream goes further**, so that
    the remaining work is done against measurements.
12. **Three line-ups judge a change.** Copies decides: the candidate in one
    seat against three of the current Reckoner,
    `a=<candidate> reckoner reckoner reckoner`. Own table confirms it: the candidate in
    one seat against the current player in that seat, each among three of
    the candidate (`a=<candidate> <candidate> <candidate> <candidate>`
    against `a=reckoner <candidate> <candidate> <candidate>`). A candidate can
    win against copies by taking what a cautious table leaves and then lose
    once every seat plays it; own table tells the two apart. Mixed is a
    safety check: `a=<candidate> reckoner random random`; a change must not
    clearly lose there, and a gain there alone keeps nothing. Each better
    player joins the pool as it arrives. The random player is the only other
    player, and tuning to beat it works against the goal.
13. **The rule for keeping reasoning or moving a number.** Kept when the
    score gain's interval is clear of zero on two seeds, in copies, at 2,400
    games each, and its interval in own table is clear of zero on both
    seeds as well. One that gains in copies and not in own table is reported
    as a gain taken from that table's habits and is not kept. Removed when
    negative or zero. In doubt when the interval
    contains zero on either seed: play up to 9,600 games on each seed, and
    remove if it still contains zero. A clear fall in the share of wins on
    either seed stops a change whatever the score says, and is reported. A
    fixed least gain, such as half a point, was rejected: a small gain that
    is clearly real costs nothing to keep.
14. **Reckoner is selectable, and the default.** Done. It was not held
    back for sampling: the API's value names a player, not a version, so a
    stronger player arrives under the same name. It fills the seat of a
    human who leaves; the random player stays selectable.
15. **The strong player is called Reckoner**, on the setup screen, in the
    API, in storage, in the code and in the simulator. Done. A name may say
    that a player thinks; it never says what the player will bid or play,
    and never names the technique behind it. One exception: Heuristic keeps
    v2's name. The word says that it plays by rules of thumb but not which,
    so it tells an opponent nothing to use. The name a seat shows at the
    table is a separate name and is unchanged (O-30).
16. **A calibration is a diagnostic.** It shows where the valuation is wrong
    and never decides what is kept: how often a card won includes what the
    player chose to do. Point 13 decides.

## From the v2 players

**Kept as ideas:** separate estimates for choosing trump and for following;
the state of needing tricks, having the bid, or needing every trick;
counting the higher cards still out; ducking with the highest card that
loses; making a void when shedding; breaking ties at random.

**Avoided:** card-value tables with corrections stacked on them, which in
small rounds rated a ten above an ace; ignoring that most of the deck is
undealt in a small round; bidding 0 automatically on 2 or 3 cards and then
being forced up by the limit at an arbitrary moment; never counting trumps;
ignoring the other players' bids and tricks during play; an under-play
called safe that ignores the seats still to play; keeping aces and kings
while trying to lose; a fixed order of suits on ties; a bid from one
formula and a choice of trump from another.

## What is built

It is in seven packages, with one change to the engine. Each player is a
package of its own and sees neither the framework nor another player; the
lint rules in `.golangci.yml` hold the direction (ADR 0039).

- `internal/ai`, the framework: `player.go` (the `Player` interface and
  the one table of personalities, with each one's label, name, player,
  difficulties and version, in the order to offer them, the default first)
  and `turn.go`. It holds no player. `ai.Offered` lists the table for the
  API, `ai.Name` and `ai.PlayerOf` look a label up, and `ai.Default` is the
  first entry at its first difficulty. The API carries a personality as its
  label and sends the offered list in every pregame; the page shows what it
  is sent (ADR 0040). The simulator's kinds are the table's labels, plus
  `reckoner` with settings.
- `internal/ai/toolkit`, what every player shares: `cards.go`, the set of
  cards (`toolkit.Cards`, `toolkit.Of`), and `table.go`, what a seat knows
  for certain (`toolkit.Table`: cards unseen, seats that have shown out of a
  suit, cards each seat holds, how many are undealt; `AtDeal`, `InPlay`),
  and `toolkit.Winning`, the card winning a trick so far, which Reckoner
  and Strategist both ask. `Cards.CountIn` (how many of a suit a set
  holds), `IsTrump` and `Table.OpponentsVoid` (how many other seats have
  shown out of a suit) serve Strategist and Tactician. Nothing in it
  judges.
- `internal/ai/random`: `random.Player`.
- `internal/ai/strategist`: `strategist.Player`, v2's Strategic ported as
  Strategist ("Porting three v2 players"). Its numbers are constants in
  its own package, with no settings struct; the simulator takes none for
  it.
- `internal/ai/tactician`: `tactician.Player`, v2's Tactician ported
  exactly ("Porting three v2 players"), likewise with no settings struct.
  It draws from the generator only to break a tie between two bids.
- `internal/ai/heuristic`: `heuristic.Player`, v2's Heuristic ported
  exactly but for its discard ("Porting three v2 players"), likewise with
  no settings struct. It draws from the generator only to choose among
  equally long suits when it leads.
- `internal/ai/reckoner`, Reckoner:
  - `table.go`: Reckoner's `table`, which wraps `toolkit.Table` with the
    chances that follow from the facts; `chance.go`: the combinatorics.
  - `worth.go`: one valuation of a hand, the chance that each card wins a
    trick. Bidding, the choice of trump and play all use it.
  - `player.go`: `reckoner.Player`, built with `reckoner.New`.
    - It bids as point 6 above describes.
    - It chooses trump by the same calculation.
    - It plays the card with the best score to expect, from the chance that
      the card wins the trick in progress and the worth of the cards kept.
    - Once its bid is lost it takes every trick it can.
  - `settings.go`: `reckoner.Settings`, ten numbers and no switch, and
    `reckoner.DefaultSettings`.
- `internal/ai/turn.go`: `TakeTurnWith`, which takes a player for each
  seat and falls back to the seat's labels where none is given. The simulator seats a
  player built from settings with it. `TakeTurn` is unchanged for the
  server.
- `engine.Beats`, exported so that the players ask the engine which card
  wins.
- `reckoner.Player.DealWorth`, the one exported view into the valuation:
  each card's chance at the deal, under the round's trump, scaled by
  `FollowDiscount` for a seat that did not choose trump; a certain winner
  stays at 1. `simulator worth`
  replays a record and sets these chances against how often each card won,
  by hand size, chooser, and suit, rank and length kinds
  (`docs/simulator.md`, "The valuation against tricks").

Reckoner is the personality `reckoner` (`AI_PERSONALITY_RECKONER`) and
the default: "Add AI player" adds it, and it takes over the seat of a human
who leaves a started game. It is offered at strong only, since the medium
and weak levels are not built, and so are Strategist, offered second and at
version 1.3, Tactician, offered third and at version 1.4, and Heuristic,
offered fourth and at version 1.1; the random player is offered at all
three. On the setup screen each AI seat has a menu of the five.

Tests cover the facts, that every move is legal, that a game
replays identically and that a faulty player cannot stop a game. They do not
check how the player chooses.

**Measured.** Four copies of the player, 2,400 games: mean score 191.18
(seed 1) and 191.53 (seed 2); bids made 55.8% and 56.0%; mean bid 1.66 and
1.65 against mean tricks 1.77. A decision takes about 20 µs on average and
0.8 ms at the longest with one game at a time (`-workers 1`, seed 1); with
the default 16 at once, about 90 µs, the longest from 24 to 89 ms. By hand
size, seed 1
(`just simulate bids -by hand,chose <record>`):

| Hand size | Mean bid, chooser and not | Mean tricks, chooser and not |
|---|---|---|
| 2 cards | 1.55, 0.24 | 1.43, 0.19 |
| 8 cards | 3.68, 1.28 | 3.95, 1.35 |
| 13 cards | 5.41, 2.19 | 5.75, 2.42 |

Every number in `DefaultSettings` is still a judgement; "The numbers"
below says what was tried.

**Known simplifications**

- The chances treat every place an unseen card may be as equally likely.
  That stops being exact once a seat has shown out of a suit.
- Each card's chance of winning is treated as independent of the others,
  and a card is valued as a chance, not as something the player can choose
  to win or lose with.
- Nothing estimates whether a later bidder goes higher.
- What the calibration report shows at hands of 10 to 13 cards, with the
  corrections of "The cause: trumps valued too low" and "Two faults of the
  valuation, corrected" in. Each figure is the chance given, then how often
  the card won, seed 1 then seed 2, from
  `just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner <record>`
  on two runs of 2,400 games of `a=reckoner reckoner reckoner reckoner`:
  - The highest trump out (`trump`, `top`) is given 1.000 by every seat at
    every length and wins every time.
  - The top card of a side suit of five or more is still given too much:
    0.862 and 0.865 against 0.787 and 0.792 by the seat that chose trump,
    0.718 against 0.632 and 0.658 otherwise. A top card wins on the first
    round, which the correction left as it was.
  - The second and third cards of a side suit are now given too little at
    every length. Where the seat did not choose trump, second: 0.343 and
    0.350 against 0.474 and 0.471 in a holding of one or two, 0.355
    against 0.419 and 0.415 in three or four, 0.266 against 0.310 and
    0.304 in five or more; third: 0.080 against 0.221 and 0.215, 0.104 and
    0.105 against 0.212 and 0.207, 0.056 and 0.057 against 0.134 and
    0.144. Where it chose, the gaps are larger: second 0.33 to 0.42 against
    0.49 to 0.56, third 0.06 to 0.12 against 0.24 to 0.36. Raising
    `LaterRoundDiscount` to close them loses ("Two faults of the valuation,
    corrected").
  - A low card of a side suit is given 0.002 to 0.005 and wins 0.035 to
    0.116. Part of that is tricks nobody wanted, and tricks taken once the
    bid was passed.
  - A low trump in a short holding is given too much. In a holding of one
    or two: 0.342 and 0.340 against 0.199 and 0.209 for the seat that
    chose, 0.256 and 0.257 against 0.155 and 0.158 otherwise. In a holding
    of three or four the seat that chose is about right (0.395 and 0.394
    against 0.395 and 0.386); the others are given 0.276 against 0.211 and
    0.206.
  - The second- and third-highest trumps out are low for the seat that
    chose: second, 0.816 and 0.818 against 0.892 and 0.893 in a holding of
    three or four; third, 0.593 and 0.595 against 0.769 and 0.741 in three
    or four, 0.670 and 0.674 against 0.823 and 0.832 in five or more.

  How often a card won includes what the player chose to do (a seat with
  its bid ducks; a seat past it takes everything), so it is not a pure
  measure of what a card could win.
- Reckoner's `bids`, `trumps` and `plays` give the score of every
  choice but are not exported; only the chances at the deal are, through
  `DealWorth`. Examining a position during play from outside the package
  needs another exported way.

## Measured and removed

At commits before the one that renamed it, the simulator wrote
Reckoner's kind `rule`, so a command run at such a commit uses that word.

Every figure is of one changed player in one seat against three others,
2,400 games, paired with a baseline run on the same seed. Differences are
the changed player's mean final score, the candidate less the baseline,
with the 95% margin. "Old baseline" is the player with every switch on;
"new baseline" is the old one with `OverbidChance` and `SpoilWhenLost` off.
The code of each switch is in `main` at commit `cb2226d`. At that commit a
measurement is reproduced by, for example,
`just simulate -games 2400 -seed 1 -o FILE a=reckoner:OverbidChance=false reckoner reckoner reckoner`,
compared with the baseline `a=reckoner reckoner reckoner reckoner` on the same seed. All
four were measured against copies only.

**`OverbidChance`**, with its numbers `Alignment` and `LaterBidFloor`.
For a bid that would lead the bidding, it weighed the chance that a later
bidder goes higher and takes the choice of trump, from a Poisson guess at
each later bid. Off against the old baseline scored +0.67 ±0.34 (seed 1)
and +0.56 ±0.33 (seed 2). Raising `Alignment` to 0.9 gained +0.28 ±0.23
and `LaterBidFloor` to 0.6 gained +0.16 ±0.10 (seed 1), each making being
outbid look more likely, while switching the estimate off gained more: the
estimate was wrong in shape, not only in size. A new attempt needs, from
the simulator, how often a bid that led was then outbid, by hand size,
tricks unclaimed and number still to bid.

**`SpoilWhenLost`.** Once its bid was lost, the player played so that as
few opponents as possible made theirs. Off against the old baseline scored
+0.48 ±0.05 and +0.46 ±0.05, with the share of wins at 0.0% ±0.6% and
+0.2% ±0.7%. Each opponent gained +0.14 ±0.11 (seed 1): spoiling cost the
player more than three times what it cost each opponent, one point given up
for each trick, whoever the opponents are. A new attempt needs a measure of
the chance of winning late in a game, with risk by standing.

**`ReadNeeds`**, with its numbers `WillNeeding`, `WillOnTarget` and
`WillOver`. It judged how likely each opponent still to play was to take a
trick it could take, by whether it still needed tricks. Off against the new
baseline scored +0.68 ±0.45 and +0.72 ±0.47. With it on and `WillOnTarget`
raised from 0.15, the gain over the new baseline was +0.33 ±0.27 and
+0.46 ±0.28 at 0.5, +0.41 ±0.33 and +0.55 ±0.34 at 0.7, +0.37 ±0.37 and
+0.68 ±0.39 at 0.85: the weaker the reasoning, the better, and nothing beat
off. `WillOver` and `WillNeeding` at 1.0 changed nothing that could be
seen. The belief is true of the opponents measured, copies that duck once
they have their bid, so the fault is probably in how the belief was used;
this is a judgement. A new attempt needs a new use of the belief, and
opponents that are not copies.

**`AnticipateLost`**, with the helper `sureWinners`. It treated a bid as
lost as soon as the hand held more certain trump winners than the bid had
room for. Off against the old baseline scored +0.08 ±0.02 on both seeds;
against the new baseline every game played identically with it on or off.
A new attempt needs nothing: it had no effect once spoiling was gone.

**The three removals together**, old player against new in one seat:

| Opponents | Seed 1 | Seed 2 |
|---|---|---|
| `reckoner reckoner reckoner` | +1.56 ±0.56 | +1.62 ±0.55 |
| `reckoner random random` | +0.83 ±0.50 | +1.10 ±0.51 |
| `random random random` | +0.77 ±0.47 | +0.41 ±0.47 |

The share of wins did not fall clearly in any of the six.

**`ReadBids`, kept**, always on, with its numbers `BidPressure`,
`MinBidScale` and `MaxBidScale`: it scales a hand's worth by how much the
bids already made claim. Off scored −1.17 ±0.50 and −0.99 ±0.52 against the
old baseline, and −1.29 ±0.50 and −1.20 ±0.51 against the new one.

## The numbers

The judged numbers were tried one at a time, in the old player, on seed 1,
against copies; none was confirmed on a second seed or measured in the new
player. The rows for `RuffVoid` and `RuffSingleton` describe the old model
of trumping, in which a trump could ruff only a side suit held void or
singleton, once; `RuffSingleton` is gone. Three of them were measured
again in a recent player: see "Two faults of the valuation, corrected".

| Number | Default | Tried | Score |
|---|---|---|---|
| `FollowDiscount` | 0.85 | 0.7 | −0.77 ±0.55 |
| | | 1.0 | −1.08 ±0.54 |
| | | 1.15 | −3.39 ±0.70 |
| `SuitLedChance` | 0.25 | 0.18 | +0.79 ±0.72 |
| | | 0.35 | −4.06 ±0.72 |
| `LaterRoundDiscount` | 0.6 | 0.4 | −2.44 ±0.79 |
| | | 0.8 | +0.10 ±0.89 |
| `SideLength` | 0.3 | 0.1 | +0.11 ±0.19 |
| | | 0.6 | −0.62 ±0.27 |
| `RuffVoid` | 0.6 | 0.4 | +0.21 ±0.43 |
| | | 0.8 | −1.64 ±0.53 |
| `RuffSingleton` | 0.3 | 0.15 | −0.07 ±0.32 |
| | | 0.5 | +0.09 ±0.45 |
| `BidPressure` | 0.5 | 0.25 | −0.41 ±0.37 |
| | | 0.8 | +0.36 ±0.37 |
| `MaxBidScale` | 1.3 | 1.6 | +0.02 ±0.03 |
| `NoTrumpsChance` | 0.1 | 0.25 | −0.35 ±0.22 |

Why a change that raised the bids lost is measured in "Why higher bids
lose" below.

## Why higher bids lose

### What was measured before the probe

All at commit `c4d936a`, 2,400 games, `a=<candidate> reckoner reckoner reckoner`
against the baseline `a=reckoner reckoner reckoner reckoner` on the same seed, compared by
`just simulate compare <baseline> <candidate>`.

**The earlier evidence is weaker than it reads.** Of the ten numbers in
"The numbers", only `FollowDiscount`, `NoTrumpsChance` and `BidPressure`
touch bidding alone. The other seven feed `worth`, which card play uses
too, so a change to one of them changed the play along with the bids. No
number moves the bid of the seat that chooses trump on its own. All of them
were tried in the old player, on one seed.

**`FollowDiscount` in the present player, both directions lose:**

| Value | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins |
|---|---|---|---|---|
| 0.7 (lower bids) | −0.79 ±0.47 | −0.2% ±1.4% | −0.96 ±0.46 | −2.2% ±1.3% |
| 1.0 (higher bids) | −0.83 ±0.47 | −1.7% ±1.4% | −0.29 ±0.46 | −1.5% ±1.3% |

At 1.0 the share of bids made by a seat that did not choose trump fell at
hands of 8 cards and fewer (5 cards: 58.0% to 55.4%; 8 cards: 51.5% to
49.2%) and rose slightly at 12 and 13 (45.6% to 46.4%; 43.3% to 44.1%). One
factor for every hand size cannot fit both ends.

**The bid is already the most common result.** Baseline, seed 1,
`just simulate bids -by chose -each-bid -player a=reckoner <record>`:

| Chose trump | Bid | n | One under | Made | One over | Two or more over |
|---|---|---|---|---|---|---|
| no | 0 | 15,679 | | 72.8% | 19.5% | 7.7% |
| no | 1 | 18,389 | 25.9% | 47.5% | 15.1% | 11.6% |
| no | 2 | 9,234 | 18.6% | 45.3% | 14.6% | 15.2% |
| no | 3 | 2,822 | 24.2% | 38.6% | 12.3% | 10.8% |
| no | 4 | 429 | 22.4% | 28.0% | 9.3% | 6.8% |
| yes | 2 | 4,143 | 19.1% | 54.6% | 16.3% | 8.7% |
| yes | 3 | 4,363 | 15.3% | 46.2% | 19.5% | 16.5% |
| yes | 4 | 3,418 | 14.5% | 44.4% | 18.4% | 18.9% |
| yes | 5 | 1,340 | 13.4% | 43.1% | 18.6% | 19.1% |

"Under" is fewer tricks than the bid, the table's `high` columns; "over" is
more, its `low` columns.

- In every row the bid is the likeliest number of tricks. The spread of
  tricks has a long tail upwards, so its mean lies above its most likely
  value. Mean tricks above mean bid is what a player that bids its most
  likely result shows, and is not a sign that it bids too low.
- The tail is longer than the hands make it: a player past its bid takes
  every trick it can, so one trick over becomes two or three.
- The share made falls as the bid rises: 72.8%, 47.5%, 45.3%, 38.6%, 28.0%
  for a seat that did not choose. A hand moved from a bid of 0 to 1 gives up
  a bid made almost three times in four.

**The table bids fewer tricks than there are.** At 13 cards the mean bids
are 4.58 for the chooser and 1.79 for each other seat, 9.95 of 13 tricks.

### The probe

Four fields of `reckoner.Settings` move the bid Reckoner chose by a whole
number of tricks, and nothing else: `LeadBidShift` for a bid that no
earlier bid equals or exceeds, `FollowBidShift` for every other bid, only at
hand sizes from `ShiftMinHand` to `ShiftMaxHand`. Which shift applies is
judged by the bid before it is moved, so +1 and −1 are measured on the same
hands. A moved bid that is not legal is not made. The choice of trump and
the play follow the bid made.

Each candidate is `a=reckoner:<fields> reckoner reckoner reckoner` against
`a=reckoner reckoner reckoner reckoner`, 2,400 games, seeds 1 and 2: against copies only.
Score and wins are the changed player's differences with 95% margins. The
verdict is "loses" when the score interval lies wholly below zero on both
seeds and "gains" when wholly above on both; "wins fall" is noted when the
interval of the wins difference lies wholly below zero on either seed. No
score interval contained zero, so no candidate was played again at 9,600
games.

| Candidate | Games | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins | Verdict |
|---|---|---|---|---|---|---|
| `LeadBidShift=1`, all hands | 2,400 | −5.45 ±0.97 | −4.7% ±2.0% | −5.07 ±1.00 | −5.2% ±2.0% | loses; wins fall |
| `LeadBidShift=1`, 2 to 5 | 2,400 | −6.32 ±0.63 | −6.7% ±1.6% | −6.16 ±0.63 | −4.9% ±1.6% | loses; wins fall |
| `LeadBidShift=1`, 6 to 9 | 2,400 | −1.19 ±0.55 | −0.5% ±1.6% | −0.84 ±0.55 | −0.5% ±1.5% | loses |
| `LeadBidShift=1`, 10 to 13 | 2,400 | +1.99 ±0.52 | +1.7% ±1.6% | +1.92 ±0.52 | +2.2% ±1.5% | **gains** |
| `LeadBidShift=-1`, all hands | 2,400 | −12.68 ±0.92 | −13.7% ±1.9% | −11.75 ±0.92 | −12.4% ±1.9% | loses; wins fall |
| `LeadBidShift=-1`, 2 to 5 | 2,400 | −5.03 ±0.58 | −6.1% ±1.5% | −4.61 ±0.56 | −5.6% ±1.4% | loses; wins fall |
| `LeadBidShift=-1`, 6 to 9 | 2,400 | −3.05 ±0.53 | −4.0% ±1.6% | −3.03 ±0.53 | −3.9% ±1.4% | loses; wins fall |
| `LeadBidShift=-1`, 10 to 13 | 2,400 | −4.62 ±0.49 | −5.1% ±1.5% | −4.10 ±0.50 | −4.5% ±1.4% | loses; wins fall |
| `FollowBidShift=1`, all hands | 2,400 | −18.31 ±0.94 | −15.9% ±1.8% | −18.59 ±0.95 | −14.9% ±1.7% | loses; wins fall |
| `FollowBidShift=1`, 2 to 5 | 2,400 | −15.58 ±0.65 | −13.4% ±1.6% | −15.31 ±0.62 | −11.8% ±1.5% | loses; wins fall |
| `FollowBidShift=1`, 6 to 9 | 2,400 | −3.94 ±0.51 | −3.5% ±1.5% | −4.30 ±0.52 | −4.5% ±1.4% | loses; wins fall |
| `FollowBidShift=1`, 10 to 13 | 2,400 | +1.25 ±0.49 | +0.4% ±1.4% | +1.05 ±0.49 | +1.4% ±1.5% | **gains** |
| `FollowBidShift=-1`, all hands | 2,400 | −8.29 ±0.69 | −8.4% ±1.7% | −8.40 ±0.69 | −8.0% ±1.6% | loses; wins fall |
| `FollowBidShift=-1`, 2 to 5 | 2,400 | −0.85 ±0.28 | +0.0% ±0.9% | −0.72 ±0.29 | −1.1% ±0.9% | loses; wins fall |
| `FollowBidShift=-1`, 6 to 9 | 2,400 | −2.77 ±0.46 | −2.5% ±1.3% | −2.93 ±0.46 | −3.6% ±1.3% | loses; wins fall |
| `FollowBidShift=-1`, 10 to 13 | 2,400 | −4.63 ±0.44 | −5.6% ±1.4% | −4.69 ±0.43 | −4.6% ±1.3% | loses; wins fall |

A range is `ShiftMinHand` and `ShiftMaxHand`; "all hands" leaves them at
2 and 13.

**The opponents' score difference** for the whole-range candidates, the
row of the three unchanged players:

| Candidate | Seed 1 | Seed 2 |
|---|---|---|
| `LeadBidShift=1` | −0.40 ±0.48 | −0.50 ±0.47 |
| `LeadBidShift=-1` | +0.54 ±0.45 | +0.61 ±0.45 |
| `FollowBidShift=1` | +0.48 ±0.43 | +0.32 ±0.43 |
| `FollowBidShift=-1` | +0.15 ±0.35 | −0.25 ±0.34 |

**Bids against tricks** for the whole-range candidates, seed 1, the
changed player's two rows of `bids -by chose`. The rows group rounds by
whether the player chose trump, so a shift that changes who wins the
bidding changes the size of each group.

| Player | Chose trump | n | Made | Mean bid | Mean tricks |
|---|---|---|---|---|---|
| baseline | yes | 15,778 | 48.4% | 3.05 | 3.35 |
| baseline | no | 46,622 | 54.8% | 1.02 | 1.24 |
| `LeadBidShift=1` | yes | 21,697 | 40.3% | 3.59 | 3.43 |
| `LeadBidShift=1` | no | 40,703 | 53.3% | 1.09 | 1.24 |
| `LeadBidShift=-1` | yes | 6,179 | 42.3% | 2.84 | 2.94 |
| `LeadBidShift=-1` | no | 56,221 | 52.2% | 0.96 | 1.32 |
| `FollowBidShift=1` | yes | 17,117 | 48.5% | 3.00 | 3.29 |
| `FollowBidShift=1` | no | 45,283 | 43.2% | 1.56 | 1.40 |
| `FollowBidShift=-1` | yes | 15,845 | 48.3% | 3.04 | 3.34 |
| `FollowBidShift=-1` | no | 46,555 | 50.9% | 0.66 | 1.21 |

**Reproducing them**, at the commit on `main` that added the probe:

```
just simulate -games 2400 -seed 1 -o ~/runs/base-s1.jsonl a=reckoner reckoner reckoner reckoner
just simulate -games 2400 -seed 1 -o ~/runs/lead1-large-s1.jsonl a=reckoner:LeadBidShift=1,ShiftMinHand=10,ShiftMaxHand=13 reckoner reckoner reckoner
just simulate -games 2400 -seed 1 -o ~/runs/lead1-s1.jsonl a=reckoner:LeadBidShift=1 reckoner reckoner reckoner
just simulate compare ~/runs/base-s1.jsonl ~/runs/lead1-large-s1.jsonl
just simulate compare ~/runs/base-s1.jsonl ~/runs/lead1-s1.jsonl
just simulate bids -by chose -player a=reckoner ~/runs/base-s1.jsonl
just simulate bids -by chose -player a=reckoner:LeadBidShift=1 ~/runs/lead1-s1.jsonl
```

The first compare gives a row of the first table, the second a row of the
opponents' table from its unmarked row, and the two `bids` commands rows of
the last table. Seed 2 and the other candidates differ only in `-seed` and
the fields.

The code of the probe is only at the commit on `main` before the one that
corrected the valuation of trumps. The figures of the two sections below
that use the probe or the calibration cannot be reproduced from `main`. The
own-table and neighbour figures for `RuffVoid` and `TrumpLaterDiscount` can,
from the present code, with the numbers given on the command line;
`TrumpLaterDiscount=0.6` is the discount used before the correction.

### What the probe was measuring

The probe's gain at hands of 10 to 13 had two parts, and only one was a
fault in the player. Measured with the probe, 2,400 games, seeds 1 and 2,
score difference of the changed seat with its 95% margin:

| Candidate (hands of 10 to 13) | Against three of the present player | Against three that use the same shift |
|---|---|---|
| `LeadBidShift=1` | +1.99 ±0.52, +1.92 ±0.52 | +0.94 ±0.47, +1.49 ±0.48 |
| `FollowBidShift=1` | +1.25 ±0.49, +1.05 ±0.49 | +0.19 ±0.50, −0.31 ±0.50 |
| both | +3.24 ±0.71, +2.97 ±0.71 | −2.00 ±0.73, −2.43 ±0.73 |

Both shifts together lose two points once every seat uses them: most of
that gain is one seat claiming the tricks a cautious table leaves
unclaimed, and it does not survive the table changing. A shift is also a
correction stacked on the valuation. No shift was built. Building both was
rejected because the new player would lose to the old one in its own
table; building the leading shift alone because it patches the symptom at
four hand sizes and leaves play, which uses the same valuation,
uncorrected. With the valuation corrected (below), neither shift gains any
more, which shows that the leading shift was the same fault seen from
outside.

### The cause: trumps valued too low

A throwaway calibration, in a scratch copy outside the repository, set the
chance `worth` gave each card at the deal against how often the card won a
trick, by hand size, by whether the seat chose trump, and by kind of card.
Its code was not kept: a lasting version belongs in the simulator and needs
an exported way to ask the player for a hand's worth.

**Trumping, counted round by round.** `worth` gave a low trump a chance to
win by trumping only where the hand held none or one of a side suit, at
fixed chances (`RuffVoid`, `RuffSingleton`) that did not grow with the
number of tricks to come. In a large hand a suit is led three or four
times, so a hand trumps the third round of a suit it holds two of, and
trumps a suit it is void in more than once. At hands of 10 to 13: a low
trump in a holding of four or five was given 0.287 by the seat that chose
trump and won 0.384 of the time; 0.083 against 0.320 for the other seats;
in a holding of one to three, 0.051 against 0.179.

Now, for each side suit with a card still unseen, a hand that holds
`length` of it may trump its rounds `length+1`, `length+2` and so on, no
more than there are cards of it left. The chance of each is `RuffVoid`
times the chance that the suit is led at least that many times in the
tricks left, each trick led in the suit with chance `SuitLedChance`
independently. The chances go to the trumps held, the largest to the
lowest trump. `RuffVoid` is now the chance that a trump wins when it trumps
a suit the hand has run out of; `RuffSingleton` was deleted, since the
count of rounds does its work.

The rule in one seat, by `RuffVoid`:

| `RuffVoid` | Against three of the present player | Own table: the seat with the rule less the seat without |
|---|---|---|
| 0.5 | +1.26 ±0.58, +1.57 ±0.57 | |
| **0.6** | **+2.48 ±0.60, +2.52 ±0.60** | **+1.68 ±0.61, +1.36 ±0.59** |
| 0.7 | +3.27 ±0.74, +3.32 ±0.76 | +1.69 ±0.74, +1.60 ±0.74 |
| 0.8 | +3.76 ±0.86, +4.20 ±0.89 | +0.01 ±0.86, +0.99 ±0.88 |
| 0.9 | +3.63 ±0.96, +4.45 ±0.97 | −1.84 ±0.96, −2.01 ±0.97 |
| 1.0 | +2.97 ±1.05, +3.29 ±1.05 | −5.71 ±1.05, −4.67 ±1.04 |

Mixed line-up at 0.6: +3.18 ±0.53, +3.72 ±0.52. Values above 0.7 beat the
present player by more and then lose in their own table, the same pattern
as the shifts. Between neighbours, each in a table of the other: 0.7 in a
table of 0.6 scored +0.40 ±0.54 and +0.10 ±0.55; 0.5 in a table of 0.6,
−0.44 ±0.51 and −0.46 ±0.49; 0.6 in a table of 0.7, +0.07 ±0.55 and
−0.32 ±0.55; 0.8 in a table of 0.7, −0.41 ±0.61 and −0.70 ±0.60. Nothing
separates 0.6 from 0.7, so the number did not move.

**A trump waiting behind a higher trump: `TrumpLaterDiscount`, 0.8.** A
card that can win only after a higher card an opponent holds has been
played is discounted by `LaterRoundDiscount`, 0.6, for each such card. For
a side suit that is about right: the second-highest card of a side suit of
three or four was given 0.647 and won 0.525. A trump is harder to force out
and has the whole round to wait. With trumping by rounds in place, at
hands of 10 to 13, the seat that chose trump, trump holdings of four or
five: the second-highest trump out was given 0.732 and won 0.907 of the
time; the third, 0.484 against 0.819.

On top of trumping by rounds, against three players with that alone, and in
its own table (the seat with the number less the seat without, among three
with it):

| `TrumpLaterDiscount` | Against three with trumping by rounds alone | Own table |
|---|---|---|
| 0.7 | +2.10 ±0.46, +1.69 ±0.47 | +1.81 ±0.45, +1.66 ±0.46 |
| **0.8** | **+4.19 ±0.64, +3.93 ±0.64** | **+2.67 ±0.61, +2.59 ±0.60** |
| 0.9 | +5.49 ±0.79, +5.09 ±0.76 | +2.18 ±0.70, +1.90 ±0.73 |
| 1.0 | +3.62 ±0.84, +3.40 ±0.84 | −1.02 ±0.77, −0.92 ±0.79 |

Between neighbours: 0.7 in a table of 0.8 scored −1.09 ±0.50 and
−1.18 ±0.49; 0.9 in a table of 0.8, +0.21 ±0.52 and +0.30 ±0.55; 0.85 in a
table of 0.8, +0.31 ±0.39 and +0.25 ±0.41; 0.8 in a table of 0.9,
−0.13 ±0.50 and −0.33 ±0.52. 0.8 clearly beats 0.7; nothing separates 0.8
from 0.9, so the smaller move was taken. Raising `LaterRoundDiscount` for
every suit was rejected, since side-suit cards are not undervalued.

**Both together are the default, with no switch.** One seat with both:

| Line-up | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins |
|---|---|---|---|---|
| Against three of the previous player | +7.16 ±0.80 | +6.0% ±1.9% | +7.40 ±0.79 | +6.4% ±1.8% |
| Mixed, `a=<candidate> reckoner random random` | +4.82 ±0.67 | +6.0% ±1.8% | +5.87 ±0.67 | +6.6% ±1.8% |
| Own table: the new player less the previous one, among three new | +4.22 ±0.80 | +5.3% ±1.8% | +3.44 ±0.80 | +4.1% ±1.7% |

The three unchanged players in the first line-up: +0.42 ±0.40 and
+0.58 ±0.40. The probe's shifts on the new player, hands of 10 to 13,
among three of the new player: `LeadBidShift=1` −0.69 ±0.57 and
−0.34 ±0.57; `FollowBidShift=1` −1.86 ±0.47 and −2.18 ±0.49. What the
calibration still shows is under "Known simplifications".

## Two faults of the valuation, corrected

The calibration report showed two faults, both now corrected, with no
switch and no new number:

- **A side-suit card is protected for the round on which it would win.**
  `unruffed` takes the round: an opponent can trump round `r` of a suit if
  it holds fewer than `r` cards of it and holds a trump. A card that wins
  by rank after `wait` higher cards have been drawn uses round `wait + 1`;
  one that wins by length after `rounds` cards held above it uses round
  `rounds + 1`. Before, every card used the first round.
- **A certain winner is not scaled.** `scaled` leaves a chance of 1 at 1,
  in the bidding, the choice of trump and `DealWorth`: neither the bids of
  others nor `FollowDiscount` can change a card nothing unseen beats.
  Before, the highest trump out was given 0.850 by a seat that did not
  choose trump.

Each figure is the changed seat's mean final score less the unchanged
seat's, with its 95% margin, seed 1 then seed 2, at 2,400 games unless
9,600 is stated. Copies: the candidate against three of the base player.
Own table: the candidate less the base player in one seat, among three of
the candidate. Mixed: the candidate, one base player and two random
players. They were played by a temporary build with switches, checked to
play the same games as `main` with the switches off, so the records replay
only under that build; the figures are kept, not the records.

**The round of trumping**, against the previous player:

| Line-up | Seed 1 | Seed 2 |
|---|---|---|
| Copies | +2.81 ±0.71 | +3.32 ±0.73 |
| Own table | +2.46 ±0.71 | +3.49 ±0.72 |
| Mixed | −0.09 ±0.66 | −0.38 ±0.67 |
| Mixed, 9,600 games | −0.22 ±0.34 | +0.05 ±0.34 |

Rejected: the round for winning by rank only (copies +2.34 ±0.70 and
+2.98 ±0.72, own table +2.11 ±0.70 and +3.34 ±0.71, mixed at 9,600 games
−0.41 ±0.33 and −0.21 ±0.33); and a weaker form with a strength, whose gain
rose with the strength up to full strength, which needs no number:

| Strength | Copies | Own table |
|---|---|---|
| 0.25 | +0.89 ±0.49, +1.47 ±0.47 | +1.00 ±0.47, +1.19 ±0.47 |
| 0.5 | +1.80 ±0.60, +2.57 ±0.61 | +2.07 ±0.60, +2.52 ±0.59 |
| 0.75 | +2.38 ±0.68, +3.22 ±0.68 | +1.78 ±0.67, +3.22 ±0.66 |
| 1 (built) | +2.81 ±0.71, +3.32 ±0.73 | +2.46 ±0.71, +3.49 ±0.72 |

**A certain winner not scaled**, 9,600 games:

| Base player | Line-up | Seed 1 | Seed 2 |
|---|---|---|---|
| The previous player | Copies | +0.19 ±0.09 | +0.06 ±0.09 |
| | Own table | +0.17 ±0.09 | +0.06 ±0.09 |
| With the round of trumping | Copies | +0.15 ±0.08 | +0.12 ±0.08 |
| | Own table | +0.14 ±0.08 | +0.15 ±0.08 |
| | Mixed | +1.42 ±0.12 | +1.44 ±0.12 |

Rejected: exempting a certain winner from `FollowDiscount` but not from
the scaling by bids made (copies +0.07 ±0.06 and +0.06 ±0.06, own table
+0.07 ±0.06 and +0.07 ±0.06). It needs a second scaling function and gains
half as much.

**Both together**, against the previous player:

| Line-up | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins |
|---|---|---|---|---|
| Copies | +3.04 ±0.72 | +2.9% ±1.8% | +3.59 ±0.74 | +4.6% ±1.8% |
| Own table | +2.69 ±0.72 | +3.7% ±1.7% | +3.65 ±0.73 | +3.6% ±1.7% |
| Mixed | +1.56 ±0.68 | +0.3% ±1.8% | +1.17 ±0.69 | +2.4% ±1.9% |

**Numbers measured in the previous player**, from the command line, on two
seeds:

| Candidate | Copies | Own table | Mixed |
|---|---|---|---|
| `SuitLedChance=0.18` | +1.12 ±0.80, +1.64 ±0.79 | +1.14 ±0.82, +1.33 ±0.80 | −1.31 ±0.71, −2.22 ±0.72 |
| `BidPressure=0.8` | −0.60 ±0.36, −0.39 ±0.36 | −0.64 ±0.36, −0.61 ±0.37 | −2.00 ±0.37, −2.21 ±0.36 |

`SuitLedChance=0.18` gains against copies and in its own table and clearly
loses in mixed, with the share of wins down 3.3% ±1.9% and 3.1% ±1.9%
there and 2.0% ±1.8% in own table on seed 1: not moved. `BidPressure=0.8`
loses everywhere: not moved. Neither was measured again with the two
corrections in.

**`LaterRoundDiscount=0.8` with the round of trumping in** loses: copies
−4.01 ±0.60 and −3.70 ±0.62, own table −5.00 ±0.65 and −4.13 ±0.66. The
report shows the second and third cards of a side suit given too little,
and raising this number is the obvious answer; it is the wrong one. A
player does better valuing those cards below how often they win: how often
a card won is not what it is worth to a player that must make its bid
exactly.

## Porting three v2 players

Every result so far is against copies of Reckoner or the random player. A
player tuned only against itself can come to depend on its own habits. The
v2 players play differently, so three of them are ported: Strategic,
Tactician and Heuristic. They give Reckoner other opponents, and are
offered to hosts in new games as personalities of their own (D-01). They are ported by
behaviour, from v2's code and `v2-behaviour-ai.md`, not translated line by
line.

v2's Reckoner is not ported. It was made from Strategic on 2026-01-05, and
the two still share the same play. They split the next day: Strategic's
bidding was reworked (card values scaled to the hand size, opponents' bids
weighed by how far they stray, the history read by bids made, less
overbidding), while v2's Reckoner gained a bidding model with two modes,
picking trump and following. Nothing measured whether the original changes
helped. The name is now the new strong player's.

Measured on 2026-12-14 with v2's simulator, built from `nommie-v2` at
`01c1a97`. Each deal was played under every listed seating, so both sides
held the same cards from the same seats. Score is the mean final score per
seat of the first player less the second's, with its 95% margin:

| Line-up | Games | Score | Share of wins (fair share) |
|---|---|---|---|
| v2 Reckoner, two against two Strategic, six seatings | 12,000 | −6.73 ±0.51 | 40.4% (50%) |
| Strategic, one against three Tactician | 8,000 | +4.23 ±0.62 | 28.7% (25%) |
| v2 Reckoner, one against three Tactician | 8,000 | +3.15 ±0.60 | 27.6% (25%) |
| Strategic, two against two Tactician | 4,000 | +2.53 ±0.75 | 52.5% (50%) |
| v2 Reckoner, two against two Tactician | 4,000 | −6.28 ±0.73 | 40.7% (50%) |
| Heuristic, two against two Tactician | 4,000 | −44.76 ±0.75 | 6.5% (50%) |

Strategic and Tactician are close to each other and differ in how they
play. Heuristic is far weaker, the low end of an opponent pool. Tactician
breaks ties in its bids at random, so its games do not replay exactly; at
these sizes that does not matter. The ranking is v2's engine. The ported
players are measured again in this simulator, against Reckoner as well.

The figures above were played with a fault in v2's rules left in: where the
first three bids already came to more than the hand size, v2 refused the
dealer a bid of 0, which `docs/game-rules.md` allows. With it left in,
Strategic scores over a point less and bids more in small rounds. Correct
it in a copy of v2 before checking Tactician or Heuristic against v2's
figures.

### Strategist, ported from Strategic

Built. Faithful to v2 but for two differences, each measured in v2's
simulator with the fault above corrected, two seats against two, 9,600
games for each pair of seats:

- **It uses the shared facts**, so the cards of the trick in progress count
  as seen and a seat that has just failed to follow is known void. v2 read
  completed tricks only. The variant scored −0.38 ±0.51 in one pair of
  seats and +0.94 ±0.50 in the other, a mean of +0.28 ±0.36: no clear
  difference.
- **No card is worth more than one that ranks above it.** v2 raised the
  low cards of a small round so far that a ten or a jack passed the queen
  in rounds of up to five cards, and the ace in a round of two. The raised
  values of seven to jack are limited to the queen's. Against the
  uncorrected player: 152.39 against 150.84 on one seed, 152.26 against
  150.64 on another. Raising the queen to the jack's value instead, with
  all limited to the king's, gained only 0.66 and 0.42.

In this simulator, four copies, 4,800 games, seed 1: mean score 152.69,
bids made 41.0%, mean bid 1.80, mean tricks 1.77, no round with no trumps,
every row by hand size and chooser within 0.02 of v2's. The longest
decision with `-workers 1` is 0.39 ms. Reckoner and the random player play
exactly as before.

Against Reckoner, 2,400 games of each line-up, mean score and share of
wins:

| Line-up | Seed | Reckoner | Strategist | Random |
|---|---|---|---|---|
| `reckoner strategist strategist strategist` | 1 | 200.87, 80.0% | 153.38, 6.7% | |
| | 2 | 200.57, 79.7% | 153.49, 6.8% | |
| `strategist reckoner reckoner reckoner` | 1 | 194.15, 32.5% | 154.73, 2.4% | |
| | 2 | 194.78, 32.6% | 154.54, 2.3% | |
| `reckoner reckoner strategist strategist` | 1 | 197.02, 46.6% | 154.07, 3.4% | |
| | 2 | 197.66, 46.9% | 154.01, 3.1% | |
| `reckoner strategist random random` | 1 | 180.62, 78.6% | 154.70, 21.4% | 84.25, 0.0% |
| | 2 | 179.92, 77.6% | 154.10, 22.4% | 83.99, 0.0% |

Strategist scores about 154 whoever it sits with; Reckoner is about 40
points stronger.

### Tactician, ported exactly

Built, under its own name. Every rule and number is v2's, weaknesses
included, so that it is a different opponent and the port can be proved.
It bids boldly when its hand could top the bidding and modestly when not,
and in play tries to win or to lose each trick, waiting while it needs few
of those left. It keeps v2's one use of chance: of two allowed bids equally
near its target, it draws one from the generator it is given (4.5% of
bids), so games still replay. The shared facts change nothing here: it
reads the cards gone and the suits shown out only when it leads, when no
trick is in progress. Code in v2 that can change no choice is left out.

Three corrections were tried on throwaway code of the port, two seats of
the corrected player against two of the original, 9,600 games on each of
seeds 1 and 2. None is in the player; an improvement is a later unit,
measured and with a raised version:

| Correction | Score against the original |
|---|---|
| The chance that an opponent is out of a suit allows for cards never dealt | +0.43 ±0.52, +0.39 ±0.52 |
| It discards its highest card when it wants no more tricks, where v2 keeps aces and kings | −3.43 ±0.51, −3.32 ±0.52 |
| No raised estimate for hands of ten cards and more | −3.75 ±0.51, −3.57 ±0.51 |

The throwaway code made the same choice as a copy of v2, with the fault in
its rules corrected, in every one of 1,040,000 bids, 260,000 trumps and
7,360,000 cards. The port played the throwaway code's games exactly: four
copies, 4,800 games, seed 1, mean score 152.32, bids made 40.9%, mean bid
1.86, mean tricks 1.77; v2 gave 152.48 ±0.23. The longest decision with
`-workers 1` is 0.71 ms. Reckoner, Strategist and the random player play
exactly as before.

Against Reckoner and Strategist, 2,400 games of each line-up, mean score
and share of wins:

| Line-up | Seed | Reckoner | Strategist | Tactician | Random |
|---|---|---|---|---|---|
| `reckoner tactician tactician tactician` | 1 | 198.85, 79.5% | | 152.67, 6.8% | |
| | 2 | 199.34, 78.2% | | 153.15, 7.3% | |
| `tactician reckoner reckoner reckoner` | 1 | 194.97, 32.7% | | 150.93, 1.8% | |
| | 2 | 195.05, 32.6% | | 151.40, 2.2% | |
| `reckoner reckoner tactician tactician` | 1 | 197.48, 46.7% | | 152.47, 3.3% | |
| | 2 | 196.85, 46.1% | | 152.75, 3.9% | |
| `strategist strategist tactician tactician` | 1 | | 155.87, 25.7% | 153.11, 24.3% | |
| | 2 | | 155.92, 25.7% | 154.14, 24.3% | |
| `reckoner strategist tactician random` | 1 | 187.87, 74.7% | 156.80, 16.3% | 148.91, 9.0% | 81.42, 0.0% |
| | 2 | 187.15, 73.6% | 157.22, 16.1% | 149.06, 10.3% | 81.93, 0.0% |

Tactician scores 151 to 153 against Reckoner, 44 to 46 points below it.
It is 1.8 to 2.8 below Strategist two against two, and about 8 below it in
the mixed table.

### Heuristic, ported exactly but for its discard

Built, under its own name. It is a simple player: it bids from the shape of
its hand and not its high cards, leads the lowest card of its longest suit,
and following tries to take the trick only while it still needs tricks,
otherwise playing low. Every other rule and number is v2's, weaknesses
included. Three things differ:

- **The discard is corrected.** Out of the suit led and not trumping on
  purpose, v2 played its first card by suit order and then rank: its
  lowest club if it held one, even where clubs were trumps and the card
  took a trick it did not want. Heuristic plays its lowest-ranked card that
  is not a trump, and a trump only when it holds nothing else. Two seats of
  the corrected player against two of the original, 9,600 games on each of
  seeds 1 and 2: +4.09 ±0.48 and +3.32 ±0.49.
- **Equal longest suits are settled by a draw when it leads**, from the
  generator it is given, so games still replay. v2 calls itself
  deterministic but took the suit from a Rust `HashMap`, whose order is
  random; that settled 34% of its leads, leaning to the later suits (56% to
  44% between two), worth about half a point. Always the first or always
  the last of the equal suits was rejected: it would tell an opponent which
  suit is led.
- **The bid and the trump score are written in their simple form.** v2's
  "high card" score never looks at a rank. Its estimate comes to
  `0.9 · min(0.4·longest + 0.45·suits held, 0.6·hand size)`, the same
  nearest bid for every one of the 2,375 ways a hand of 2 to 13 cards can
  be split among the suits, and its trump score to the longest suit, the
  first of equals.

Two other corrections were measured, two seats against two, 9,600 games on
each of seeds 1 and 2, and are not made. Both are choices v2 made on
purpose and the gains are small; an improvement is a later unit, measured
and with a raised version:

| Correction | Against | Score |
|---|---|---|
| It never chooses no trumps | v2's player | +0.90 ±0.48, +0.25 ±0.49 |
| It stops playing a trump that cannot win while it needs tricks | the ported player | +1.48 ±0.49, +0.70 ±0.50 |

Throwaway code made the same choice as a copy of v2, with the fault in its
rules corrected and the discard changed, in 998,400 bids, 249,600 trumps
and 7,065,600 cards among four Heuristics, and in 156,000 bids and
1,104,000 cards against Tactician, Strategic and the random player. The
port played the throwaway code's games exactly, in three runs: four
copies, 4,800 games, seed 1, mean score 109.33, bids made 24.4%, mean bid
2.39, mean tricks 1.77, where v2 gave 109.67 ±0.21. The longest decision
with `-workers 1` is 0.57 ms. Reckoner, Strategist, Tactician and the
random player play exactly as before.

Against the others, 2,400 games of each line-up, mean score and share of
wins:

| Line-up | Seed | Reckoner | Strategist | Tactician | Heuristic | Random |
|---|---|---|---|---|---|---|
| `reckoner heuristic heuristic heuristic` | 1 | 201.40, 98.8% | | | 110.14, 0.4% | |
| | 2 | 201.63, 98.7% | | | 110.53, 0.4% | |
| `heuristic reckoner reckoner reckoner` | 1 | 196.13, 33.3% | | | 110.00, 0.0% | |
| | 2 | 196.19, 33.3% | | | 109.19, 0.1% | |
| `reckoner reckoner heuristic heuristic` | 1 | 198.57, 49.9% | | | 109.57, 0.1% | |
| | 2 | 198.52, 49.9% | | | 109.84, 0.1% | |
| `tactician tactician heuristic heuristic` | 1 | | | 156.00, 47.0% | 109.23, 3.0% | |
| | 2 | | | 156.44, 47.4% | 109.97, 2.6% | |
| `heuristic heuristic random random` | 1 | | | | 117.60, 46.5% | 81.42, 3.5% |
| | 2 | | | | 118.32, 46.5% | 81.71, 3.5% |
| `reckoner strategist tactician heuristic` | 1 | 198.96, 80.3% | 158.54, 10.3% | 156.08, 9.0% | 111.48, 0.4% | |
| | 2 | 199.20, 79.1% | 158.40, 10.9% | 155.76, 9.7% | 111.63, 0.3% | |

Heuristic scores about 110 whoever it sits with, about 90 points below
Reckoner, 46 to 47 below Tactician and 36 to 37 above the random player.
It sits between the two as an opponent for hosts.

## Versions shown to players

Each personality has a version that players see, so that they can tell
when an AI player differs from the one they last played. It is for
players, not for the simulator, which names configurations itself. Agreed
on 2026-12-14, and built (`docs/adr/` holds the record of where the
version lives):

- **The form is major.minor**, two whole numbers that each count up: 1.4,
  2.1 and 2.10 are all versions, and 2.10 follows 2.9. A major change
  raises the first and sets the second to 0.
- **Major or minor is asked, not decided.** The design session of every
  unit that changes how a player plays asks which it is and records the
  answer in the plan. A rule is written here once the answers show a
  pattern. No test checks that the version was raised.
- **The current version is in the code**, in `internal/ai`, one for each
  personality and not for each difficulty, since difficulty is a setting
  of the same player. A table of versions, as v2 had in `ai_profiles`,
  would be a second copy to keep in step with every deployment.
- **The seat keeps a copy.** `game_seats` gains `ai_version_major` and
  `ai_version_minor`, nullable `smallint`, beside `ai_personality` and
  `ai_difficulty`, with checks that they are set exactly when the
  personality is. Two integers, because text sorts 1.10 before 1.9 and a
  number makes 2.10 equal 2.1. A separate table of AI seats was weighed and
  rejected: "a seat is an AI exactly when it has an AI row" cannot be a
  `CHECK`, as it is now on one row, and every read and write of the seats
  would touch two tables.
- `engine.AI` carries the version as a label it never reads, as it holds
  the personality. The API's `AiPlayer` carries the two numbers; no request
  carries one.
- **The version is stamped when the seat is filled or changed**, by the
  host or for a human who left, **and again when the game starts**, so a
  deployment while a game waits in the lobby does not leave the label
  stale. The game service stamps it on the action: `StartGame` carries a
  version for each seat, which the engine copies onto the AI seats. A
  deployment during play leaves it stale for the rest of that game; that
  is accepted.
- **A stored version is read as it is**, never checked against the code.
  The schema checks only that it is whole.
- **A game does not start while a seat holds an AI player that is not
  offered** (`ai.Offers`): the refusal is `AI_NOT_OFFERED`, the pregame
  lists such seats in `unoffered_ai_seats`, and the setup page marks them
  "No longer available" and disables "Start game". A started game cannot
  stop, so there the default player plays such a seat.
- **Players see it in two places:** under the seat's name in the setup
  page's seat list, and in the scores panel at the table and on Game Over,
  each as the personality and the version ("Reckoner 1.0"). Not on the
  seat plates, in the host's AI menu or in the lobby's lists.
- Removing an AI seat removes its version with the rest of its row. A
  human who takes the seat back clears it, and a later AI is stamped
  afresh.
- **No history is kept apart from the seats.** Finished games keep their
  seat rows, so the version last played against is a query, written when a
  page needs it.
- Reckoner and the random player started at 1.0: no player had seen a
  version, so there was nothing yet to differ from. A ported player starts
  at the version it had reached in v2: Strategist at 1.3, Tactician at
  1.4. Heuristic starts at 1.1, one minor version above v2's 1.0, for its
  corrected discard.

## Sampling card play, measured

Before the sampling unit was designed, a throwaway prototype asked whether
sampling is worth a large effort, given that cards are dealt evenly and so
little can be inferred about where they lie. Its code was not kept; the
sampling unit builds its own.

**What the prototype did.** For each card play, it dealt the unseen cards
at random N times, keeping to the voids shown. For each distinct option it
played the round to its end with every seat playing as Reckoner does, and
chose the option with the best mean round score. Cards of one suit with no
live card between them counted as one option. Its settings:

- `SamplePlay=N`: sample card play with N deals.
- `Deviate=k`: keep Reckoner's own choice unless the sampled best beats it
  by k standard errors.
- `SampleBid=N`, `SampleTrump=N`: the same for the bid (Reckoner's bid ±2)
  and for the choice of trump.
- `BidTemp=t`: weight each sampled deal by how likely the others' bids and
  trump choice were under Reckoner's bidding.
- `Cheat=true`: use the real hands instead of a sample, an upper bound
  only.

With sampling off it played byte for byte the same games as `main` at
7303f2f.

**Upper bounds and first trials.** Seed 1, 2,400 games, the candidate
against three Reckoners. Reckoner there scores 191.22 and wins 25.6%:

| Candidate | Score gain | Share of wins |
|---|---|---|
| Card play sees all hands | +56.49 ±0.79 | 90.5% |
| Trump choice sees all hands | +17.08 ±0.51 | 47.9% |
| Bidding sees all hands | +83.81 ±0.99 | 99.1% |
| `SamplePlay=10` | +7.91 ±0.90 | 34.8% |
| `SamplePlay=30` | +14.74 ±0.87 | 44.2% |
| `SamplePlay=10,Deviate=1` | +10.21 ±0.79 | 36.7% |
| `SamplePlay=10,BidTemp=1` | +3.57 ±0.93 | 29.4% |
| `SamplePlay=30,BidTemp=1` | +10.31 ±0.92 | 37.4% |
| `SampleTrump=20` | +2.40 ±0.40 | 27.7% |
| `SampleBid=20` | +3.66 ±0.97 | 28.9% |

Sampling card play gains more than any change to the valuation so far (the
trump correction was worth about seven points). Bidding and trump gain
little, and weighting by bids lost at the one strength tried, probably
because few deals then carry the weight; that was not checked. Those three
are not pursued yet: they are stage 5 or later.

**The two candidates in full.** 2,400 games a seed. Score is the
candidate less Reckoner, with its 95% margin; shares of wins are
Reckoner's, then the candidate's. "Against the ported players" is
`a=<candidate> strategist tactician heuristic` against
`a=reckoner strategist tactician heuristic`, a check that the sampler's
assumption that every seat plays as Reckoner does costs nothing against
players that do not.

| Line-up | Seed | `SamplePlay=30` | Wins | `SamplePlay=10,Deviate=1` | Wins |
|---|---|---|---|---|---|
| Copies | 1 | +14.74 ±0.87 | 25.6% → 44.2% | +10.21 ±0.79 | 25.6% → 36.7% |
| Copies | 2 | +14.29 ±0.89 | 25.4% → 42.7% | +9.69 ±0.80 | 25.4% → 36.2% |
| Own table | 1 | +13.38 ±0.90 | 13.6% → 24.7% | +10.56 ±0.85 | 15.6% → 27.0% |
| Own table | 2 | +12.87 ±0.93 | 12.9% → 24.5% | +9.36 ±0.83 | 15.4% → 24.0% |
| Against the ported players | 1 | +12.46 ±0.85 | 80.3% → 88.7% | +8.71 ±0.77 | 80.3% → 85.8% |
| Against the ported players | 2 | +12.15 ±0.88 | 79.1% → 88.8% | +8.52 ±0.78 | 79.1% → 86.6% |

Both pass the keeping rule (point 13) on both seeds, and the share of wins
rises everywhere.

**Time a decision**, 48 games of seed 3 on one worker, 10,388 decisions:

| Candidate | Mean | Longest |
|---|---|---|
| `SamplePlay=30` | 3.77 ms | 141.3 ms |
| `SamplePlay=10,Deviate=1` | 1.31 ms | 47.6 ms |

The mean is far inside the limit of point 5; the longest decisions, in
the first tricks of the biggest rounds, are not. Thirty deals gain three to
four and a half points over ten, but only ten with `Deviate=1` fits the
limit. So the work is set by a budget of playings-through that gives big
decisions fewer deals and small ones more, not by a fixed number of deals.

**Not measured:** `SamplePlay=30,Deviate=1`, so whether the cautious rule
adds to the larger sample is unknown; and any budget that varies the deals
with the size of the decision.

## What is left, in order

1. **The simulator**, in its own stream. Done.
2. **Calibrate Reckoner:** bids against tricks, then each switch
   with and without, then the numbers. Done for the switches. The valuation
   of trumps was corrected, worth about seven points ("Why higher bids
   lose"). The calibration report, `simulator worth`, is built, and the
   two faults it showed are corrected, worth about three points ("Two
   faults of the valuation, corrected"). Of the numbers, only
   `SuitLedChance`, `BidPressure` and `LaterRoundDiscount` have been tried
   in a recent player. The report's remaining findings are under "Known
   simplifications".

Before stage 3, in this order:

- **Versions shown to players** ("Versions shown to players"). Done.
- **Shared facts, and Reckoner in a package of its own** (D-30). Done:
  the facts are in `internal/ai/toolkit`, Reckoner in `internal/ai/reckoner`
  and the random player in `internal/ai/random`; every game plays as
  before. "Which card is winning the trick" is `toolkit.Winning`, which
  Reckoner's `winsTrick` asks.
- **One place to add a personality.** Done: adding one is writing its
  package under `internal/ai` and one entry in the table in
  `internal/ai/player.go`. The API, the page, the simulator and the lint
  rules learn of it from the table. A name that is a word of the language,
  as Random's is, may also get the message `setup.ai.names.<label>` in all
  five message files; a proper name needs none.
- **The three v2 players** ("Porting three v2 players"), one step each:
  Strategic, then Tactician, then Heuristic. Each is measured against
  Reckoner in this simulator when it is built. Done: Strategic as
  Strategist, and Tactician and Heuristic under their own names.
- **Whether sampling is worth it** ("Sampling card play, measured"). Done:
  it is, for card play.

3. **Sampling in Reckoner's card play** (point 9), as Reckoner 2.0. Its
   design session measures the two open points under "Sampling card play,
   measured" and sets a budget of playings-through that keeps the longest
   decision within point 5.
4. **More reasoning for Reckoner**, each piece measured: see the
   table below.
5. **Softer inference and the endgame:** weights on sampled deals, and
   working through every possible deal when few cards are unseen.
6. **Different styles.** Then the medium and
   weak levels, risk by standing, and tuning by self-play.

## Every idea, and where it stands

"Emerges" means no rule states it but the scoring should produce it; that is
to be confirmed by measurement, not assumed.

**Inference**

| Idea | Status |
|---|---|
| Track which top cards have gone | Built |
| Detect voids from a failure to follow | Built |
| Remember which tricks showed a void | Not needed: voids are rebuilt from the tricks on each decision |
| Softer signs: a high card held back, a low card unloaded before a high one | Stage 5 |
| A table of where each unseen card is, hard facts first, soft layers above that never override them, strengths tuned from data | Hard facts built as chances; the layers are stage 5 |
| Trust inference more in big rounds than small | Emerges for hard facts, since undealt cards are counted; for soft signs, stage 5 |

**Bidding**

| Idea | Status |
|---|---|
| Bid for the best expected score with the bonus, from the chance of each trick count | Built |
| Value a hand by steerability: high and low together, weak bare middle cards, low cards as a way to lose | Partly: low cards guarding a middle card are counted; choosing to win or lose is not modelled |
| Condition the bid on bids made and on how far the total is over or under | Built and kept, worth about a point; the estimate of being outbid was removed. See "Measured and removed" |
| Bid down on hands of low cards | Emerges |
| Trump choice by length, entries, and the voids and short suits created; the bid includes that ruffing value | Built, in one valuation, with trumping counted round by round; entries are not modelled |
| Plan for the rule on the last bidder | Only as a legal-move limit; no planning. Stage 4 |
| Budget bids of 0 by looking ahead; a forced bid is cheapest where the seat bids first, since a 2 there claims both tricks and the trump | Stage 4. Test against opponents that back off and ones that do not |
| Two-card rounds: 0 the default, 2 a claim on both, 1 forced or awkward; do not match a bid already made; the last bidder after three 0s may claim 2 | Stage 4. An equal bid made earlier keeps the trump choice in `bids` |
| A player that has used three 0s is forced up, so its bid may be weaker than it looks | Stage 4 |
| In a balanced deal the fourth card of a suit is usually a winner | Covered by the length part of `worth`; check in calibration |

**Play**

| Idea | Status |
|---|---|
| Play uncertain middle cards early to learn whether they win | Not built. Sampling cannot value it either; needs its own rule. Stage 4 |
| Keep options open unless the bid is safe | Emerges in part |
| Past the bid, take every trick | Built |
| Bid lost: spoil generally, never one player | Measured and removed. See "Measured and removed" |
| Decide early that the bid is lost, before the count proves it | Measured and removed for certain trump winners (see "Measured and removed"); nothing for a bid that will fall short. Stage 4 |
| Spot opponents past their bids, and big bidders with few tricks who are sitting on trumps | Not built; `ReadNeeds` was measured and removed (see "Measured and removed"). The trump inference is stage 5 |
| Lead low when wanting to lose, lower when the table has what it bid | Not built. Stage 4 |
| Duck with the highest card that loses; discard dangerous cards when void | Emerges |
| Lose a trick on purpose to make an opponent spend a top card | Not built. Stage 4 |
| Reassess after every trick how far the table is from its bids; players help each other when the gap is small | Not built. Stage 4 |
| Endgame: work through every possible deal when few cards are unseen, by unseen cards not cards in hand; else sample | Stages 3 and 5 |
| More risk when trailing, including spoiling late in a close game, where a rival's bonus decides the winner | Last |
| Styles: winning early against probing first; own hand against opponents | Stage 6 |

**From outside**

One open-source contract whist program uses hard-fact beliefs, sampled
hands, about a thousand playings-through per decision, exact bid
distributions and an aim of the lead over the best rival. Its change to
trump choice showed no measurable gain. Its rules differ. The aim of a lead
over the best rival is ruled out here by point 3 unless it enters only late
in a game as a chance of winning.

## What the AI players need from the simulator

To restart this stream, all met:

- any two configurations compared, each seat given a player with
  `ai.TakeTurnWith`;
- seats rotated, and the same deals played by both sides of a comparison;
- scores with a margin of error;
- bids against tricks won, by hand size, by place in the bidding order and
  by whether the seat chose trump.

Later, as a stage needs it:

- how often a bid that led the bidding was then outbid, by hand size, the
  tricks left unclaimed and the number still to bid;
- an opponent pool that can be configured, with crude players in it;
- the games a player lost, to replay;
- the time each decision takes;
- for styles: how high each player bids, what it chooses as trump and how
  often it leads trumps;
- one command that measures many candidates against one baseline and
  prints one row for each, wanted when tuning means hundreds of runs.

## Points for the next design session

These are points to raise, not a plan of the next unit.

- Today's Reckoner stays reachable after sampling arrives: with sampling
  off, Reckoner plays byte for byte as 1.0 does. It may later be offered
  to hosts, as Reckoner's medium level, so that people can play both. No
  game with people has yet shown that sampling plays better against them.

- The top card of a long side suit is still given too much, and nothing
  in the two corrections explains it.
- The two findings on trumps under "Known simplifications" (a low trump in
  a short holding given too much, the second- and third-highest trumps too
  little for the seat that chose) are to be read again.
- The mixed line-up gained ten times as much from not scaling a certain
  winner as the other line-ups did. That says the random players leave
  certain winners unclaimed and says nothing about strength.
- The second and third cards of a side suit are given less than they win,
  yet raising `LaterRoundDiscount` to match loses: how often a card won is
  not what it is worth to a player that must make its bid exactly.
- Records played by a build replay only under that build. Play the
  baselines again at `main` before using `worth` on them.
- Of "The numbers", `SuitLedChance` and `BidPressure` were measured in the
  player before the two corrections and `LaterRoundDiscount` with the
  first of them; the rest were tried in a player three models old.
- The mixed line-up can now be `reckoner strategist tactician heuristic`.
  Whether it replaces the present one is for the next unit that measures
  Reckoner.
- Reckoner's numbers were tuned only against copies of itself and the
  random player; the ported players are now there to check them against.

## Learned the hard way

- The simulator's decision times are wall time with 16 games at once: the
  same games gave a longest of 89 ms with the default workers and 0.8 ms
  with `-workers 1`.
- `simulate worth -player a=reckoner` needs a record played with that
  label; a record of four unlabelled copies names only `reckoner`.
- Planting faults in the code while a reviewer reads the same files shows
  the reviewer a fault that is not there. Do one, then the other.
- A trump that nothing unseen beats is still not a sure winner while a
  higher trump lies in the trick in progress. The reviewer found this; a
  test now covers it.
- The branch had no commits when `main` moved on. With the work
  uncommitted, it was set aside under a named stash, the branch moved
  forward, and the work put back.
- A switch's worth depends on the others: `AnticipateLost` went from a
  small cost to no effect once spoiling was removed, so the remaining
  switches are measured again after each removal.
- A change that raises the bids is not shown to be good by the bid table;
  only the paired score decides.
- Settings given on the command line let a design session measure without
  changing code, so a plan can state what play the code must reproduce.
- A gain against three of the present player can come from that table's
  habits: three candidates won there and lost once every seat played them.
  The own-table line-up tells the two apart.
- The probe showed the size and place of a fault and the calibration showed
  its cause; the fix came from the second.
- Renaming a player changes `TestPinnedRecord`'s hash with no game
  changed, since a record's header holds each player's name and kind. Build
  the simulator before and after, run the same games, and compare the
  records with the old name replaced and the build left out: the game
  lines must be identical.
- An internal test of a player cannot import `internal/ai`: the framework
  imports the player, and a test inside a package counts as that package,
  so the import is a cycle. Reckoner's and the toolkit's tests play their
  games through the engine alone (`gameStates`), or ask Reckoner itself
  for each move (`playedBy`).
- A port is checked best move by move. A copy of v2, with the fault in its
  rules corrected, logs each deal, bid, trump and card; throwaway code of
  the port is given the same positions and must choose the same. That
  proves the rules, and a hash of the games the throwaway code plays then
  checks the real port: Tactician's matched on its first run.
- v2 code that iterates a Rust `HashMap` is not deterministic, whatever its
  comments say: Heuristic's choice among equally long suits followed the
  map's order. A move-by-move check against such code must accept any of
  the equal choices.
- A decision's cost is set by its largest cases: sampling with 30 deals
  averaged under 4 ms and took 141 ms at worst, so a limit on the longest
  decision is checked against the longest, on one worker.
- A record replays and compares only under the build that wrote it, so a
  prototype's baselines are played by the prototype's own build.
- A move of code between packages is shown to change no play by the
  pinned record and by four `just simulate` runs played before and after,
  whose records agree byte for byte after the header.
