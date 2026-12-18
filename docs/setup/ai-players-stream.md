# The AI players stream: brief, state and what is left

The working file of the stream that builds the AI players. A new session
reads it before proposing the next unit. D-30 and D-31 in
`docs/rewrite/decisions.md` are the authority on the design.

## The brief

- **Goal:** one strong AI player, good enough to give a good human player a
  real contest. Beside it, any other AI players, with no limit on their
  number, how they play or how strong they are.
- `docs/game-rules.md` is the authority on the rules.
- The v2 players are not a foundation for Reckoner.
  `docs/rewrite/v2-reference/v2-behaviour-ai.md` describes how they play,
  and is read for ideas worth keeping and mistakes to avoid.
- **Make Reckoner as strong as it can be**, with every idea that proves
  useful, and measure what each is worth.
- **Test every idea.** An idea that proves worthless is reported and
  removed, not kept on faith.
- How the players plug into the server is out of scope. The simulator is a
  separate stream; where an idea needs something from it, state the need.

## What was agreed, and why

1. **A strong player with perfect memory comes first.** The medium and weak
   levels (O-33) wait for it.
2. **No AI player ever targets an individual opponent.** While its own bid
   can be made, a player counts only its own score.
3. **Players are measured against other AI players only.** No record of
   human games exists. To make that safer: a varied opponent pool with
   crude players in it, and an opponent tuned to beat the candidate, since
   whatever it finds is a real weakness. Several ideas below are claims
   about how people play, and games against AI players cannot confirm them.
   Reconsider when games on the live site give data.
4. **A decision takes about 50 ms at most on one core**, and works to a
   fixed amount of counted work, never a time limit: a time limit would
   stop a game replaying identically (ADR 0051).
5. **Bidding: the two cases are never merged into one estimate of tricks.**
   A bid is scored as the bid that wins the choice of trump and as a bid
   under someone else's trump. It takes the first score when no earlier bid
   equals or exceeds it, and the second otherwise.
6. **Switches are kept light.** A piece of reasoning gets a switch only
   while its worth is in doubt, and the switch is deleted once it is
   measured. The simulator compares any two configurations and knows
   nothing of switches. No switch is in doubt at present; `SampleDeals=0`
   turns sampling off, to keep 1.0's play to hand.
7. **No stored trace of a player's reasoning.** Games replay identically,
   so a decision can be re-run. Each decision scores every legal choice
   before choosing, so those scores can be read on a recorded position.
8. **Reckoner samples its card play, as version 2.0.** Dealing out the
   unseen cards at random and playing each deal through is the usual
   method in strong programs for bridge, skat and spades. Here it is only
   as good as the player used inside the playing-through, it must guess
   how opponents chase their bids, and it never values a play made to find
   something out. Even so it gains about 17 points ("Sampling in card
   play"). It is not a new personality, since a name never names a
   technique (ADR 0037); the major version marks the change. With sampling
   off, Reckoner plays byte for byte as 1.0 does, and that play may later
   be offered as Reckoner's medium level.
9. **Adjusting risk to the standings comes last.** Over 26 rounds, the
   best expected score is close to the best chance of winning until the
   final rounds.
10. **Three line-ups judge a change.** Copies decides: the candidate in one
    seat against three of the current Reckoner,
    `a=<candidate> reckoner reckoner reckoner`. Own table confirms it: the
    candidate in one seat against the current player in that seat, each
    among three of the candidate (`a=<candidate> <candidate> <candidate> <candidate>`
    against `a=reckoner <candidate> <candidate> <candidate>`). A candidate
    can win against copies by taking what a cautious table leaves and then
    lose once every seat plays it; own table tells the two apart. Mixed is a
    safety check: `a=<candidate> reckoner random random`; a change must not
    clearly lose there, and a gain there alone keeps nothing. Each better
    player joins the pool as it arrives.
11. **The rule for keeping reasoning or moving a number.** Kept when the
    score gain's interval is clear of zero on two seeds, in copies, at 2,400
    games each, and its interval in own table is clear of zero on both
    seeds as well. One that gains in copies and not in own table is reported
    as a gain taken from that table's habits and is not kept. Removed when
    negative or zero. In doubt when the interval contains zero on either
    seed: play up to 9,600 games on each seed, and remove if it still
    contains zero. A clear fall in the share of wins on either seed stops a
    change whatever the score says, and is reported. A fixed least gain,
    such as half a point, was rejected: a small gain that is clearly real
    costs nothing to keep.
12. **A name never says how a player plays.** A name may say that a player
    thinks; it never says what the player will bid or play, and never names
    the technique behind it: a label such as "bold" gives opponents free
    information. Heuristic keeps v2's name, since it says that it plays by
    rules of thumb but not which. The name a seat shows at the table is a
    separate name.
13. **A calibration is a diagnostic.** It shows where the valuation is wrong
    and never decides what is kept: how often a card won includes what the
    player chose to do. Point 11 decides.
14. **A version is major or minor by asking.** The design session of every
    unit that changes how a player plays asks which it is and records the
    answer in the plan. A rule is written here once the answers show a
    pattern. No test checks that the version was raised. ADR 0038 holds
    where the version lives.
15. **A ported player is faithful to v2, weaknesses included**, so that it
    is a different opponent and the port can be proved. An improvement is a
    later unit, measured and with a raised version.
16. **Every session of this stream, design and implementation alike, runs
    on Opus.**

## What is built

Seven packages, with one change to the engine. Each player is a package of
its own and sees neither the framework nor another player; the lint rules
in `.golangci.yml` hold the direction (ADR 0039).

- `internal/ai`, the framework: `player.go` holds the `Player` interface
  and the one table of personalities, with each one's label, name, player,
  difficulties and version, in the order to offer them, the default first.
  Adding a personality is writing its package and one entry in that table;
  the API, the page, the simulator and the lint rules follow it (ADR 0040).
  A name that is a word of the language, as Random's is, may also get the
  message `setup.ai.names.<label>` in all five message files.
- `internal/ai/toolkit`, the facts every player shares: the set of cards,
  what a seat knows for certain, and the card winning a trick so far.
  Nothing in it judges.
- `internal/ai/reckoner`, Reckoner, the default, offered at strong only:
  `worth.go` is one valuation of a hand, the chance that each card wins a
  trick, which bidding, the choice of trump and play all use.
  `reckoner.Settings` has ten numbers and no switch. `DealWorth` is the one
  exported view into the valuation, read by `simulator worth`
  (`docs/simulator.md`, "The valuation against tricks").
- `internal/ai/strategist`, `tactician` and `heuristic`: v2's Strategic,
  Tactician and Heuristic, offered at strong only, with their numbers as
  constants and no settings struct. Strategist differs from v2 in using the
  shared facts and in never valuing a card above one that ranks higher.
  Heuristic differs in its discard (its lowest card that is not a trump)
  and in drawing from the generator to settle equally long suits when it
  leads, where v2 followed a `HashMap`'s order.
- `internal/ai/random`: offered at all three difficulties.
- `internal/ai/turn.go`: `TakeTurnWith` seats a player for each seat; the
  simulator uses it.

Tests cover the facts, that every move is legal, that a game replays
identically and that a faulty player cannot stop a game. They do not check
how the player chooses.

**Where the players stand**, mean final score whoever they sit with, as
measured before Reckoner sampled: Reckoner about 195 to 200, Strategist
about 154, Tactician 151 to 153, Heuristic about 110, the random player
about 82. Reckoner 2.0 gains about 17 points on that Reckoner ("Sampling in
card play"). Each other player's longest decision with `-workers 1` was
under 1 ms when last measured.

**Known simplifications**

- The chances treat every place an unseen card may be as equally likely.
  That stops being exact once a seat has shown out of a suit.
- Each card's chance of winning is treated as independent of the others,
  and a card is valued as a chance, not as something the player can choose
  to win or lose with.
- Nothing estimates whether a later bidder goes higher.
- The calibration report (`just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner <record>`)
  still shows, at hands of 10 to 13: the top card of a side suit of five
  or more given too much (about 0.86 against 0.79 won); the second and
  third cards of a side suit given too little at every length; a low trump
  in a short holding given too much (about 0.34 against 0.20 for the seat
  that chose); and the second- and third-highest trumps given too little
  by the seat that chose (third about 0.59 against 0.75 in three or four).
- Reckoner's `bids`, `trumps` and `plays` give the score of every choice
  but are not exported. Examining a position during play from outside the
  package needs another exported way.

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
- **Shifting the bid by a whole trick** at hands of 10 to 13: it gained only
  against cautious copies and lost once every seat used it. The cause was
  trumps valued too low, now corrected, after which no shift gains.
- **Raising `LaterRoundDiscount`** to close the calibration's gap on the
  second and third cards of a side suit: loses about four points. A card is
  worth less to a player that must make its bid exactly than how often it
  wins.
- **The numbers:** every number in `DefaultSettings` is still a judgement.
  `SuitLedChance=0.18` gains against copies and loses in mixed;
  `BidPressure=0.8` loses everywhere; both were measured before the last
  two corrections of the valuation. The other numbers were tried only in a
  player three models old.
- **Improvements to the ported players**, measured and not made: for
  Tactician, allowing for undealt cards in the chance that an opponent is
  void (about +0.4); for Heuristic, never choosing no trumps (+0.3 to
  +0.9) and not playing a trump that cannot win while it needs tricks
  (+0.7 to +1.5).

## Sampling in card play

Reckoner 2.0 chooses each card by sampling (`internal/ai/reckoner/sample.go`).
It deals the unseen cards at random, keeping to the facts the seat knows,
plays the round out for each distinct card with every seat playing as 1.0
does, and plays the best mean round score. 1.0's own choice is kept unless
another beats it by `SampleMargin` standard errors. A decision stops at
`SampleDeals` deals (60) or once the counted work reaches `SampleWork`
(150,000) before a deal after the first (ADR 0051). Bidding and the choice
of trump do not sample.

Measured against Reckoner 1.0 (`reckoner:SampleDeals=0`), 2,400 games,
seeds 1 and 2:

| Line-up | Seed 1 | Seed 2 | Wins, seeds 1 and 2 |
|---|---|---|---|
| Copies | +18.48 ±1.17 | +18.66 ±1.19 | +28.7%, +29.9% |
| Own table | +16.63 ±0.81 | +16.70 ±0.79 | +13.6%, +14.7% |

Time (`just simulate -games 48 -seed 3 -workers 1 a=reckoner reckoner reckoner reckoner`,
AMD Ryzen 7 7800X3D): mean decision 5.6 ms, longest 48.7 ms for
`a=reckoner`, 53.6 ms for the other seats. The budget leaves little room
under point 4, and a slower valuation moves it.

Every whole game of four sampling Reckoners costs about 5 s of CPU, so
tests play games with `SampleDeals=0` except where sampling is their
subject, and `internal/ai` and `internal/ai/reckoner` run without the race
detector.

From the prototype that measured it first:

- Not pursued yet (seed 1, copies): sampling the bid (+3.7) or the trump
  (+2.4). Seeing every hand gained +56 in card play, +84 in bidding and
  +17 in trump choice: upper bounds.
- A cap of 100 deals gained +0.7 over 60 for 1.5 ms more mean decision,
  and no cap +2.0 for twice the mean time.
- Rejected: weighting deals by how well they explain the others' bids and
  trump. At full strength it lost about 2 points at 30 deals; weakened, it
  came closer but never clear of no weighting. It is for sampled bidding
  to take up again.
- Rejected: stopping early once one option leads by 2 or 3 standard
  errors; it gained no more than a plain cap for the same mean time.

## What is left, in order

1. **Sampled bidding**, designed in a session of its own. Sampling the bid
   gained +3.7 and the trump +2.4 in the prototype ("Sampling in card
   play").
2. **More reasoning for Reckoner**, each piece measured: see the
   table below.
3. **Softer inference and the endgame:** weights on sampled deals, and
   working through every possible deal when few cards are unseen.
4. **Different styles.** Then the medium and weak levels, risk by standing,
   and tuning by self-play.

## Every idea, and where it stands

"Emerges" means no rule states it but the scoring should produce it; that is
to be confirmed by measurement, not assumed. A stage is a numbered item of
"What is left" above.

**Inference**

| Idea | Status |
|---|---|
| Track which top cards have gone; detect voids from a failure to follow | Built |
| Softer signs: a high card held back, a low card unloaded before a high one | Stage 3 |
| A table of where each unseen card is, hard facts first, soft layers above that never override them, strengths tuned from data | Hard facts built as chances; the layers are stage 3 |
| Trust inference more in big rounds than small | Emerges for hard facts, since undealt cards are counted; for soft signs, stage 3 |

**Bidding**

| Idea | Status |
|---|---|
| Bid for the best expected score with the bonus, from the chance of each trick count | Built |
| Value a hand by steerability: high and low together, weak bare middle cards, low cards as a way to lose | Partly: low cards guarding a middle card are counted; choosing to win or lose is not modelled |
| Condition the bid on bids made and on how far the total is over or under | Built (`BidPressure` and the bid scales), worth about a point |
| Bid down on hands of low cards | Emerges |
| Trump choice by length, entries, and the voids and short suits created; the bid includes that ruffing value | Built, in one valuation, with trumping counted round by round; entries are not modelled |
| Plan for the rule on the last bidder | Only as a legal-move limit; no planning. Stage 2 |
| Budget bids of 0 by looking ahead; a forced bid is cheapest where the seat bids first, since a 2 there claims both tricks and the trump | Stage 2. Test against opponents that back off and ones that do not |
| Two-card rounds: 0 the default, 2 a claim on both, 1 forced or awkward; do not match a bid already made; the last bidder after three 0s may claim 2 | Stage 2. An equal bid made earlier keeps the trump choice in `bids` |
| A player that has used three 0s is forced up, so its bid may be weaker than it looks | Stage 2 |

**Play**

| Idea | Status |
|---|---|
| Play uncertain middle cards early to learn whether they win | Not built. Sampling cannot value it either; needs its own rule. Stage 2 |
| Keep options open unless the bid is safe | Emerges in part |
| Past the bid, take every trick | Built |
| Decide early that a bid will fall short | Stage 2 |
| Spot opponents past their bids, and big bidders with few tricks who are sitting on trumps | Not built (`ReadNeeds` was rejected). The trump inference is stage 3 |
| Lead low when wanting to lose, lower when the table has what it bid | Not built. Stage 2 |
| Duck with the highest card that loses; discard dangerous cards when void | Emerges |
| Lose a trick on purpose to make an opponent spend a top card | Not built. Stage 2 |
| Reassess after every trick how far the table is from its bids; players help each other when the gap is small | Not built. Stage 2 |
| Endgame: work through every possible deal when few cards are unseen, by unseen cards not cards in hand; else sample | Sampling built; every deal, stage 3 |
| More risk when trailing, including spoiling late in a close game, where a rival's bonus decides the winner | Last |
| Styles: winning early against probing first; own hand against opponents | Stage 4 |

**From outside:** one open-source contract whist program uses hard-fact
beliefs, sampled hands, about a thousand playings-through per decision,
exact bid distributions and an aim of the lead over the best rival. The aim
of a lead over the best rival is ruled out here by point 2 unless it enters
only late in a game as a chance of winning.

## What the AI players need from the simulator

As a stage needs it:

- how often a bid that led the bidding was then outbid, by hand size, the
  tricks left unclaimed and the number still to bid;
- the games a player lost, to replay;
- for styles: how high each player bids, what it chooses as trump and how
  often it leads trumps;
- one command that measures many candidates against one baseline and
  prints one row for each, wanted when tuning means hundreds of runs.

## Points for the next design session

These are points to raise, not a plan of the next unit.

- Nothing yet shows that sampling plays better against people. Offering
  1.0's play as Reckoner's medium level would let people play both.
- Measuring costs more now that the baseline samples: at 2,400 games on
  the development machine, copies took about 15 minutes and each run of
  own table about 40, so the four runs of point 11 take some 2½ hours.
- The longest card decision, 48.7 ms, is close to point 4's limit; work a
  sampled bid adds to a decision counts against the same limit.

- The top card of a long side suit is still given too much, and nothing
  in the last corrections explains it.
- The two findings on trumps under "Known simplifications" are to be read
  again.
- The mixed line-up can now be `reckoner strategist tactician heuristic`.
  Whether it replaces the present one is for the next unit that measures
  Reckoner.
- Reckoner's numbers were tuned only against copies of itself and the
  random player; the ported players are now there to check them against.

## Learned the hard way

- The simulator's decision times are wall time with 16 games at once: the
  same games gave a longest of 89 ms with the default workers and 0.8 ms
  with `-workers 1`.
- A limit on the longest decision is checked against the longest: 30
  sampled deals averaged under 4 ms and took 141 ms at worst.
- `simulate worth -player a=reckoner` needs a record played with that
  label; a record of four unlabelled copies names only `reckoner`.
- Records played by a build replay only under that build. Play the
  baselines again at `main` before using `worth` on them.
- Planting faults in the code while a reviewer reads the same files shows
  the reviewer a fault that is not there. Do one, then the other.
- A trump that nothing unseen beats is still not a sure winner while a
  higher trump lies in the trick in progress.
- A switch's worth depends on the others: measure the remaining switches
  again after each removal.
- A change that raises the bids is not shown to be good by the bid table;
  only the paired score decides. The bid is already the likeliest number
  of tricks in every row; mean tricks above mean bid comes from the long
  upward tail, not from bidding too low.
- Settings given on the command line let a design session measure without
  changing code, so a plan can state what play the code must reproduce.
- A gain against three of the present player can come from that table's
  habits: three candidates won there and lost once every seat played them.
- A probe that moves the output shows the size and place of a fault; a
  calibration shows its cause. Fix from the cause.
- Renaming a player changes `TestPinnedRecord`'s hash with no game
  changed, since a record's header holds each player's name and kind. Build
  the simulator before and after, run the same games, and compare the
  records with the old name replaced and the build left out: the game
  lines must be identical.
- An internal test of a player cannot import `internal/ai`: the framework
  imports the player, and a test inside a package counts as that package,
  so the import is a cycle. Test through the engine alone (`gameStates`),
  or ask the player itself for each move (`playedBy`).
- A port is checked best move by move. A copy of v2, with the fault in its
  rules corrected, logs each deal, bid, trump and card; throwaway code of
  the port is given the same positions and must choose the same. A hash of
  the games the throwaway code plays then checks the real port.
- v2 refuses the dealer a bid of 0 where the first three bids already come
  to more than the hand size, which `docs/game-rules.md` allows. Correct it
  in any copy of v2 used for comparison.
- v2 code that iterates a Rust `HashMap` is not deterministic, whatever its
  comments say. A move-by-move check against such code must accept any of
  the equal choices.
- A move of code between packages is shown to change no play by the
  pinned record and by four `just simulate` runs played before and after,
  whose records agree byte for byte after the header.
