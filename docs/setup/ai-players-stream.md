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
   can be made, a player counts only its own score. Once its bid is lost it
   may play so that as few opponents as possible make theirs, counting all
   alike. This gives up a point for each trick let go, so it is a switch
   whose cost is to be measured.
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
   under someone else's trump. The two scores are weighed by the chance
   that the bid stays highest. That chance depends on how many bid later,
   how many tricks are left unclaimed, and the size of the bid against the
   hand: 3 on a 4-card hand is nearly safe; 2 on an 11-card hand is likely
   to be outbid; 3 on a 12-card hand after bids of 1 and 1 leaves 7
   unclaimed, so the dealer is likely to go higher.
7. **Switches are kept light.** A piece of reasoning gets a switch only
   while its worth is in doubt, and the switch is deleted once it is
   measured. The simulator compares any two configurations and knows
   nothing of switches.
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
  - Once its bid is lost it spoils as point 3 describes.
- `settings.go`: `Settings`, five switches and every number the reasoning
  uses, and `DefaultSettings`.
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

**Not measured.** Every number in `DefaultSettings` is a judgement. One
rough run of 150 games during the build, not kept, gave:

| Check | Result |
|---|---|
| One rule player against three random players | won 149 of 150 |
| Four rule players: bids made | 52% |
| Four rule players, 13-card rounds: mean bid, mean tricks | 2.40, 3.25 |
| Four rule players, 2-card rounds: mean bid, mean tricks | 0.53, 0.50 |

It plays sensibly and bids about a trick too low in the largest rounds.
That was left untuned on purpose: it is the first thing to calibrate.

**Known simplifications**

- The chances treat every place an unseen card may be as equally likely.
  That stops being exact once a seat has shown out of a suit.
- Each card's chance of winning is treated as independent of the others,
  and a card is valued as a chance, not as something the player can choose
  to win or lose with.
- The chance that a later bidder goes higher (`keepsChoice`) is a guess, to
  be replaced by measured frequencies.
- The rule player's `bids`, `trumps` and `plays` give the score of every
  choice but are not exported. Examining a position from outside the
  package needs an exported way to get them.

## What is left, in order

1. **The simulator**, in its own stream. This stream resumes when it can
   compare two configurations.
2. **Calibrate the rule player:** bids against tricks, then each switch
   with and without, then the numbers.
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
| Condition the bid on bids made and on how far the total is over or under | Built as the `ReadBids` switch and in `keepsChoice`; unmeasured |
| Bid down on hands of low cards | Emerges |
| Trump choice by length, entries, and the voids and short suits created; the bid includes that ruffing value | Built, in one valuation; entries are not modelled |
| Plan for the rule on the last bidder | Only as a legal-move limit; no planning. Stage 4 |
| Budget bids of 0 by looking ahead; a forced bid is cheapest where the seat bids first, since a 2 there claims both tricks and the trump | Stage 4. Test against opponents that back off and ones that do not |
| Two-card rounds: 0 the default, 2 a claim on both, 1 forced or awkward; do not match a bid already made; the last bidder after three 0s may claim 2 | Stage 4. An equal bid made earlier already keeps the trump choice in `keepsChoice` |
| A player that has used three 0s is forced up, so its bid may be weaker than it looks | Stage 4 |
| In a balanced deal the fourth card of a suit is usually a winner | Covered by the length part of `worth`; check in calibration |

**Play**

| Idea | Status |
|---|---|
| Play uncertain middle cards early to learn whether they win | Not built. Sampling cannot value it either; needs its own rule. Stage 4 |
| Keep options open unless the bid is safe | Emerges in part |
| Past the bid, take every trick | Built |
| Bid lost: spoil generally, never one player | Built as the `SpoilWhenLost` switch |
| Decide early that the bid is lost, before the count proves it | Built for certain trump winners (`AnticipateLost`); nothing for a bid that will fall short. Stage 4 |
| Spot opponents past their bids, and big bidders with few tricks who are sitting on trumps | Opponents past their bids are read (`ReadNeeds`); the trump inference is stage 5 |
| Lead low when wanting to lose, lower when the table has what it bid | Emerges through `ReadNeeds`; confirm, else stage 4 |
| Duck with the highest card that loses; discard dangerous cards when void | Emerges |
| Lose a trick on purpose to make an opponent spend a top card | Not built. Stage 4 |
| Reassess after every trick how far the table is from its bids; players help each other when the gap is small | Each seat's need is re-read at every decision; the table-wide gap is not used. Stage 4 |
| Endgame: work through every possible deal when few cards are unseen, by unseen cards not cards in hand; else sample | Stages 3 and 5 |
| More risk when trailing | Last |
| Styles: winning early against probing first; own hand against opponents | Stage 6 |

**From outside**

One open-source contract whist program uses hard-fact beliefs, sampled
hands, about a thousand playings-through per decision, exact bid
distributions and an aim of the lead over the best rival. Its change to
trump choice showed no measurable gain. Its rules differ. The aim of a lead
over the best rival is ruled out here by point 3 unless it enters only late
in a game as a chance of winning.

## What the AI players need from the simulator

To restart this stream:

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
  often it leads trumps.

## Learned the hard way

- Planting faults in the code while a reviewer reads the same files shows
  the reviewer a fault that is not there. Do one, then the other.
- A trump that nothing unseen beats is still not a sure winner while a
  higher trump lies in the trick in progress. The reviewer found this; a
  test now covers it.
- The branch had no commits when `main` moved on. With the work
  uncommitted, it was set aside under a named stash, the branch moved
  forward, and the work put back.
