# Open work: the AI players

Ideas for making the AI players stronger, none of them planned, with the
rules that work on the players keeps. The order under "What next, in
order" is a recommendation. An idea that is taken up
moves into a plan and leaves this file; a measurement that settles one
updates it.

The aim is one strong player, Reckoner, good enough to give a good human
player a real contest, with the other players beside it as different
opponents. Every idea that proves useful goes into Reckoner and its worth is
measured; an idea that proves worthless is reported and removed, not kept
on faith.

## Where the players stand

The players are in `internal/ai`; `docs/architecture.md` says where each
part is.

Mean final score whoever they sit with, measured before Reckoner sampled:
Reckoner about 195 to 200, Strategist about 154, Tactician 151 to 153,
Heuristic about 110, the random player about 82.

Reckoner 2.0 samples its card play: it deals the unseen cards at random,
keeping to what the seat knows for certain, plays the round out for each
distinct card with every seat playing as 1.0 does, and plays the best mean
round score. 1.0's own choice is kept unless another beats it by
`SampleMargin` standard errors. Bidding and the choice of trump do not
sample. `reckoner:SampleDeals=0` plays as 1.0 does. Against 1.0, at 2,400
games on seeds 1 and 2:

| Line-up | Seed 1 | Seed 2 | Wins, seeds 1 and 2 |
|---|---|---|---|
| Copies | +18.48 ±1.17 | +18.66 ±1.19 | +28.7%, +29.9% |
| Own table | +16.63 ±0.81 | +16.70 ±0.79 | +13.6%, +14.7% |

A decision is bounded by counted work, not time, so that a game replays
identically (ADR 0054); the target is about 50 ms on one core. Time
(`just simulate -games 48 -seed 3 -workers 1 a=reckoner reckoner reckoner reckoner`,
AMD Ryzen 7 7800X3D): mean decision 5.6 ms, longest 48.7 ms for
`a=reckoner`, 53.6 ms for the other seats. Each other player's longest
decision was under 1 ms.

## Rules for work on the players

- **No AI player targets an individual opponent.** While its own bid can
  be made, a player counts only its own score.
- **A ported player keeps its weaknesses,** so that it is a different
  opponent. An improvement is a unit of its own, measured
  and with a raised version.
- **Every piece of reasoning is a setting, and so is every number it
  uses.** A piece of reasoning has a switch only while its worth is in
  doubt; once measured, the switch is deleted with the reasoning kept or
  removed. `SampleDeals=0` is kept to play as 1.0 does.
- **A version is major or minor by asking.** The design of every unit that
  changes how a player plays asks which, and records the answer in its
  plan, if it has one.

## How a change is judged

The simulator (`docs/simulator.md`) runs the games, and a change is judged
by its results, not by reading the code. When a player is good enough to
release is a judgement made with those results in hand. No record of human
games exists, so every measurement is against AI players, and several
ideas below are claims about how people play that such games cannot
confirm. To make that safer: a varied pool with crude players in it, and
an opponent tuned to beat the candidate, since whatever it finds is a real
weakness. Reconsider when games on the live site give data.

**Three line-ups.**

- **Copies** decides: the candidate in one seat against three of the
  current Reckoner, `a=<candidate> reckoner reckoner reckoner`.
- **Own table** confirms: the candidate in one seat against the current
  player in that seat, each among three of the candidate
  (`a=<candidate> <candidate> <candidate> <candidate>` against
  `a=reckoner <candidate> <candidate> <candidate>`). A candidate can win
  against copies by taking what a cautious table leaves and then lose once
  every seat plays it; own table tells the two apart.
- **Mixed** is a safety check: `a=<candidate> reckoner random random`. A
  change must not clearly lose there, and a gain there alone keeps nothing.
  It could now be `reckoner strategist tactician heuristic`, a choice for
  the next unit that measures Reckoner.

**Keeping a change.** Kept when the score gain's interval is clear of zero
on two seeds in copies, at 2,400 games each, and clear of zero on both
seeds in own table as well. A gain in copies and not in own table was taken
from that table's habits and is not kept. Removed when negative or zero. In
doubt when the interval contains zero on either seed: play up to 9,600
games on each seed, and remove it if the interval still contains zero. A
clear fall in the share of wins on either seed stops a change whatever the
score says. No fixed least gain: a small gain that is clearly real costs
nothing to keep.

**Cost.** At 2,400 games on the development machine, copies take about 15
minutes and each run of own table about 40, so the four runs take some 2½
hours.

## What next, in order

1. **Sampled bidding and choice of trump.** A prototype, since discarded,
   measured +3.7 for sampling the bid and +2.4 for the trump, on seed 1
   against copies, with 1.0 as the baseline. Seeing every hand gained +56
   in card play, +84 in bidding and +17 in trump choice: upper bounds.
   Open points:
   - Those gains were measured before card play sampled, and may not add
     to it. A rough sampled bid in the current player, at one seed and
     about 1,200 games, would check them before a full design.
   - The playings-through use 1.0's card play while 2.0 plays the hand, so
     a sampled bid would value the hand as 1.0 would play it.
   - Bids differing by one are hard to separate, since the bonus of 10
     makes round scores vary widely. Playing every candidate bid on the
     same deals reduces that.
   - The bids of seats still to bid must be guessed.
   - Weighting deals by how well they explain the others' bids and trump
     was rejected for card play (it lost about 2 points at 30 deals, and
     weakened never came clear of no weighting); it may serve bidding.
   - The longest card decision is close to the 50 ms target. A bid is a
     decision of its own with its own budget.
   - The trump choice is cheaper (five choices against up to fourteen
     bids) and may come first.
   - A bid is scored as the bid that wins the choice of trump and as a bid
     under someone else's trump, and the two cases are never merged into
     one estimate of tricks; sampling must keep them apart.
2. **More reasoning for Reckoner**, each piece measured: the ideas marked
   "Next" below.
3. **Softer inference and the endgame:** weights on sampled deals, and
   working through every possible deal when few cards are unseen.
4. **Different styles.** Then the medium and weak levels of difficulty,
   which degrade the memory of the cards played, with settings found by
   measurement so that the three levels differ clearly. Strong is offered
   alone until then. The memory is to be weakened by a pure function of the
   trick history and a seed, applied to the shared facts, so that every
   player is weakened alike and the server and the simulator build the
   same view. Every player's card play depends on those facts, so a player
   that has forgotten them makes real mistakes. Then risk by standing, and tuning by self-play.
   Over 26 rounds the best expected score is close to the best chance of
   winning until the final rounds, so risk by standing comes last.

Other open points:

- Nothing yet shows that sampling plays better against people. Offering
  1.0's play as Reckoner's medium level would let people play both.
- Reckoner's numbers were tuned only against copies of itself and the
  random player; the ported players are there to check them against.

## Memory of the cards played

A topic of its own, to be investigated apart from the levels of difficulty.
Every player remembers every completed trick exactly. The one measurement
is of Reckoner remembering only the last completed trick: earlier tricks
left it neither the cards the others played nor the suits they showed out
of, but it still knew its own cards, the bids and the tricks won. One such
player sat with three that remember everything, and is compared with a full
memory in the same seat on the same seeds:

| Player | Games | Seed | Score | Wins |
|---|---|---|---|---|
| Reckoner 2.0 | 240 | 1 | -4.12 ±1.97 | -2.9% ±4.6% |
| `SampleDeals=0` | 2,400 | 1 | -1.69 ±0.54 | -1.0% ±1.5% |
| `SampleDeals=0` | 2,400 | 2 | -1.34 ±0.56 | -2.4% ±1.5% |

So memory of the older tricks is worth something to Reckoner, but little
beside sampling's 18 points. The figure for 2.0 is one short run.

How it was done, for a new attempt: only the last tricks were given to
`toolkit.InPlay`; then, for each forgotten trick, the seat's own card was
taken out of `Unseen` and 3 was added to `Undealt`. The others' forgotten
cards are then unseen cards that may be undealt, and the unseen cards still
fill the places exactly, which the dealing of samples relies on. The round
played out in `sample.go` works out its undealt cards from the hand size
and must take the table's number instead. That is enough inside one player,
with no new view type.

Open points:

- Why the loss is small is not known. Two guesses: bidding uses no memory
  of tricks, and small rounds leave little to forget. The loss by hand size
  would test the second.
- Remembering nothing, or two or more tricks, is not measured, nor is
  forgetting only the cards or only the suits shown out of.
- Nor is any other player, or a table where every seat forgets.
- Forgetting by age is one model. People more likely keep high cards and
  trumps and lose low ones.
- Whether Reckoner makes full use of what it remembers: a small loss may
  mean that memory matters little in this game, or that its reasoning
  leaves some of it unused.

## Known simplifications

- The chances treat every place an unseen card may be as equally likely.
  That stops being exact once a seat has shown out of a suit.
- Each card's chance of winning is treated as independent of the others,
  and a card is valued as a chance, not as something the player can choose
  to win or lose with.
- Nothing estimates whether a later bidder goes higher.
- The calibration
  (`just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner <record>`)
  still shows, at hands of 10 to 13: the top card of a side suit of five
  or more given too much (about 0.86 against 0.79 won), unexplained by the
  last corrections; the second and third cards of a side suit given too
  little at every length; a low trump in a short holding given too much
  (about 0.34 against 0.20 for the seat that chose); and the second- and
  third-highest trumps given too little by the seat that chose (third
  about 0.59 against 0.75 in three or four). The two on trumps are to be
  read again.
- Reckoner's `bids`, `trumps` and `plays` give the score of every choice
  but are not exported. Examining a position from outside the package
  needs another exported way.

## Tried and rejected

What a new attempt would need is the point of each line.

- **`OverbidChance`**, a guess at the chance that a later bidder goes
  higher: lost about 0.6 points; the estimate was wrong in shape. Needs
  from the simulator how often a bid that led was then outbid, by hand
  size, tricks unclaimed and number still to bid.
- **`SpoilWhenLost`**, playing once the bid was lost so that few opponents
  made theirs: cost the player about three times what it cost each
  opponent. Needs a measure of the chance of winning late in a game.
- **`ReadNeeds`**, judging whether each opponent still to play would take a
  trick by whether it still needed tricks: lost about 0.7 points, and the
  weaker the belief, the better. Needs a new use of the belief, and
  opponents that are not copies.
- **`AnticipateLost`**, treating a bid as lost from its certain trump
  winners: no effect once spoiling was gone.
- **Shifting the bid by a whole trick** at hands of 10 to 13: gained only
  against cautious copies and lost once every seat used it. The cause was
  trumps valued too low, since corrected, after which no shift gains.
- **Raising `LaterRoundDiscount`** to close the calibration's gap on the
  second and third cards of a side suit: lost about four points. A card is
  worth less to a player that must make its bid exactly than how often it
  wins.
- **Stopping sampling early** once one card leads by 2 or 3 standard
  errors: gained no more than a plain cap on deals for the same mean time.
  A cap of 100 deals gained +0.7 over 60 for 1.5 ms more mean decision; no
  cap gained +2.0 for twice the mean time.
- **The numbers:** every number in `DefaultSettings` is still a judgement.
  `SuitLedChance=0.18` gains against copies and loses in mixed;
  `BidPressure=0.8` loses everywhere; both were measured before the last
  two corrections of the valuation. The other numbers were tried only in a
  player three models old.
- **Improvements to the ported players**, measured and not made: for
  Tactician, allowing for undealt cards in the chance that an opponent is
  void (about +0.4); for Heuristic, never choosing no trumps (+0.3 to
  +0.9) and not playing a trump that cannot win while it needs tricks
  (+0.7 to +1.5). A ported player keeps its weaknesses, so an improvement
  is a unit of its own with a raised version.

## Every idea, and where it stands

"Emerges" means no rule states it but the scoring should produce it; that
is to be confirmed by measurement, not assumed. "Next" is item 2 of "What
next", "Inference" item 3, "Styles" item 4.

**Inference**

| Idea | Status |
|---|---|
| Softer signs: a high card held back, a low card unloaded before a high one | Inference |
| A table of where each unseen card is, hard facts first, soft layers above that never override them, strengths tuned from data | Hard facts built as chances; the layers are Inference |
| Trust inference more in big rounds than small | Emerges for hard facts, since undealt cards are counted; for soft signs, Inference |

**Bidding**

| Idea | Status |
|---|---|
| Value a hand by steerability: high and low together, weak bare middle cards, low cards as a way to lose | Partly: low cards guarding a middle card are counted; choosing to win or lose is not modelled |
| Bid down on hands of low cards | Emerges |
| Trump choice by entries | Not modelled: the valuation counts length, voids and short suits |
| Plan for the rule on the last bidder | Only as a legal-move limit; no planning. Next |
| Budget bids of 0 by looking ahead; a forced bid is cheapest where the seat bids first, since a 2 there claims both tricks and the trump | Next. Test against opponents that back off and ones that do not |
| Two-card rounds: 0 the default, 2 a claim on both, 1 forced or awkward; do not match a bid already made; the last bidder after three 0s may claim 2 | Next. An equal bid made earlier keeps the trump choice in `bids` |
| A player that has used three 0s is forced up, so its bid may be weaker than it looks | Next |

**Play**

| Idea | Status |
|---|---|
| Play uncertain middle cards early to learn whether they win | Not built. Sampling cannot value it either; needs its own rule. Next |
| Keep options open unless the bid is safe | Emerges in part |
| Decide early that a bid will fall short | Next |
| Spot opponents past their bids, and big bidders with few tricks who are sitting on trumps | Not built (`ReadNeeds` was rejected). The trump inference is Inference |
| Lead low when wanting to lose, lower when the table has what it bid | Not built. Next |
| Duck with the highest card that loses; discard dangerous cards when void | Emerges |
| Lose a trick on purpose to make an opponent spend a top card | Not built. Next |
| Reassess after every trick how far the table is from its bids; players help each other when the gap is small | Not built. Next |
| Endgame: work through every possible deal when few cards are unseen, by unseen cards not cards in hand; else sample | Sampling built; every deal, Inference |
| More risk when trailing, including spoiling late in a close game, where a rival's bonus decides the winner | Last |
| Styles: winning early against probing first; own hand against opponents | Styles |

**From outside:** one open-source contract whist program uses hard-fact
beliefs, sampled hands, about a thousand playings-through per decision,
exact bid distributions and an aim of the lead over the best rival. No AI
player targets an individual opponent, so the aim of a lead over the best
rival could enter only late in a game, as a chance of winning.

## The simulator

`docs/simulator.md` describes what is built. Nothing more is built until
work on a player is blocked for want of it. In rough order:

1. **Unpack**, for diagnosing a loss: `simulator unpack <run> <game>`.
   It refuses unless the build matches the header, replays the game and
   refuses unless its scores match the record. It writes a public layer
   (every deal, bid, trump choice, card and trick winner, and each round's
   score) and a private layer (at each decision, the view the player was
   given and the score it gave each legal choice). Text for a person or a
   language model, and JSON for tools; a round can be selected. First, a
   plain dump of one game, short by default; the scores wait until a player
   needs them.
2. **Outliers:** the games a player lost, and those furthest from its own
   average, as the games to unpack. Once deals are replayed, the measure is
   the score less what others made in the same seat with the same cards.
3. **More measures,** counted during a run like the bid table: how often a
   bid that led the bidding was then outbid, by hand size, tricks left
   unclaimed and the number still to bid; and for styles, how high each
   player bids, what it chooses as trump and how often it leads trumps.
4. **Saved runs over time:** named fixed line-ups for regression checks,
   and a line-up's results over time. An earlier version is compared through
   its saved run on the same master seed, since one program holds one
   version of the code.
5. **An opponent pool:** a named list of players from which the other seats
   are drawn by the seed, recorded in the header and never changed under its
   name. Results are compared only within one pool. It holds the current best
   player, crude players and, once they exist, the memory levels. The work
   on the players chooses its members, and whether the random player is
   one: Reckoner beat it in 149 games of 150, so such tables say little.
6. **Batches:** switch-off (the full player less one idea, for each idea) and
   build-up (the bare player plus one idea), and a sweep over one or two
   settings, shown side by side, one row for each candidate against one
   baseline. Wanted when tuning means hundreds of runs. A winner is
   confirmed on a different master seed.
7. **Replayed deals within a run:** the same cards under each arrangement.
   Worth building when a player is slow enough that games are scarce.
8. **The memory dial:** any player at any memory setting, perfect included,
   set for each seat and recorded in the header.

The player interface would need:

- **The scores behind a decision,** for unpack: a function in `internal/ai`,
  beside `TakeTurnWith`, that takes the same state and players and returns
  the scored choices for the move due. It builds the view and derives the
  seed as the real move does, so the scores are those the move was chosen
  from. A player with no scores to offer, such as the random player, returns
  none.
- **Memory as a dial outside the player.** `PlayingView` holds completed
  tricks exactly, so a forgotten card cannot be expressed. A view type that
  can say "not remembered" is needed; until then every player has perfect
  memory.

Rejected, not to be reopened without asking:

- Seating at random. The fixed pattern balances exactly.
- Running until a result is significant, or a mode that plans the number
  of games. The margin says what a run showed.
- Every combination of ideas in an ablation. The cost doubles with each idea.
- An automatic optimiser. A sweep comes first.
- Rating scales such as Elo. Direct differences with margins say more.
- One player object living through a game. Players stay stateless, as in
  production.
- A separate analysis script. One program, one language.
- Output options such as compression, two formats or detail levels. One
  format.
- A single headline measure. Win share and score are both shown, and a
  disagreement between them is a finding.
- A time limit on a decision. Decisions are bounded by counted work
  (ADR 0054), so runs replay identically.
