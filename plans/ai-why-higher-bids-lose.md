# Find out why higher bids lose

## Goal

`docs/setup/ai-players-stream.md` records that the rule player wins more
tricks than it bids at almost every hand size, yet every change that raised
its bids lost points, and calls this unexplained. This unit explains it by
measurement. It changes how the player plays in nothing.

No experiment so far moved a bid and left everything else alone. This unit
adds a probe that does exactly that: it moves the bid the player would have
made by a fixed number of tricks, for one kind of bid and one range of hand
sizes, and the player then chooses trump and plays for the bid it made. The
unit then runs a fixed set of measurements with the probe and records the
results beside what the design session already measured.

The unit decides nothing about the player. What to build from the answer
belongs to the next design session.

### What the design session measured

All at commit `c4d936a`, 2,400 games, `a=<candidate> rule rule rule`
against the baseline `a=rule rule rule rule` on the same seed. These
figures go into the stream document as they stand (task 7).

**The earlier evidence is weaker than it reads.** Of the ten numbers, only
`FollowDiscount`, `NoTrumpsChance` and `BidPressure` touch bidding alone.
The other seven feed `worth`, which card play uses too, so a change to one
of them changed the play along with the bids. No number moves the bid of
the seat that chooses trump on its own. All of them were tried in the old
player, on one seed.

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
`just simulate bids -by chose -each-bid -player a=rule`:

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
more, its `low` columns. Three things follow.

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
The three tricks nobody bid for land on someone.

What is not known, and what the probe measures: whether the same hands
would have scored more bid one higher or one lower, for the chooser and the
others apart, and at small, middle and large hands apart.

## Acceptance criteria

1. `ai.Settings` has fourteen fields: the ten present numbers, unchanged in
   name, type and default, and four more, all `int`: `LeadBidShift`
   (default 0), `FollowBidShift` (default 0), `ShiftMinHand` (default 2)
   and `ShiftMaxHand` (default 13).
2. With both shifts 0, play is unchanged whatever the other two fields
   hold. Named checks, each 2,400 games:
   - `just simulate -games 2400 -seed 1 a=rule rule rule rule` reports mean
     scores 184.40 for `a=rule` and 183.42 for `rule`; with `-seed 2`,
     183.95 and 184.20.
   - A run of `a=rule:ShiftMinHand=5,ShiftMaxHand=9 rule rule rule` on seed
     1, compared with the baseline by `just simulate compare`, shows a
     score difference of +0.00 with margin ±0.00 on every row.
3. The probe moves the bid as "Binding" says. For any bidding view reached
   in a game, a rule player with default settings and a rule player whose
   settings differ from the defaults only in the four new fields, each asked for its bid with a random source of the
   same seed, give bids `n` and `b` with:
   - `b = n + shift` when the hand size of the round is from `ShiftMinHand`
     to `ShiftMaxHand` inclusive and `n + shift` is a bid the view offers
     as legal, where `shift` is `LeadBidShift` if no earlier bid in the
     view is `n` or more (the first bidder included), and `FollowBidShift`
     otherwise;
   - `b = n` in every other case.
   The test asserts nothing about what `n` is.
4. With any values of the four new fields and the ten numbers at their
   defaults, every move a rule player makes in a whole game
   is legal, and the game replays identically from its seed.
5. The simulator names the new fields like any other:
   `rule:LeadBidShift=-1,ShiftMinHand=10` parses, and `rule:LeadBidShift=0.5`
   is an error.
6. `docs/setup/ai-players-stream.md` holds every figure of "The
   measurements" below, each traceable to a command the document gives.

## Decisions

1. **The probe moves the finished bid by a whole number of tricks.** It
   answers the question as asked: the same hands, bid one higher or one
   lower, everything else equal.
   Rejected: a factor on the hand's worth when choosing trump, the
   counterpart of `FollowDiscount`. It moves only the hands nearest a
   boundary, by an amount that differs from hand to hand, and it would read
   as a lasting number when it is an instrument.
2. **A bid is a "lead" bid or a "follow" bid by the bid the player would
   have made, not the bid it ends with.** The two are the two cases the
   player already scores apart: a bid that no earlier bid equals or exceeds
   would choose trump if nobody later goes higher. Classifying by the
   unshifted bid keeps the two groups of hands the same at every shift, so
   that +1 and −1 are measured on the same hands.
3. **A shifted bid that is not legal is not made; the player bids as it
   would have.** No nearest legal bid is looked for. A substitute would mix
   shifts of other sizes into a measurement of one.
4. **The probe has a range of hand sizes.** One whole-range figure hides
   opposite effects at the two ends, as `FollowDiscount` at 1.0 showed. The
   existing comparison pairs whole games, so the only way to measure one
   range with a margin, without new simulator code, is to shift only in
   that range.
   Rejected: a comparison paired round by round and cut by hand size, in
   the simulator. It is the better lasting tool and the larger change; it
   is raised for the next design session if the bands prove too coarse.
5. **The probe lives in `ai.Settings`, in the rule player.** A change to
   how a player plays is compared only behind a setting, so that both sides
   come from one build and are named on the command line.
   Rejected: a wrapping player kind in the simulator. It needs a new kind
   in the record's header and in the comparison's checks, for something
   that is deleted soon.
6. **The probe reaches `main` and is deleted by this stream's next unit.**
   The figures must be reproducible from a commit on `main`, as the removed
   switches are at `cb2226d`. The stream document says the four fields are
   an instrument and are to be deleted.
   Rejected: building, measuring and deleting within this unit, which
   leaves figures no commit on `main` can reproduce.
7. **Measured against copies only, on seeds 1 and 2.** The question is
   about the player's own bids at its own table. The mixed line-up judges a
   change that is to be kept, and nothing is kept here.
8. **No default changes in this unit, whatever the result.** A shift that
   gains shows where the bidding model is off; it is not reasoning to keep.
9. **The probe is tested as an instrument.** Criterion 3 compares a probing
   player with a default player on the same view and asserts only the
   difference between their bids. It does not judge how the player chooses:
   it asserts nothing about the bid a default player makes. A measurement
   made with an unchecked instrument is worth nothing.

None of these deserves a record in `docs/adr/`: each is cheap to reverse
and the probe is temporary.

## Affected

### Binding

- `internal/ai/settings.go`: the four fields of criterion 1, with a comment
  on them saying that they are a measuring instrument, not reasoning, and
  what each does. The comment on `Settings` no longer says that it holds
  only switches and numbers.
- `RulePlayer.Bid` in `internal/ai/rules.go`, and nothing else in the
  player:
  - It scores the options and picks the best exactly as now, with one call
    of `best`, so that the random source is drawn from as before. Call the
    result `n`.
  - If the round's hand size is below `ShiftMinHand` or above
    `ShiftMaxHand`, it bids `n`.
  - It takes `LeadBidShift` if no earlier bid in the view is `n` or more,
    and `FollowBidShift` otherwise.
  - If that shift is 0, or `n + shift` is not among the legal bids the view
    offers (the options whose `Reason` is 0), it bids `n`. Otherwise it
    bids `n + shift`.
- `bids`, `trumps`, `plays`, `worth` and every other function of the player
  are unchanged. The choice of trump and the play follow the bid made
  because they read it from the view, as now.
- No change to `internal/simulator`, `cmd/simulator` or `docs/simulator.md`:
  the simulator sets a field of `ai.Settings` by name already.
- `TakeTurn`, the server and the API are untouched.

### Suggested shape

```go
func (p RulePlayer) Bid(view engine.BiddingView, rng *rand.Rand) int {
	options := p.bids(view)
	return p.shifted(view, options, best(options, rng))
}
```

with `shifted` a method of about fifteen lines beside `bidScale`.

Tests that change, to be named to the test engineer:
`TestSettingsHasExactlyTheTenNumbers` and `TestDefaultSettingsValues` in
`internal/ai/settings_test.go`. New tests for criteria 3 and 4 belong in
`internal/ai`, and for criterion 5 in `internal/simulator`.

## Open questions

None.

## Tasks

- [ ] 1. Add the four fields and their defaults to `internal/ai/settings.go`.
- [ ] 2. Apply the shift in `RulePlayer.Bid`.
- [ ] 3. Have the test engineer write the tests for criteria 1, 3, 4 and 5,
      naming to it the two tests in `internal/ai/settings_test.go` that
      change.
- [ ] 4. Run the named checks of criterion 2.
- [ ] 5. Request the code review and fix what it finds; then run
      `scripts/generate --check`, `scripts/test backend --integration` and
      `scripts/vuln`.
- [ ] 6. Run "The measurements".
- [ ] 7. Update `docs/setup/ai-players-stream.md`:
  - a new section, "Why higher bids lose", after "The numbers": first
    "What the design session measured" above, with its commit and
    commands; then the probe's results as a table with one row for each
    candidate at each number of games played (2,400, and 9,600 where it
    was played again), holding the candidate, the games, each seed's score
    and wins differences with their margins, and the verdict on the row of
    the largest runs; then, for the four whole-range candidates, a second
    table of the opponents' score difference on each seed; then the
    bid-table rows read; then the commands that reproduce one row of each
    table, the baseline's included. It says that the results are against
    copies only;
  - replace the last paragraph of "The numbers", which says the gap is in
    what the player can do with a hand, with one sentence pointing to the
    new section;
  - in "What is built", `settings.go` holds ten numbers and four fields of
    a measuring probe; in point 7 of "What was agreed", after "No switch
    exists at present", that the probe's four fields are an instrument to
    be deleted by the next unit;
  - in "Points for the next design session", replace the first point with:
    the verdicts are in and what to build from them is to be decided; the
    four probe fields are to be deleted, and their code is in `main` at
    this unit's merge commit; a comparison paired round by round, cut by
    hand size, is the next tool if the three bands proved too coarse.
    Leave the other points.
- [ ] 8. In `docs/setup/handover-to-claude-code.md`, update the AI players
      row's status: why higher bids lose was measured, with the verdicts in
      a phrase; next, a design session decides what to build from them.
      Change nothing else there.

### The measurements

Run them once the code is reviewed and the checks pass, from a build of the
finished working tree. Follow "Measuring a change cheaply" in
`docs/simulator.md`: keep every record outside the checkout, in
`~/runs/why-higher-bids-lose/`, and read one row for each comparison.

**Baselines:** `a=rule rule rule rule`, 2,400 games, seed 1 and seed 2.

**Candidates:** `a=rule:<settings> rule rule rule`, sixteen of them, each
on both seeds. One shift field at a time, the other left at 0:

| Field | Value | Hand sizes (`ShiftMinHand`, `ShiftMaxHand`) |
|---|---|---|
| `LeadBidShift` | 1, then −1 | all (defaults); 2 to 5; 6 to 9; 10 to 13 |
| `FollowBidShift` | 1, then −1 | all (defaults); 2 to 5; 6 to 9; 10 to 13 |

For example `a=rule:LeadBidShift=1,ShiftMinHand=10,ShiftMaxHand=13`.

**Read, for each candidate and seed,** from `just simulate compare
<baseline> <candidate>`: the changed player's row, the one marked `*`, for
its score difference and margin and its difference in share of wins and
margin. For the four whole-range candidates also read the opponents' row
for its score difference and margin.

**Read, for the four whole-range candidates on seed 1,** the two rows of
`just simulate bids -by chose -player <candidate> <record>`, where
`<candidate>` is the changed player as it was named for the run and
`<record>` is that run's seed 1 record of 2,400 games: share made, mean bid
and mean tricks, for the chooser (`yes`) and the others (`no`). Read the
same two rows of the seed 1 baseline once, with `-player a=rule`.

**In doubt:** a candidate whose score interval contains zero on either seed
is played again at 9,600 games on both seeds, against baselines of 9,600
games, and both results are recorded.

**The verdict for each candidate** is one of three, from the largest runs
made of it: "loses", when the score interval lies wholly below zero on both
seeds; "gains", when wholly above on both; "no difference shown" otherwise.
A fall in the share of wins is noted beside it when the interval of the
wins difference lies wholly below zero on either seed.

Write no conclusion beyond the verdicts. If any candidate gains, say so
first in the summary for review.

## Notes
