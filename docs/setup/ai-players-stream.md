# The AI players stream: brief, state and what is left

This is the working record of the stream that builds the AI players. A new
session reads it before proposing the next unit. D-30 and D-31 in
`docs/rewrite/decisions.md` are the authority on the design; this document
holds the brief, the reasoning agreed along the way, what exists, and every
idea still to be tried.

## The brief

- **Goal:** one strong AI player, good enough to give a good human player a
  real contest. Optionally, up to three players that feel different to play
  against.
- `docs/game-rules.md` is the authority on the rules.
- The v2 players are not a foundation. They win only occasionally.
  `docs/rewrite/v2-reference/v2-behaviour-ai.md` is read for ideas worth
  keeping and mistakes to avoid, nothing more.
- **Build the strongest player first**, with every idea that proves useful,
  and measure what each is worth. Look for different styles only after
  that. Withhold no useful capability from a player to make it different.
  If strength converges on one style, report that with the measured cost of
  any handicap and leave the decision open.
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
   nothing of switches. No switch exists at present. The four probe fields
   of `Settings` are an instrument, not reasoning, and are to be deleted by
   the next unit.
8. **No stored trace of a player's reasoning.** Games replay identically,
   so a decision can be re-run. Each decision scores every legal choice
   before choosing, so those scores can be read on a recorded position.
9. **Sampling is unproven and held back.** Dealing out the unseen cards at
   random and playing each deal through is the usual method in strong
   programs for bridge, skat and spades. Here it is only as good as the
   simple player used inside the playing-through, it must guess how
   opponents chase their bids, and it never values a play made to find
   something out. It is built as one switch on top of the rule player once
   the simulator can judge it, and deleted if it shows no gain.
10. **Adjusting risk to the standings comes last.** Over 26 rounds, the
    best expected score is close to the best chance of winning until the
    final rounds.
11. **The simulator is finished before this stream goes further**, so that
    the remaining work is done against measurements.
12. **Two line-ups judge a change.** Copies decides: the candidate in one
    seat against three of the current rule player,
    `a=<candidate> rule rule rule`. Mixed is a safety check:
    `a=<candidate> rule random random`; a change must not clearly lose
    there, and a gain there alone keeps nothing. Each better player joins
    the pool as it arrives. The random player is the only other player, and
    tuning to beat it works against the goal.
13. **The rule for keeping reasoning or moving a number.** Kept when the
    score gain's interval is clear of zero on two seeds, in copies, at 2,400
    games each. Removed when negative or zero. In doubt when the interval
    contains zero on either seed: play up to 9,600 games on each seed, and
    remove if it still contains zero. A clear fall in the share of wins on
    either seed stops a change whatever the score says, and is reported. A
    fixed least gain, such as half a point, was rejected: a small gain that
    is clearly real costs nothing to keep.
14. **The strongest player at the time is made selectable by a host once
    the front end's setup screen exists.** Until then the rule player is not
    tuned for people: no person can play any AI player before that screen
    exists, and the sampling step may come first and decide which player it
    is.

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

All of it is in `internal/ai`, with one change to the engine.

- `knowledge.go`, `chance.go`: what a seat knows for certain (cards gone,
  seats that have shown out of a suit, how many cards are undealt) and the
  chances that follow.
- `worth.go`: one valuation of a hand, the chance that each card wins a
  trick. Bidding, the choice of trump and play all use it.
- `rules.go`: `RulePlayer`.
  - It bids as point 6 above describes.
  - It chooses trump by the same calculation.
  - It plays the card with the best score to expect, from the chance that
    the card wins the trick in progress and the worth of the cards kept.
  - Once its bid is lost it takes every trick it can.
- `settings.go`: `Settings`, ten numbers, no switch and the four fields of
  a measuring probe ("Why higher bids lose"), and `DefaultSettings`.
- `turn.go`: `TakeTurnWith`, which takes a player for each seat and falls
  back to the seat's labels where none is given. The simulator seats a
  player built from settings with it. `TakeTurn` is unchanged for the
  server.
- `engine.Beats`, exported so that the players ask the engine which card
  wins.

The rule player is not among the personalities a host may choose. Offering
it means adding it to the API's personality enum.

Tests cover the toolkit's facts, that every move is legal, that a game
replays identically and that a faulty player cannot stop a game. They do not
check how the player chooses.

**Measured.** Four copies of the player, 2,400 games: mean score 183.67
(seed 1) and 184.14 (seed 2); bids made 52.9%; mean bid 1.53 against mean
tricks 1.77; a mean decision takes about 53 µs. By hand size, seed 1:

| Hand size | Mean bid, chooser and not | Mean tricks, chooser and not |
|---|---|---|
| 2 cards | 1.49, 0.22 | 1.42, 0.19 |
| 8 cards | 3.46, 1.29 | 3.79, 1.40 |
| 13 cards | 4.58, 1.79 | 5.23, 2.59 |

Every number in `DefaultSettings` is still a judgement; "The numbers"
below says what was tried.

**Known simplifications**

- The chances treat every place an unseen card may be as equally likely.
  That stops being exact once a seat has shown out of a suit.
- Each card's chance of winning is treated as independent of the others,
  and a card is valued as a chance, not as something the player can choose
  to win or lose with.
- Nothing estimates whether a later bidder goes higher.
- The rule player's `bids`, `trumps` and `plays` give the score of every
  choice but are not exported. Examining a position from outside the
  package needs an exported way to get them.

## Measured and removed

Every figure is of one changed player in one seat against three others,
2,400 games, paired with a baseline run on the same seed. Differences are
the changed player's mean final score, the candidate less the baseline,
with the 95% margin. "Old baseline" is the player with every switch on;
"new baseline" is the old one with `OverbidChance` and `SpoilWhenLost` off.
The code of each switch is in `main` at commit `cb2226d`. At that commit a
measurement is reproduced by, for example,
`just simulate -games 2400 -seed 1 -o FILE a=rule:OverbidChance=false rule rule rule`,
compared with the baseline `a=rule rule rule rule` on the same seed. All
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
| `rule rule rule` | +1.56 ±0.56 | +1.62 ±0.55 |
| `rule random random` | +0.83 ±0.50 | +1.10 ±0.51 |
| `random random random` | +0.77 ±0.47 | +0.41 ±0.47 |

The share of wins did not fall clearly in any of the six.

**`ReadBids`, kept**, always on, with its numbers `BidPressure`,
`MinBidScale` and `MaxBidScale`: it scales a hand's worth by how much the
bids already made claim. Off scored −1.17 ±0.50 and −0.99 ±0.52 against the
old baseline, and −1.29 ±0.50 and −1.20 ±0.51 against the new one.

## The numbers

The judged numbers were tried one at a time, in the old player, on seed 1,
against copies; none was confirmed on a second seed or measured in the new
player.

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

All at commit `c4d936a`, 2,400 games, `a=<candidate> rule rule rule`
against the baseline `a=rule rule rule rule` on the same seed, compared by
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
`just simulate bids -by chose -each-bid -player a=rule <record>`:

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

Four fields of `ai.Settings` move the bid the rule player chose by a whole
number of tricks, and nothing else: `LeadBidShift` for a bid that no
earlier bid equals or exceeds, `FollowBidShift` for every other bid, only at
hand sizes from `ShiftMinHand` to `ShiftMaxHand`. Which shift applies is
judged by the bid before it is moved, so +1 and −1 are measured on the same
hands. A moved bid that is not legal is not made. The choice of trump and
the play follow the bid made.

Each candidate is `a=rule:<fields> rule rule rule` against
`a=rule rule rule rule`, 2,400 games, seeds 1 and 2: against copies only.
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
just simulate -games 2400 -seed 1 -o ~/runs/base-s1.jsonl a=rule rule rule rule
just simulate -games 2400 -seed 1 -o ~/runs/lead1-large-s1.jsonl a=rule:LeadBidShift=1,ShiftMinHand=10,ShiftMaxHand=13 rule rule rule
just simulate -games 2400 -seed 1 -o ~/runs/lead1-s1.jsonl a=rule:LeadBidShift=1 rule rule rule
just simulate compare ~/runs/base-s1.jsonl ~/runs/lead1-large-s1.jsonl
just simulate compare ~/runs/base-s1.jsonl ~/runs/lead1-s1.jsonl
just simulate bids -by chose -player a=rule ~/runs/base-s1.jsonl
just simulate bids -by chose -player a=rule:LeadBidShift=1 ~/runs/lead1-s1.jsonl
```

The first compare gives a row of the first table, the second a row of the
opponents' table from its unmarked row, and the two `bids` commands rows of
the last table. Seed 2 and the other candidates differ only in `-seed` and
the fields.

## What is left, in order

1. **The simulator**, in its own stream. Done.
2. **Calibrate the rule player:** bids against tricks, then each switch
   with and without, then the numbers. Done for the switches; for the
   numbers, nothing was found to gain.
3. **The sampling player** (point 9), as one switch.
4. **More reasoning for the rule player**, each piece measured: see the
   table below.
5. **Softer inference and the endgame:** weights on sampled deals, and
   working through every possible deal when few cards are unseen.
6. **Different styles**, if strength does not converge. Then the medium and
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
| Trump choice by length, entries, and the voids and short suits created; the bid includes that ruffing value | Built, in one valuation; entries are not modelled |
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

- The verdicts on why higher bids lose are in ("Why higher bids lose"),
  and what to build from them is to be decided. The four probe fields are
  to be deleted; their code is in `main` at the merge commit of the unit
  that added them. A comparison paired round by round, cut by hand size, is
  the next tool if the three bands of hand sizes proved too coarse.
- `SuitLedChance` 0.18 and `BidPressure` 0.8 are the two changes worth
  measuring again in the new player, on two seeds.
- The mixed line-up should become one player of each kind when the
  sampling player exists.
- The step that makes the strongest player selectable is ready when the
  front end's setup screen exists (`frontend-stream.md`), and needs a first
  name that does not describe how the player plays.
- Every result so far is against copies or the random player.

## Learned the hard way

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
