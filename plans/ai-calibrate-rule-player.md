# Settle the rule player's five switches

## Goal

The rule player in `internal/ai` has five switches, each a piece of reasoning
whose worth was in doubt. All five have now been measured with the
simulator. This unit acts on the results: four pieces of reasoning are
removed, one is kept, and all five switches are deleted, as the rule on
switches requires once a switch's worth is settled. No number in
`DefaultSettings` changes.

The unit also records the measurements, the working rules agreed from them,
and how to measure a change without reading more output than a decision
needs.

The unit changes how the default rule player plays. The new play is exactly
the play of the present code with four switches turned off, which is how
the change is checked.

## Acceptance criteria

1. `ai.Settings` has exactly these ten fields, each a `float64`, and no
   others: `LaterRoundDiscount`, `SuitLedChance`, `RuffVoid`,
   `RuffSingleton`, `SideLength`, `FollowDiscount`, `NoTrumpsChance`,
   `BidPressure`, `MinBidScale`, `MaxBidScale`.
2. `ai.DefaultSettings()` returns `LaterRoundDiscount` 0.6, `SuitLedChance`
   0.25, `RuffVoid` 0.6, `RuffSingleton` 0.3, `SideLength` 0.3,
   `FollowDiscount` 0.85, `NoTrumpsChance` 0.1, `BidPressure` 0.5,
   `MinBidScale` 0.6, `MaxBidScale` 1.3.
3. `simulator.ParsePlayer` returns an error for `rule:<name>=<value>` with
   each of the ten removed names, `ReadBids` included: `ReadBids=false`,
   `OverbidChance=false`, `ReadNeeds=false`, `AnticipateLost=false`,
   `SpoilWhenLost=false`, `Alignment=0.7`, `LaterBidFloor=0.3`,
   `WillNeeding=0.95`, `WillOnTarget=0.15`, `WillOver=0.8`.
4. `simulator.ParsePlayer` still accepts a setting of each remaining field:
   for a number drawn for `RuffVoid` and one drawn for `SideLength`,
   `rule:RuffVoid=<a>,SideLength=<b>` gives the default settings with those
   two fields set, and a name equal to the specification.
5. **The play check** (a named check, run by hand, not a test). The game
   lines of a record are every line after the first. Before any code is
   edited, on the unit's branch:

   ```
   F=rule:OverbidChance=false,SpoilWhenLost=false,ReadNeeds=false,AnticipateLost=false
   just simulate -games 2400 -seed 1 -o <outside the checkout>/before1.jsonl $F $F $F $F
   just simulate -games 2400 -seed 2 -o <outside the checkout>/before2.jsonl $F $F $F $F
   ```

   After the code is finished:

   ```
   just simulate -games 2400 -seed 1 -o <outside the checkout>/after1.jsonl rule rule rule rule
   just simulate -games 2400 -seed 2 -o <outside the checkout>/after2.jsonl rule rule rule rule
   ```

   `tail -n +2 FILE | sha256sum` gives the same value for `before1` and
   `after1`, and the same for `before2` and `after2`. On the machine where
   the plan was written (Go 1.27.5, linux/amd64) the values were
   `62f176f2…40e7e1` for seed 1 and `909dadb0…2038d2` for seed 2; another
   machine may give other values, so the comparison is always between the
   two records made in the session. Both runs report no faults.
6. The tests that existed before the unit and do not concern a removed
   switch, number or helper still pass unchanged in what they assert: every
   move the rule player offers is legal, a game replays identically, and a
   faulty player cannot stop a game. One test is the exception:
   `TestPinnedRecord` in `internal/simulator/simulator_test.go` pins the
   checksum of a record that seats the default rule player, and the unit
   changes both that record's header and its play. Its pinned value is
   replaced by the value the finished code gives, and nothing else in it
   changes.
7. `scripts/test`, `scripts/lint`, `scripts/test backend --integration` and
   `scripts/vuln` pass, and a second run of `scripts/generate` changes
   nothing.
8. No file under `internal`, `cmd`, `docs/simulator.md` or
   `docs/rewrite/decisions.md` names a removed switch, number or helper
   (`grep -rnE 'ReadBids|OverbidChance|ReadNeeds|AnticipateLost|SpoilWhenLost|LaterBidFloor|WillNeeding|WillOnTarget|WillOver|poissonAtMost|sureWinners|willTake|keepsChoice|aimFewest' internal cmd docs/simulator.md docs/rewrite/decisions.md`
   prints nothing; `Alignment` is checked by eye, since the word may occur
   otherwise).

## Decisions

None is marked "ADR": each is cheap to reverse and is recorded with its
measurements in `docs/setup/ai-players-stream.md`.

All measurements below are of one changed player in one seat against three
others, 2,400 games, paired with a baseline run on the same seed.
Differences are the changed player's mean final score, the candidate less
the baseline, with the 95% margin. "Old baseline" is the player before this
unit, every switch on. "New baseline" is the old one with `OverbidChance`
and `SpoilWhenLost` off.

1. **`OverbidChance` is deleted with its reasoning and its numbers
   `Alignment` and `LaterBidFloor`.** A bid is still judged twice, as the
   bid that wins the choice of trump and as a bid under another's trump. It
   takes the first score when no earlier bid equals or exceeds it, and the
   second otherwise. Nothing estimates whether a later bidder will go
   higher.
   - Reason: off against the old baseline scored +0.67 ±0.34 (seed 1) and
     +0.56 ±0.33 (seed 2). Raising `Alignment` to 0.9 gained +0.28 ±0.23
     and `LaterBidFloor` to 0.6 gained +0.16 ±0.10 (seed 1), each of which
     makes being outbid look more likely, while switching the estimate off
     gained more: the estimate is wrong in shape, not only in size.
   - Rejected: keeping the switch, off by default, until measured
     frequencies of being outbid exist. The replacement is a table read
     from games and reuses none of this code.
2. **`SpoilWhenLost` is deleted with the spoiling.** A player whose bid is
   lost takes every trick it can.
   - Reason: off against the old baseline scored +0.48 ±0.05 and
     +0.46 ±0.05, with the share of wins at 0.0% ±0.6% and +0.2% ±0.7%.
     Each opponent gained +0.14 ±0.11 (seed 1). Spoiling costs the player
     more than three times what it costs each opponent.
   - Rejected: keeping it, off, until opponents exist that are not copies.
     The loss is one point given up for each trick, whoever the opponents
     are.
   - Spoiling late in a close game, where a rival's bonus decides the
     winner, is noted under adjusting risk to the standings.
3. **`ReadNeeds` is deleted with its reasoning and its numbers
   `WillNeeding`, `WillOnTarget` and `WillOver`.** Every opponent still to
   play to a trick is assumed to take it if it can.
   - Reason: off against the new baseline scored +0.68 ±0.45 and
     +0.72 ±0.47. With it on and `WillOnTarget` raised from 0.15, the gain
     over the new baseline was +0.33 ±0.27 and +0.46 ±0.28 at 0.5,
     +0.41 ±0.33 and +0.55 ±0.34 at 0.7, +0.37 ±0.37 and +0.68 ±0.39 at
     0.85: the weaker the reasoning, the better, and nothing beat off.
     `WillOver` at 1.0 and `WillNeeding` at 1.0 changed nothing that could
     be seen.
   - Rejected: keeping it with milder numbers, which no measurement
     supports.
   - The belief is true of the opponents measured, which are copies that
     duck once they have their bid, so the fault is probably in how the
     belief is used. This is a judgement.
4. **`AnticipateLost` is deleted with its reasoning and the helper
   `sureWinners`.** A bid is lost only when the count of tricks proves it.
   - Reason: against the old baseline, off scored +0.08 ±0.02 on both
     seeds. Against the new baseline every game played identically with it
     on or off (difference 0.00 ±0.00 on both seeds).
5. **`ReadBids` is deleted as a switch and its reasoning is kept**, always
   on, with its numbers `BidPressure`, `MinBidScale` and `MaxBidScale`.
   - Reason: off scored −1.17 ±0.50 and −0.99 ±0.52 against the old
     baseline, and −1.29 ±0.50 and −1.20 ±0.51 against the new one.
6. **No number changes.** Fifteen single changes to the ten remaining
   numbers were measured against the old baseline on seed 1 (the table is
   under "What the stream document records" below). Every change that
   raises the bids lost clearly. None gained clearly enough to keep under
   decision 9, and none was confirmed on a second seed or measured in the
   new player.
7. **The three removals together**, old player against new in one seat:

   | Opponents | Seed 1 | Seed 2 |
   |---|---|---|
   | `rule rule rule` | +1.56 ±0.56 | +1.62 ±0.55 |
   | `rule random random` | +0.83 ±0.50 | +1.10 ±0.51 |
   | `random random random` | +0.77 ±0.47 | +0.41 ±0.47 |

   The share of wins did not fall clearly in any of the six.
8. **Two line-ups judge a change from now on.** Copies decides: the
   candidate in one seat against three of the current rule player,
   `a=<candidate> rule rule rule`. Mixed is a safety check:
   `a=<candidate> rule random random`; a change must not clearly lose
   there, and a gain there alone keeps nothing. Each better player joins
   the pool as it arrives.
   - Reason: the random player is the only other player, and tuning to beat
     it works against the goal.
9. **The rule for keeping reasoning or moving a number.** Kept when the
   score gain's interval is clear of zero on two seeds, in copies, at 2,400
   games each. Removed when negative or zero. In doubt when the interval
   contains zero on either seed: play up to 9,600 games on each seed, and
   remove if it still contains zero. A clear fall in the share of wins on
   either seed stops a change whatever the score says, and is reported.
   - Rejected: a fixed least gain such as half a point. A small gain that
     is clearly real costs nothing to keep.
10. **The strongest player at the time is made selectable by a host once
    the front end's setup screen exists.** Nothing is done about it in this
    unit, and the rule player is not tuned for people meanwhile.
    - Reason: no person can play any AI player until that screen exists;
      the sampling step may come first and decide which player it is.
11. **The simulator's code does not change.** `override` in
    `internal/simulator/player.go` decodes a value into a field of any
    type, so a switch added later works as before. With no switch in
    `ai.Settings`, no test can set a boolean setting; the tests that did so
    are changed to numbers (see "Affected").
12. **The old player can no longer be seated** once its switches are gone.
    It is weaker in all three line-ups of decision 7.

## Affected

### `internal/ai`

- `settings.go`: remove the five switches and the five numbers
  `Alignment`, `LaterBidFloor`, `WillNeeding`, `WillOnTarget`, `WillOver`
  from `Settings` and `DefaultSettings`. Reword the type's comment: it
  holds a switch for each piece of reasoning whose worth is in doubt, of
  which there is none at present, and every number the reasoning uses. Drop
  the sentence that describes `ReadBids` as a switch; `BidPressure`'s
  comment must describe the scaling without naming `ReadBids`.
- `rules.go`:
  - `bidScale`: drop the test of `ReadBids`; keep the rest.
  - `keepsChoice` is removed. In `bids`, an option's score is the `choose`
    score when no earlier bid equals or exceeds it, and the `follow` score
    otherwise. Update the comment on `bids`: the two are chosen between by
    whether the bid would lead the bidding so far.
  - `aim`: a bid is lost when `need < 0 || need > left`. A lost bid gives
    `aimMost`; otherwise `aimBid`. Remove `aimFewest`, its case in `plays`,
    the counting of opponents and the parameters `aim` no longer uses.
    Update the comment on `aim`.
  - Remove `sureWinners`.
  - Remove `willTake`; in `winsTrick` the chance is multiplied by
    `1 - t.canBeat(seat, c, led)` for each seat still to play. Remove the
    variable `left` there if nothing else uses it.
- `chance.go`: remove `poissonAtMost`.
- Tests, all in package `ai`, changed by the implementation session:
  - `chance_test.go`: remove `TestPoissonAtMostKnownValues` and
    `TestPoissonAtMostIsACumulative`.
  - `rules_test.go`: remove `TestSureWinners` and anything only it uses.
    `TestRulePlayerOffersExactlyTheLegalChoices` runs with
    `DefaultSettings()` on each of its three seeds, 21, 22 and 23, in
    place of one seed for each variant.
  - A new file, `settings_test.go`, package `ai_test`, written by the test
    engineer: the tests of acceptance criteria 1 and 2.
  - `worth_test.go`: remove `settingsVariants` and `namedSettings`; the
    tests that ranged over the variants use `DefaultSettings()`.
- Anything left unused after these removals is removed (the linter reports
  it). No other behaviour changes: `worth.go`, `knowledge.go`, `turn.go`,
  `player.go` and `random.go` are not edited.

### `internal/simulator` and `cmd/simulator`

No code changes but comments and one usage string. Tests and examples that
named a removed setting use a remaining number.

- In every test file under `internal/simulator`, replace as text, in this
  order: `ReadBids=false` with `SideLength=0.6` (differs from the default
  0.3), `ReadBids=true` with `SideLength=0.3` (equals the default),
  `want.ReadBids = false` with `want.SideLength = 0.6`, and then every
  `ReadBids` that is left with `SideLength`. Reword a comment or a failure
  message to match. The exceptions are the entries listed for
  `simulator_test.go` and `header_test.go` below. The files are
  `bids_test.go`, `compare_test.go`, `control_test.go`, `label_test.go`,
  `report_test.go`, `simulator_test.go`, `workers_test.go` (package
  `simulator_test`, named to the test engineer) and `internal_test.go`,
  `seating_test.go` (package `simulator`, changed by the implementation
  session).
- `simulator_test.go`, the list of specifications that must fail in the
  test of `ParsePlayer`: `rule:ReadBids=1` is removed (as
  `rule:SideLength=1` it would be valid); `rule:ReadBids="false"` becomes
  `rule:SideLength="0.6"`; `rule:ReadBids` becomes `rule:SideLength` and
  `rule:ReadBids=` becomes `rule:SideLength=`. The list keeps
  `rule:RuffVoid=true`. The two entries naming one field twice become
  `rule:SideLength=0.6,SideLength=0.3` and
  `rule:SideLength=0.6,SideLength=0.6`.
- `simulator_test.go`, `TestPinnedRecord`: the implementation session
  replaces the pinned checksum with the one the test reports, once the play
  check of criterion 5 has passed, and changes nothing else in the test.
- `simulator_test.go`, `TestParsePlayerOverrideProperty`: draw two numbers
  and set `RuffVoid` and `SideLength`, as acceptance criterion 4 says.
- `header_test.go`, the list of specifications that must fail:
  `rule:readbids=false` becomes `rule:sidelength=0.6`,
  `rule:READBIDS=false` becomes `rule:SIDELENGTH=0.6`,
  `rule:ReadBids=false,readbids=true` becomes
  `rule:SideLength=0.6,sidelength=0.3`,
  `rule:readbids=false,ReadBids=false` becomes
  `rule:sidelength=0.6,SideLength=0.6`, and `rule:ReadBids=null` becomes
  `rule:SideLength=null`.
- A new test for acceptance criterion 3, written by the test engineer in a
  new file of package `simulator_test`. Criterion 4 is the changed
  `TestParsePlayerOverrideProperty`.
- `internal/simulator/player.go`: the two comments that give
  `ReadBids=false,RuffVoid=0.5` as an example use
  `SideLength=0.6,RuffVoid=0.5`.
- `cmd/simulator/main.go`: `playerUsage` gives
  `rule:SideLength=0.6,RuffVoid=0.5`.

### Documents

- `docs/simulator.md`:
  - the example `rule:ReadBids=false,RuffVoid=0.5` becomes
    `rule:SideLength=0.6,RuffVoid=0.5`; in "Comparing two runs" the second
    run becomes `-o ~/runs/side-length.jsonl a=rule:SideLength=0.6 rule
    rule rule` and the `compare` line names that file;
  - a new section, "Measuring a change cheaply", placed after "Running
    it". Its content is under "The new section" below.
- `docs/rewrite/decisions.md`, D-30: the sub-bullet that says the two
  scores "are weighed by the chance that the bid ends up highest, which
  depends on how many bid later, how many tricks are left unclaimed, and
  the size of the bid against the hand" is replaced by: the bid takes the
  first score when no earlier bid equals or exceeds it and the second
  otherwise; an estimate of the chance that a later bidder goes higher was
  measured as a guess, cost points and was removed, and is to be rebuilt
  from measured frequencies. The bullet on a lost bid says "may" and
  stays.
- `docs/setup/ai-players-stream.md`: see "What the stream document
  records" below.
- `docs/setup/handover-to-claude-code.md`: the AI players row's status
  becomes: the five switches settled, four pieces of reasoning removed, no
  number changed; next, a design session chooses between the sampling
  player and finding why higher bids fail. Update "Last updated".

### Must not change

- `docs/setup/simulator-stream.md`: it belongs to another track. Its
  record of a `ReadBids` comparison is history and stays.
- `docs/rewrite/simulator-design.md`.
- The engine, the API, the front end, the server's `ai.TakeTurn` and the
  personality enum.
- Any value in `DefaultSettings` that remains.

### The new section of `docs/simulator.md`

"Measuring a change cheaply", in the document's own style, saying:

- Runs and records cost nothing to a reader; only what is printed and read
  back does. Never play fewer games or fewer runs to shorten the output.
- Keep every record, outside the checkout, so that detail can be asked for
  later without playing or reading anything twice.
- Read one line for each comparison: the changed player's row from
  `compare` (the row marked `*`). Read more only when that row surprises.
- Ask for a bid table only when a decision depends on it, and then with
  one cut and one player.
- Never read a record file; it is read by `compare` and `bids`.
- When filtering output with a shell tool, check the filter on one run
  before using it on many: a filter that picks the wrong line loses the
  figures of every run it was used on.
- Of this document, a measurement needs the sections "Running it" and
  "Comparing two runs", and of "The report" the part up to and including
  the paragraph "Reading it". "Bids against tricks" is read when a bid
  table is wanted. "What decides a game", "The record" and "The control
  checks" matter only to a change to the simulator or a doubt about it.

### What the stream document records

`docs/setup/ai-players-stream.md` is rewritten where the unit changes it,
keeping its form:

- **"What was agreed, and why":**
  - point 3: spoiling was measured and removed (see the new section); the
    rule against targeting one opponent stands;
  - point 6: the weighing is now by whether an earlier bid already leads;
    the estimate for later bidders was removed and waits for measured
    frequencies;
  - point 7: add that no switch exists at present;
  - new points for decisions 8, 9 and 10 of this plan, each with its
    reason.
- **"What is built":** `rules.go` no longer spoils; `settings.go` is ten
  numbers and no switch. Replace "Not measured" and its table with the
  measured state: four copies of the player, 2,400 games, mean score
  183.67 (seed 1) and 184.14 (seed 2); bids made 52.9%; mean bid 1.53
  against mean tricks 1.77; a mean decision takes about 53 µs. By hand
  size, seed 1, as chooser and not: 2 cards, bid 1.49 and 0.22 against
  tricks 1.42 and 0.19; 8 cards, 3.46 and 1.29 against 3.79 and 1.40; 13
  cards, 4.58 and 1.79 against 5.23 and 2.59.
- **"Known simplifications":** the item on `keepsChoice` becomes: nothing
  estimates whether a later bidder goes higher.
- **A new section, "Measured and removed"**, a `##` heading of its own
  placed after "## What is built" (whose last part is the paragraph "Known
  simplifications") and before "## What is left, in order". It opens by saying how every figure was measured (the
  paragraph that opens "Decisions" above) and that the code of each is in
  `main` at commit `cb2226d`. Then, for each of `OverbidChance`,
  `SpoilWhenLost`, `ReadNeeds` and `AnticipateLost`: what it did, the
  figures from decisions 1 to 4, why it probably failed (marked as a
  judgement where the decision marks it), what a new attempt needs, and the
  command that reproduces the measurement at that commit, for example
  `just simulate -games 2400 -seed 1 -o FILE a=rule:OverbidChance=false
  rule rule rule` compared with the baseline `a=rule rule rule rule`. What
  a new attempt needs:
  - `OverbidChance`: from the simulator, how often a bid that led was then
    outbid, by hand size, tricks unclaimed and number still to bid;
  - `SpoilWhenLost`: a measure of the chance of winning late in a game,
    with risk by standing;
  - `ReadNeeds`: a new use of the belief, and opponents that are not
    copies;
  - `AnticipateLost`: nothing; it had no effect once spoiling was gone.
  All four were measured against copies only. The section ends with the
  table of decision 7 and with `ReadBids`, kept, and its figures.
- **A new section, "The numbers"**, a `##` heading directly after it: the judged numbers were
  tried one at a time, in the old player, on seed 1, against copies; none
  was confirmed on a second seed. The table:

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

  And the finding: the bid table shows mean tricks above mean bid at
  almost every hand size, yet every change that raises the bids loses
  points. The player makes about 53% of its bids and makes fewer when it
  bids higher. The gap is in what the player can do with a hand, not in
  the numbers.
- **"What is left, in order":** item 1 is done. Item 2 is done for the
  switches; for the numbers, nothing was found to gain.
- **"Every idea, and where it stands":** update each row the unit
  touches, pointing at "Measured and removed":
  - "Condition the bid on bids made…": built and kept, worth about a
    point; the part in `keepsChoice` removed;
  - "Two-card rounds…": its last sentence becomes that an equal bid made
    earlier keeps the trump choice in `bids`;
  - "Bid lost: spoil generally, never one player": measured and removed;
  - "Decide early that the bid is lost…": measured and removed for certain
    trump winners;
  - "Spot opponents past their bids…": not built; `ReadNeeds` measured and
    removed;
  - "Lead low when wanting to lose, lower when the table has what it bid":
    not built; stage 4;
  - "Reassess after every trick…": not built; stage 4;
  - "More risk when trailing": add spoiling late in a close game.
- **"What the AI players need from the simulator":** the four needs "to
  restart this stream" are met. Under "Later", add: one command that
  measures many candidates against one baseline and prints one row for
  each, wanted when tuning means hundreds of runs.
- **A new section, "Points for the next design session"**, a `##` heading
  before "## Learned the hard way" (it is not a
  plan of the next unit):
  - why higher bids lose is unexplained, and is the largest known
    weakness;
  - `SuitLedChance` 0.18 and `BidPressure` 0.8 are the two changes worth
    measuring again in the new player, on two seeds;
  - the mixed line-up should become one player of each kind when the
    sampling player exists;
  - the step that makes the strongest player selectable is ready when the
    front end's setup screen exists (`frontend-stream.md`), and needs a
    first name that does not describe how the player plays;
  - every result so far is against copies or the random player.
- **"Learned the hard way":** add:
  - a switch's worth depends on the others: `AnticipateLost` went from a
    small cost to no effect once spoiling was removed, so the remaining
    switches are measured again after each removal;
  - a change that raises the bids is not shown to be good by the bid
    table; only the paired score decides;
  - settings given on the command line let a design session measure
    without changing code, so a plan can state what play the code must
    reproduce.

## Open questions

None.

## Tasks

- [ ] Make the two "before" records of the play check (criterion 5) and
      note their two checksums, before editing any code.
- [ ] `internal/ai/settings.go`: remove the five switches and five numbers.
- [ ] `internal/ai/rules.go` and `chance.go`: remove the reasoning and the
      helpers as "Affected" says.
- [ ] `internal/ai` tests: remove and simplify as "Affected" says.
- [ ] `internal/simulator` tests in package `simulator`: replace the
      settings named.
- [ ] `internal/simulator/player.go` and `cmd/simulator/main.go`: the
      examples in comments and the usage string.
- [ ] Test engineer: the replacements in the `simulator_test` files named,
      the changed lists and property, the new test of criterion 3 and
      `internal/ai/settings_test.go` for criteria 1 and 2. Check its diff as `docs/testing.md` says.
- [ ] Run `scripts/test` and `scripts/lint`.
- [ ] Make the two "after" records and compare the checksums.
- [ ] Replace the pinned checksum in `TestPinnedRecord`.
- [ ] `docs/simulator.md`: the examples and the new section.
- [ ] `docs/rewrite/decisions.md`: D-30.
- [ ] `docs/setup/ai-players-stream.md` and the handover's status line.
- [ ] Run the check of criterion 8.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch; fix what it finds.
- [ ] Run a second `scripts/generate`, `scripts/test backend
      --integration` and `scripts/vuln`.

## Notes
