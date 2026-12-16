# Sampling in Reckoner's card play (Reckoner 2.0)

## Goal

Reckoner chooses each card by sampling: it deals the cards it has not seen
at random many times, keeping to what it knows for certain, plays the round
out on each deal for each distinct card it could play, with every seat
playing as Reckoner 1.0 does, and plays the card with the best mean round
score. A fixed budget of counted work bounds each decision, so that the
longest decision stays within about 50 ms on one core and a game still
replays identically. Bidding and the choice of trump do not change.

The change makes Reckoner version 2.0. With sampling turned off by its
settings, Reckoner plays byte for byte as 1.0 does.

A throwaway prototype measured this design before it was planned, against
Reckoner 1.0 at 2,400 games on seeds 1 and 2 (score gain, candidate in one
seat against three of 1.0):

| Deals at most | Budget | Margin | Seed 1 | Seed 2 | Mean decision | Longest |
|---|---|---|---|---|---|---|
| 30 | none | 1 | +15.3 ±0.8 | +15.4 ±0.8 | 3.9 ms | 145 ms |
| 30 | 150,000 | none | +14.5 ±0.9 | +14.2 ±0.9 | 3.3 ms | 45 ms |
| 30 | 150,000 | 1 | +15.2 ±0.8 | +15.1 ±0.8 | 3.3 ms | 45 ms |
| 60 | 150,000 | none | +17.2 ±0.9 | +17.1 ±0.9 | 5.2 ms | 47 ms |
| 60 | 150,000 | 1 | +18.1 ±0.8 | +17.6 ±0.8 | 5.3 ms | 47 ms |
| 100 | 150,000 | 1 | +18.7 ±0.8 | +18.2 ±0.8 | 6.8 ms | 46 ms |
| none | 150,000 | 1 | +19.9 ±0.8 | +19.8 ±0.8 | 11.4 ms | 45 ms |

Times are of the candidate's decisions in 48 games with `-workers 1`, on
the development machine (AMD Ryzen 7 7800X3D).

In own table, the chosen default (60 deals, budget 150,000, margin 1) in
one seat against 1.0 in that seat, each among three of the chosen
default, gained +17.4 ±0.8 on seed 1 and +17.1 ±0.8 on seed 2 (2,400
games each; the prototype's breakdown tool, which reports no share of
wins).

## Acceptance criteria

1. Every move Reckoner makes with sampling on is legal, in whole games at
   every hand size: whole games of four default players on two fixed
   seeds, each move found among the engine's legal actions (decision 14).
2. The same game replays identically with sampling on: the same seed and
   seating give the same states.
3. A sampled deal is always consistent with what the seat knows for
   certain: the seat's own hand is its hand; no card seen (played, or in
   the seat's hand) is dealt; each other seat gets exactly the number of
   cards it holds; the cards not given to a seat number exactly the
   undealt count; and no seat gets a card of a suit it has shown out of.
   This holds for every position, including ones built so that a random
   deal is likely to reach a dead end (for example three seats void in
   different suits with few cards each). The test calls `deal` (see "Binding")
   directly, from an internal test file
   (`internal/ai/reckoner/deal_internal_test.go`), which the implementation
   session writes, as `docs/testing.md` gives it the tests that must sit
   inside a package.
4. With `SampleDeals=0`, Reckoner plays as 1.0 does: four simulator runs
   played before and after the change, 240 games each, give records that
   agree byte for byte after the header. Before the change every
   `reckoner` below is plain `reckoner`; after it,
   `reckoner:SampleDeals=0`. The runs: seeds 1 and 2 with
   `a=reckoner reckoner reckoner reckoner`; seeds 3 and 4 with
   `reckoner strategist tactician heuristic`. Each is
   `just simulate -games 240 -seed <s> -o <file> <players>`.
5. The simulator accepts the new settings by name
   (`reckoner:SampleDeals=10,SampleWork=50000,SampleMargin=0.5`) and records
   them in the header, as it does every other setting.
6. Reckoner is at version 2.0; every other personality's version is
   unchanged.
7. Named check, time: `just simulate -games 48 -seed 3 -workers 1
   a=reckoner reckoner reckoner reckoner` reports a longest decision of at
   most 50 ms for `a=reckoner` on the development machine.
8. Named check, strength (point 11 of `docs/setup/ai-players-stream.md`):
   at 2,400 games on seeds 1 and 2, `a=reckoner` with the new defaults
   against three `reckoner:SampleDeals=0` gains, on each seed, a score
   within the prototype's interval for the chosen defaults (see the table
   under Goal) or above it; and in own table (the new default in one seat
   against `reckoner:SampleDeals=0` in that seat, each among three of the
   new default) the gain's interval is clear of zero on both seeds. In
   both line-ups, on each seed, the share of wins does not fall clearly:
   the win difference in `just simulate compare`'s report is not below
   zero by more than its ± margin.
9. Named check, test time: on the development machine, otherwise idle,
   `scripts/test backend --unit -- -count=1 ./internal/ai/...` takes at
   most 15 s of wall time with the new defaults.

## Decisions

1. **Sampling replaces Reckoner's card play; it is not a new personality.**
   A name never names a technique, and the major version marks the change.
   The settings can turn it off, which gives 1.0's play exactly.
   Rejected: a new personality for the sampling player (a name would then
   stand for a technique).
2. **The version is 2.0, a major change**, as point 8 of
   `docs/setup/ai-players-stream.md` records.
3. **Work is bounded by counted work, never by time.** ADR. A clock would
   stop a game replaying identically, and a decision's time depends on the
   machine and its load. The work counted is the inner player's: each time
   a seat in a playing-through chooses among two or more cards, the number
   of cards it chooses among times the number of cards in its hand. A
   decision with one card to choose from counts nothing. This unit tracks
   the time the inner valuation takes closely enough that one budget
   holds the longest decision near its limit at every hand size.
   Rejected: a fixed number of deals (30 deals take 145 ms on the first
   trick of the 13-card rounds, over three times the limit, and the budget
   cost almost nothing in score); a number of deals set by hand size (a
   table of numbers to tune, and a decision's cost depends on the cards
   still to play and the options as well as on the hand size); a time
   limit (no identical replay).
4. **The budget and the cap.** Deals are played one at a time. Before each
   deal after the first, the decision stops if the work counted so far has
   reached `SampleWork`. It also stops once `SampleDeals` deals are played.
   At least one deal is always played. The budget bounds the longest
   decision; the cap bounds the mean, which sets the cost on the server, in
   the tests and in every simulator run, since every later measurement
   seats this player. Defaults: `SampleWork=150000` (longest 45 to 47 ms
   in every candidate measured) and `SampleDeals=60`: from 30 to 60 deals
   gained +2.6 for 2 ms of mean decision, from 60 to 100 only +0.7 for
   1.5 ms more, and no cap +2.0 for twice the mean time. Rejected: an
   early stop once the leading option beats every other by 2 or 3 standard
   errors (on the same curve of gain against mean time as a plain cap,
   never above it, and two more settings); sampling only late in the
   round to spend the saving on a larger cap (unmeasured, and it changes
   only the mean, as the cap does).
5. **The inner player is Reckoner 1.0, deterministic.** In a
   playing-through, every seat, the deciding seat included after its first
   card, plays the card 1.0's valuation scores best, from what that seat
   would know at that point: its own hand in the sampled deal, the cards
   played and the voids shown so far, the play included. Among equal
   scores it plays the first in the order `toolkit.Cards.List` gives (by
   suit, then from the lowest rank). It draws nothing from the generator.
   Rejected: drawing among equal scores at random (costs draws and gains
   nothing measured).
6. **What is scored is the deciding seat's own round score**: the tricks
   it wins in the round plus the exact-bid bonus if it wins exactly its
   bid. Nothing about any opponent's score, by the rule that no AI player
   targets an individual opponent.
7. **Equivalent cards are one option.** Two playable cards of one suit
   with no live card between them in rank are the same choice: a live
   card is one unseen by the seat or played to the trick in progress. A
   card joins the first option already formed with which it has no live
   card between. The option is represented by 1.0's choice if that card
   is in it, and otherwise by the first card of it in `view.Playable`'s
   order; the option's 1.0 score is its representative's. If one option
   remains, it is played with no sampling.
   *1.0's choice* here is deterministic, a running best: walk the cards
   in the order `plays` returns them, keeping the first as the choice; a
   later card replaces the choice only if its score exceeds the choice's
   by more than `choiceMargin`, the margin by which `best` already counts
   two scores as equal. Options are formed, and kept in order, by the
   same walk. The sampling path draws nothing from the
   generator to find it; with `SampleDeals=0`, `best` draws as it does
   today. "Equal" in decisions 5 and 8 has the same meaning: within
   `choiceMargin`.
8. **A margin keeps 1.0's choice unless the samples clearly beat it.**
   `SampleMargin` (default 1): let *base* be the option that holds 1.0's
   choice (decision 7) and *top* the option with the
   best mean over the deals, ties going to the higher 1.0 score and then
   to the earlier option. Play *top* if it is *base*, or if `SampleMargin`
   is 0, or if the mean of the per-deal difference (top minus base) is
   greater than `SampleMargin` times sqrt(Σ(d − mean)²) / n over the n
   deals; otherwise play *base*. It gained about a point at 30 deals on
   both seeds. Rejected: no margin (a point less).
9. **The deal.** Each deal gives the unseen cards to the other seats and
   to the undealt pile at random, consistent with the facts of criterion 3.
   It draws only from the decision's generator. A uniform draw over every
   consistent deal is not required. Rejected: weighting deals by how well
   they explain the others' bids and trump. At 30 deals (seed 1, +15.9
   unweighted) it lost at full strength (+13.8, with about a quarter of
   the deals counting early in the round) and capped at three times the
   mean (+14.3); weakened, it came closer as it weakened (+15.8, +16.2,
   +16.3) but never clear of no weighting. It is for sampled bidding to
   take up again.
10. **Bidding and the choice of trump are not sampled** in this unit: they
    gained +3.7 and +2.4 in the prototype, against +15 for card play, and
    are later work.
11. **Speed-ups to the valuation are allowed where they change no result.**
    Criterion 4 shows they change none. The prototype used three: a table
    of `choose(n, k)`; `atLeast` for the player's one `SuitLedChance`
    computed once; and the powers of a discount built by repeated
    multiplication instead of `math.Pow`. Its times above include them.
12. **No global mutable state.** A table computed for a player's settings
    belongs to the player value, made in `New`; the packages stay pure.
13. **The rule's text in `docs/rewrite/decisions.md` (D-31) changes:** it
    says the sampling player is "one switch on top of Reckoner, and is
    deleted if it shows no gain". It becomes: Reckoner samples its card
    play under a fixed budget of counted work; sampling can be turned off
    by its settings; the target is about 50 ms for a decision on one core.
    The paragraph's lead-in, "Held until the simulator can judge it:",
    becomes "Sampling in card play:", since the simulator has judged it.
14. **The tests keep their time: a few games sample, the rest do not.**
    Measured in the prototype with the defaults of decisions 4 and 8,
    under `scripts/test`: the `internal/ai` package's unit tests went from
    about 5 s to 21½ min, and `internal/ai/reckoner`'s from under 1 s to
    86 s. A game of four sampling Reckoners costs about 4.6 s of CPU
    without the race detector and about 40 s with it, and the tests played
    some 200 such games. Three changes:
    - **Sampling on where sampling is the subject.** One test plays whole
      games of four default players on two of the fixed seeds, checks
      each move against the engine's legal actions and plays each game
      twice for an identical replay (criteria 1 and 2). The seeds are
      `fixedSeeds`' first two, `{1}` and `{2}`, each in a parallel
      subtest. It takes the place of the three that check the same today
      (`TestEveryMoveIsLegal`, `TestReplayIsIdentical`,
      `TestReckonerGamesAreLegalAndReplay`). `TestStandInPlaysForALeaver`
      is unchanged: it plays with the default players only until a human
      seat is due, a few turns. In `internal/ai/reckoner`,
      `TestReckonerPlayerOffersExactlyTheLegalChoices` keeps what it
      checks (every move accepted by the engine, `checkOptions` at every
      state, the replay, the game finished) with the default settings, on
      seeds `{21}` and `{22}`; `{23}` is dropped.
    - **Sampling off everywhere else.** Every other test that plays a
      game reaches its positions with players that do not sample: seats of
      another personality, or `TakeTurnWith` given `reckoner.New` with
      `SampleDeals=0`, which is a setting of the player, not a switch for
      tests. A test whose subject is `TakeTurn` (purity, repeatability, the
      Reckoner and unknown labels, nil players in `TakeTurnWith`, a
      finished game, the decision seeds) reaches its positions that way and
      calls `TakeTurn` only at the positions it checks, not at every step
      of a game. So:
      - `TestWholeGamesAreCompleted` plays its generated games with
        sampling off; whole games with sampling on are the first test's.
      - `TestUnrecognisedLabelsStillPlay` checks, at one generated position
        per case reached with sampling off, that `TakeTurn` on its seating
        of unrecognised labels gives a move the engine accepts; it no
        longer plays to the finish.
      - `TestUnknownLabelPlaysAsReckoner` compares `TakeTurn` on the two
        seatings at generated positions, not along a whole game.
      - The mixed seatings (`TestMixedSeatsWithHeuristicFinish`,
        `TestMixedSeatsOfReckonerStrategistTacticianAndRandomFinish`) play
        with `TakeTurnWith`, giving each seat `ai.PlayerOf` of its label
        and the Reckoner seats `reckoner.New` with `SampleDeals=0`. That
        a label seats its player is checked by the `PlayerOf` and label
        tests.
    - **No race detector for `internal/ai` and `internal/ai/reckoner`**, as
      for `internal/engine`: neither starts a goroutine, so the detector
      can find nothing there and multiplies the time about eightfold. Each
      package gets the engine's check that the package and its tests start
      no goroutines (`internal/engine/purity_test.go`).
    Out of scope, measured and reported only: the integration tier
    (`internal/gameservice/game_test.go` and
    `internal/api/aiturns_integration_test.go` each play one round with
    default AI players) and the simulator's tests, which run only when
    named and play 4-game runs with one Reckoner. If
    `scripts/test backend --integration` grows by more than 10 s, that is
    raised before the work is presented.
    Rejected: the race detector dropped alone (about 15 min of CPU
    remains); fewer property cases alone (cuts the plumbing's coverage, and
    whole games still cost the most); a switch that turns sampling off for
    tests (the rules forbid shims).

## Affected

### Binding

- `internal/ai/reckoner/settings.go`: three new fields of `Settings`, with
  comments saying what each does:
  - `SampleDeals int`: the most deals played for a card play; 0 turns
    sampling off.
  - `SampleWork int`: the budget of counted work (decision 3), checked
    before each deal after the first.
  - `SampleMargin float64`: decision 8.
  `DefaultSettings` sets them as decision 4 and 8 say. The struct stays
  comparable with `==` (the simulator compares settings so).
- `internal/ai/reckoner`, the deal (criterion 3's test calls it):
  `func deal(t toolkit.Table, rng *rand.Rand) [engine.Seats]toolkit.Cards`
  gives each seat other than `t.Me` exactly `t.Held[seat]` cards of
  `t.Unseen`, none of a suit `t.Void` marks for it, and leaves the rest,
  `t.Undealt` cards, undealt; the entry for `t.Me` is empty.
- `internal/ai/reckoner`: `Player.PlayCard` samples when `SampleDeals > 0`
  and plays as 1.0 does otherwise. `Bid`, `ChooseTrump` and `DealWorth`
  do not change.
- `internal/ai/player.go`: Reckoner's version becomes 2.0.
- Criterion 5's test is a new file, `internal/simulator/settings_test.go`
  (package `simulator_test`, beside `simulator_test.go`'s helpers),
  written by the test engineer: the three settings parsed by name, and the
  header recording them. It runs only when the simulator's packages are
  named.
- `internal/simulator/simulator_test.go`: `TestPinnedRecord`'s hash is
  updated to the new value, since the default player changes.
- The tests of `internal/ai` and `internal/ai/reckoner` that play games
  (decision 14): `ai_test.go`, `taketurnwith_test.go`, `turn_test.go`,
  `reckoner_label_test.go`, `strategist_test.go` and `heuristic_test.go`
  (their mixed seatings include Reckoner), `reckoner/player_test.go`; and
  a new `purity_test.go` in each of the two packages.
- Tests that pin Reckoner's version at 1.0: `version_test.go`,
  `heuristic_test.go` (`TestHeuristicIsAtVersion1Point1AndOthersAreUnchanged`)
  and `tactician_test.go` (`TestTacticianIsAtVersion1Point4AndOthersAreUnchanged`)
  expect 2.0.
- `internal/ai/reckoner/settings_test.go`: the two tests list the
  thirteen fields with their kinds (`SampleDeals` and `SampleWork` int,
  the rest float64) and check every default, `DefaultSettings`'s new
  values included; `TestSettingsHasExactlyTheTenFloatFields` is renamed
  to say what it now checks.
- The existing tests above are named to the test engineer, which changes
  them; `purity_test.go` follows the engine's and is the implementation
  session's, with `scripts/test`.
- `scripts/test`: the two packages join `internal/engine` among those run
  without the race detector, and its comment says so.
- Nothing outside `internal/ai/reckoner`, the version entry, the tests
  named and `scripts/test` changes in code. The simulator needs no code change: it reads and
  records settings by reflection.
- Documents: `docs/testing.md` (the race detector's rule, under "Go",
  names the two packages), `docs/architecture.md` (the line for
  `ai/reckoner` adds its sampling), `docs/rewrite/decisions.md` (decision 13),
  `docs/setup/ai-players-stream.md` and the status line of
  `docs/setup/handover-to-claude-code.md`, and the ADR of decision 3.

### Suggested shape

None of this has been compiled or run in the repository; it follows the
prototype that was measured.

- A new file `internal/ai/reckoner/sample.go` holding:
  - a compact round state for playing-through: the four hands as
    `toolkit.Cards`, the cards gone, the voids, trump, bids, tricks won,
    the leader, the trick in progress and its length, the hand size, and a
    pointer to the work counter. Methods: the seat to act, its playable
    cards, playing a card (records a void on failure to follow, settles
    the trick with `engine.Beats`), and the table a seat knows
    (`toolkit.Table` with `Unseen = Deck &^ gone &^ hands[seat]`, the
    voids, the counts held, the undealt count).
  - the inner choice: 1.0's scoring of each playable card, as `plays`
    does, from that table. Factor the scoring in `plays` and `winsTrick`
    into a function of (table, hand, plays so far, trump, need) that both
    `plays` and the inner choice call, so that 1.0's play has one source.
    `winsTrick` today takes the whole view but reads only `Plays` and
    `Trump`.
  - `finish`: plays the round out with the inner choice and returns the
    deciding seat's round score.
  - the deal: take the unseen cards in random order; give each to a place
    (a seat with room that has not shown out of its suit, or the undealt
    pile) drawn with chance in proportion to the room left. On a dead end,
    start again. After a bounded number of attempts (say 100), fall back
    to an assignment that cannot fail: find how many cards of each suit
    each place takes by a small maximum flow (suits to places, the voids
    as missing edges, the places' room as capacities; a solution always
    exists since the real deal is one), then deal the cards of each suit
    at random among those counts. The prototype's fallback, ignoring the
    voids after 500 failures, breaks criterion 3 and is not to be copied.
  - the tally of each option's score over the deals and the choice of
    decision 8.
- `PlayCard`: if `SampleDeals == 0` or one card is playable, return as
  today. Otherwise score the options with `plays`, find 1.0's choice,
  merge equivalent cards, and sample.
- The prototype's speed-ups (decision 11): `choose` reads a 53 × 53 table
  built at package start from today's function (a constant table, not
  mutable state); `atLeast(n, k, SuitLedChance)` reads a table built in
  `New` and held behind a pointer, since `Player`'s methods have value
  receivers and a large array would be copied on every call; `worth`
  multiplies the discount instead of calling `math.Pow`. `choose(n, k)`
  and `atLeast(n, k, p)` keep their signatures (`chance_test.go` calls
  them); the table built in `New` is a separate lookup that `worth`
  reaches through a new parameter or through the `table` value.
- The tests inside the package (`package reckoner`: `worth_test.go`,
  `table_test.go`, `chance_test.go`, `player_test.go`) call unexported
  functions. Where a signature changes for decision 11 or for the shared
  scoring of decision 5, the implementation session updates the calls in
  them and nothing else: what they check does not change.

## Open questions

None.

## Tasks

- [ ] Before any edit, from the branch as it stands: the four "before"
      runs of criterion 4, kept outside the repository, and the wall time
      of `scripts/test backend --integration` (decision 14)
- [ ] Settings fields and defaults (decisions 4 and 8)
- [ ] Factor 1.0's card scoring so that `plays` and the inner choice share it
- [ ] Round state for playing-through, the inner choice and `finish`
- [ ] The deal, with its fallback
- [ ] Merging equivalent cards, the tally and the margin
- [ ] `PlayCard` samples when `SampleDeals > 0`
- [ ] Speed-ups of decision 11
- [ ] Criterion 4 checked: the four "after" runs against the "before"
      records
- [ ] Version 2.0 and `version_test.go`; `TestPinnedRecord`'s hash
- [ ] Tests of criteria 1, 2 and 5 by the test engineer, with the tests
      named in decision 14 and under "Binding" named to it; criterion 3's
      internal test by the implementation session
- [ ] Tests reworked to keep their time (decision 14); `scripts/test`
      and `docs/testing.md`; criterion 9 measured
- [ ] Criteria 7 and 8 measured, the figures recorded in the track file
- [ ] ADR of decision 3
- [ ] Documents: `architecture.md`, `decisions.md` (D-31), the track file,
      the handover's status line. In the track file and the handover's
      order of work, the next stage is **sampled bidding**, designed in a
      session of its own; the track file states that every session of the
      AI players stream, design and implementation alike, runs on Opus

## Notes
