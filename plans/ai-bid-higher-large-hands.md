# Value trumps correctly, and delete the bid probe

## Goal

The bid probe showed that the rule player gains by bidding one trick higher
at hands of 10 to 13 cards. The design session found the cause: the hand
valuation (`worth`) values trumps too low, and the fault grows with the size
of the hand. This unit corrects the valuation in two places, deletes the
four probe fields and their code, and records the measurements in
`docs/setup/ai-players-stream.md`. No bid is shifted: with the valuation
corrected, the shift no longer gains.

The branch is named for the probe's finding, not for what is built.

## Acceptance criteria

1. `ai.Settings` has exactly these ten fields, all `float64`, and
   `ai.DefaultSettings()` gives them these values:

   | Field | Default |
   |---|---|
   | `LaterRoundDiscount` | 0.6 |
   | `TrumpLaterDiscount` | 0.8 |
   | `SuitLedChance` | 0.25 |
   | `RuffVoid` | 0.6 |
   | `SideLength` | 0.3 |
   | `FollowDiscount` | 0.85 |
   | `NoTrumpsChance` | 0.1 |
   | `BidPressure` | 0.5 |
   | `MinBidScale` | 0.6 |
   | `MaxBidScale` | 1.3 |

2. `simulator.ParsePlayer` returns an error for each of
   `rule:LeadBidShift=1`, `rule:FollowBidShift=1`, `rule:ShiftMinHand=10`,
   `rule:ShiftMaxHand=13` and `rule:RuffSingleton=0.3`, and accepts
   `rule:TrumpLaterDiscount=0.7`, giving the default settings with that one
   field changed.

3. A new function of the toolkit in `internal/ai/chance.go`,
   `atLeast(n, k int, p float64) float64`, returns the chance of `k` or
   more successes in `n` independent tries, each succeeding with chance
   `p`. For `n` from 0 to 13 (a hand is never larger) and `p` from 0 to 1,
   with every tolerance absolute:
   - `atLeast(n, 0, p)` is 1 to within 1e-9;
   - `atLeast(n, k, p)` is 0 when `k > n`;
   - `atLeast(n, 1, p)` equals `1 - (1-p)^n` to within 1e-12;
   - `atLeast(n, n, p)` equals `p^n` to within 1e-12;
   - `atLeast(n, k+1, p)` is at most `atLeast(n, k, p)` plus 1e-9, and
     every result lies between −1e-9 and 1 + 1e-9. The sum is not clamped
     or reordered to make these exact: criterion 5 fixes the arithmetic;
   - `atLeast(13, 3, 0.25)` is 0.6674 to four places and
     `atLeast(5, 2, 0.25)` is 0.3672.

4. The properties the AI tests already check still hold, and their tests
   pass unchanged: every move is legal, a game replays identically, a
   faulty player cannot stop a game, and `worth` gives one chance from 0 to
   1 for each card, at the deal and in play.

5. **The fingerprint check** (a named check, run by hand, not a test). On
   the development machine (amd64), with the simulator built from the
   finished code:

   ```
   just simulate -games 2400 -seed 1 -o ~/runs/new-s1.jsonl rule rule rule rule
   tail -n +2 ~/runs/new-s1.jsonl | sha256sum
   ```

   The digest of the game lines, and the mean score the run prints, are:

   | Games | Seed | Mean score | SHA-256 of the record less its first line |
   |---|---|---|---|
   | 2,400 | 1 | 188.37 | `dfcb33d46173811934629e15b9df5eb8bc19fc0af2b8ed1bcf7d374a4a415952` |
   | 2,400 | 2 | 188.51 | `379709b48d721fb7c0484a647093f5be6d81c5ad79dc5ea86a419a88f995e00d` |
   | 240 | 1 | | `c6d73c6e536d10a2c873dd817d8f4a69d71507fd65f27ee7e7de597cdcdbccb1` |
   | 240 | 2 | | `dab240fa15976c5608ca6e17a73081e025c647c8d0ad55ff866769b02a70af65` |

   The first line of a record is its header, which names the commit and the
   settings; every other line is one game's scores. Equal digests show that
   the player built plays every game exactly as the player that was
   measured. If a digest differs, the arithmetic differs from "Suggested
   shape" somewhere: find where, and do not present the unit on the mean
   score alone. If it cannot be made to match, stop and ask.

6. `TestPinnedRecord` in `internal/simulator/simulator_test.go` passes with
   its pinned digest updated to the value the finished code gives. Its
   comment already says that a deliberate change to a player changes the
   pin.

7. No file in the repository outside `docs/setup/`, `plans/` and `.git`
   mentions `LeadBidShift`,
   `FollowBidShift`, `ShiftMinHand`, `ShiftMaxHand` or `RuffSingleton`,
   apart from the names listed for refusal in
   `internal/simulator/removed_settings_test.go`
   (`grep -rn --exclude-dir=.git --exclude-dir=plans --exclude-dir=node_modules`
   shows it).

8. No test checks what the player bids, which trump it chooses, which card
   it plays, or the worth it gives a particular hand. Tests of the AI check
   legality, replay, the fault fallback and the toolkit's facts only.

## Decisions

None of these needs an ADR: each is cheap to reverse and is recorded with
its measurements in `docs/setup/ai-players-stream.md`.

**1. Correct the valuation; build no shift of the bid.** The probe's gain
has two parts, and only one is a fault in the player. Measured with the
probe before it is deleted, 2,400 games, seeds 1 and 2, score difference of
the changed seat with its 95% margin:

| Candidate (hands of 10 to 13) | Against three of the present player | Against three that use the same shift |
|---|---|---|
| `LeadBidShift=1` | +1.99 ±0.52, +1.92 ±0.52 | +0.94 ±0.47, +1.49 ±0.48 |
| `FollowBidShift=1` | +1.25 ±0.49, +1.05 ±0.49 | +0.19 ±0.50, −0.31 ±0.50 |
| both | +3.24 ±0.71, +2.97 ±0.71 | −2.00 ±0.73, −2.43 ±0.73 |

Both shifts together lose two points once every seat uses them: most of
that gain is one seat claiming the tricks a cautious table leaves
unclaimed, and it does not survive the table changing. A shift is also a
correction stacked on the valuation, which the stream set out to avoid.
Rejected: building both shifts (kept by the letter of the rule for keeping,
but the new player would lose to the old one in its own table); building
the leading shift alone (it holds up, but it patches the symptom at four
hand sizes and leaves play, which uses the same valuation, uncorrected).
With the valuation corrected as below, the shifts no longer gain (decision
4), which shows that the leading shift was the same fault seen from
outside.

**2. A trump's chance of winning by trumping is counted round by round.**
The fault: `worth` gave a low trump a chance to win by trumping only where
the hand held none or one of a side suit, at fixed chances (`RuffVoid`,
`RuffSingleton`) that did not grow with the number of tricks to come. In a
large hand a suit is led three or four times, so a hand trumps the third
round of a suit it holds two of, and trumps a suit it is void in more than
once. Measured by a throwaway calibration (decision 6) at hands of 10 to 13
cards: a low trump in a holding of four or five was given a chance of 0.287
by the seat that chose trump and won 0.384 of the time; 0.083 against 0.320
for the other seats; in a holding of one to three, 0.051 against 0.179.

The rule built: for each side suit of which a card is still unseen, a hand
that holds `length` cards of it may trump its round `length+1`, `length+2`
and so on. The chance of each is `RuffVoid` times the chance that the suit
is led at least that many times in the tricks left, each trick being led in
the suit with chance `SuitLedChance` independently. The chances from every
side suit together go to the trumps held, the largest chance to the lowest
trump, as before.

`RuffVoid` stays at 0.6 and keeps its name: it is now the chance that a
trump wins when it trumps a suit the hand has run out of. `RuffSingleton`
is deleted, with no replacement: the count of rounds does its work.

Measured, the rule in one seat (`RuffVoid` as shown):

| `RuffVoid` | Against three of the present player | Against three that use the same value, the seat with the rule less the seat without |
|---|---|---|
| 0.5 | +1.26 ±0.58, +1.57 ±0.57 | |
| **0.6** | **+2.48 ±0.60, +2.52 ±0.60** | **+1.68 ±0.61, +1.36 ±0.59** |
| 0.7 | +3.27 ±0.74, +3.32 ±0.76 | +1.69 ±0.74, +1.60 ±0.74 |
| 0.8 | +3.76 ±0.86, +4.20 ±0.89 | +0.01 ±0.86, +0.99 ±0.88 |
| 0.9 | +3.63 ±0.96, +4.45 ±0.97 | −1.84 ±0.96, −2.01 ±0.97 |
| 1.0 | +2.97 ±1.05, +3.29 ±1.05 | −5.71 ±1.05, −4.67 ±1.04 |

Mixed line-up at 0.6 (`a=<candidate> rule random random`): +3.18 ±0.53,
+3.72 ±0.52. Values above 0.7 beat the present player by more and then lose
in their own table, the same pattern as the shifts. Between neighbours,
each in a table of the other: 0.7 in a table of 0.6 scored +0.40 ±0.54 and
+0.10 ±0.55; 0.5 in a table of 0.6, −0.44 ±0.51 and −0.46 ±0.49; 0.6 in a
table of 0.7, +0.07 ±0.55 and −0.32 ±0.55; 0.8 in a table of 0.7,
−0.41 ±0.61 and −0.70 ±0.60. Nothing separates 0.6 from 0.7, so the number
does not move. Rejected: 0.8 and 0.9, on their own tables; keeping
`RuffSingleton` as a second number for the second round, which the count of
rounds makes redundant.

**3. A trump waiting behind a higher trump has its own discount,
`TrumpLaterDiscount`, at 0.8.** The fault: a card that can win only after a
higher card an opponent holds has been played is discounted by
`LaterRoundDiscount`, 0.6, for each such card. For a side suit that is
about right. A trump is harder to force out and has the whole round to
wait. Calibration with decision 2 in place, hands of 10 to 13, the seat
that chose trump, trump holdings of four or five: the second-highest trump
out was given 0.732 and won 0.907 of the time; the third, 0.484 against
0.819.

Measured on top of decision 2, against three players with decision 2 alone,
and in its own table (the seat with the number less the seat with decision
2 alone, among three with the number):

| `TrumpLaterDiscount` | Against three with decision 2 alone | In its own table |
|---|---|---|
| 0.7 | +2.10 ±0.46, +1.69 ±0.47 | +1.81 ±0.45, +1.66 ±0.46 |
| **0.8** | **+4.19 ±0.64, +3.93 ±0.64** | **+2.67 ±0.61, +2.59 ±0.60** |
| 0.9 | +5.49 ±0.79, +5.09 ±0.76 | +2.18 ±0.70, +1.90 ±0.73 |
| 1.0 | +3.62 ±0.84, +3.40 ±0.84 | −1.02 ±0.77, −0.92 ±0.79 |

Between neighbours: 0.7 in a table of 0.8 scored −1.09 ±0.50 and
−1.18 ±0.49; 0.9 in a table of 0.8, +0.21 ±0.52 and +0.30 ±0.55; 0.85 in a
table of 0.8, +0.31 ±0.39 and +0.25 ±0.41; 0.8 in a table of 0.9,
−0.13 ±0.50 and −0.33 ±0.52. 0.8 clearly beats 0.7; nothing separates 0.8
from 0.9, so the smaller move from 0.6 is taken. Rejected: raising
`LaterRoundDiscount` for every suit (side-suit cards are not undervalued:
the second-highest card of a side suit of three or four was given 0.647 and
won 0.525); 1.0, which loses in its own table.

**4. The two corrections together are the new default, with no switch.**
Both were measured in the design session and meet the rule for keeping, so
neither is in doubt. Together, one seat with both:

| Line-up | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins |
|---|---|---|---|---|
| Against three of the present player | +7.16 ±0.80 | +6.0% ±1.9% | +7.40 ±0.79 | +6.4% ±1.8% |
| Mixed, `a=<candidate> rule random random` | +4.82 ±0.67 | +6.0% ±1.8% | +5.87 ±0.67 | +6.6% ±1.8% |
| Own table: the new player less the present one, among three new | +4.22 ±0.80 | +5.3% ±1.8% | +3.44 ±0.80 | +4.1% ±1.7% |

The three unchanged players in the first line-up: +0.42 ±0.40 and
+0.58 ±0.40. The probe's shifts on the new player, hands of 10 to 13, among
three of the new player: `LeadBidShift=1` −0.69 ±0.57 and −0.34 ±0.57;
`FollowBidShift=1` −1.86 ±0.47 and −2.18 ±0.49. Four copies of the new
player, 2,400 games, seed 1: mean score 188.37 (seed 2: 188.51); bids made
54.8%; mean bid 1.78 against mean tricks 1.77; a mean decision about 75 µs.

**5. A change must also gain in its own table.** The rule for keeping
(points 12 and 13 of "What was agreed, and why" in
`docs/setup/ai-players-stream.md`) judges a candidate in one seat against
three of the present player. Three times in this unit a candidate won
there and lost once the other three seats played it too. A third line-up is
added: the candidate in one seat against the present player in that seat,
each among three of the candidate
(`a=<candidate> <candidate> <candidate> <candidate>` against
`a=rule <candidate> <candidate> <candidate>`). A change is kept only if its
interval there is clear of zero on both seeds as well; one that gains
against the present player and not in its own table is reported as a gain
taken from that table's habits and is not kept. Rejected: leaving the rule
as it is, which would have kept both shifts and `RuffVoid` at 0.9.

**6. The calibration code is not kept.** The design session measured, in a
scratch copy outside the repository, the chance `worth` gave each card at
the deal against how often the card won a trick, by hand size, by whether
the seat chose trump, and by kind of card. It was a throwaway test inside
package `ai`. A lasting version belongs in the simulator and needs an
exported way to ask the player for a hand's worth; that is a unit of its
own, raised as a point for the next design session. Rejected: adding it
here, which would double the unit.

**7. What the calibration still shows is recorded, not fixed.** With both
corrections in, at hands of 10 to 13:

- A seat that did not choose trump has every card scaled by
  `FollowDiscount`, a certain winner included: the highest trump out is
  given 0.838 and wins every time.
- The top card of a side suit of five or more is given 0.955 by the seat
  that chose trump and wins 0.788 of the time; the second, where the seat
  did not choose, 0.436 against 0.293. Long side suits are trumped more
  than `unruffed` allows, which looks only at the first round.
- A low card of a side suit is given 0.004 to 0.04 and wins 0.03 to 0.13.
  Part of that is tricks nobody wanted, and tricks taken once the bid was
  passed.
- A low trump in a holding of one to three is now given too much: 0.411
  against 0.290 for the seat that chose, 0.252 against 0.186 otherwise.
- The third-highest trump out is still low: 0.690 against 0.811.

The actual figures include what a player chose to do (a seat with its bid
ducks; a seat past it takes everything), so they are not pure measures of
what a card could win.

## Affected

### Binding

- **`internal/ai/settings.go`:** the fields and defaults of criterion 1.
  The four probe fields, `RuffSingleton`, and the probe's part of the
  type's comment go. `TrumpLaterDiscount` sits after `LaterRoundDiscount`.
  The comments say what each number means now: `RuffVoid` is the chance
  that a trump wins when it trumps a side suit the hand holds none of, or
  has run out of; `TrumpLaterDiscount` is what `LaterRoundDiscount` is, for
  a trump.
- **`internal/ai/rules.go`:** `shifted` is deleted, and `Bid` returns
  `best(p.bids(view), rng)`. Nothing else in the file changes.
- **`internal/ai/worth.go`, in `worth` only:**
  - *Trumping.* For each side suit, when there is a trump suit and at
    least one card of the side suit is unseen (the present condition,
    unchanged): with `length` the cards of the suit in the hand and `n` the
    cards in the hand, for each `round` from `length+1` upwards while
    `round <= n` and `round <= length + t.unseenIn(suit)`, one chance of
    `set.RuffVoid * atLeast(n, round, set.SuitLedChance)`. The second bound
    is that a suit cannot be led more times than there are cards of it left
    to play. What is done with the chances is unchanged: sorted from the
    largest down and given to the trumps from the lowest up, each trump
    taking the larger of its worth and its chance.
  - *Waiting.* In the sum that gives `byRank`, the factor raised to the
    power `wait` is `set.TrumpLaterDiscount` for a card of the trump suit
    and `set.LaterRoundDiscount` for any other.
  - `led`, used for side-suit cards, stays `1 - (1-SuitLedChance)^n` as
    written. Do not replace it with `atLeast(n, 1, ...)`: the two differ in
    the last bits, and the fingerprint check is exact.
- **`internal/ai/chance.go`:** `atLeast`, of criterion 3.
- **Must not change:** `bids`, `trumps`, `plays`, `aim`, `winsTrick`,
  `bidScale`, `best`, the `Player` interface, `TakeTurn`, `TakeTurnWith`,
  the simulator's code, the engine. The simulator reads the settings by
  reflection, so it needs no change for the new field.
- **Tests:**
  - `internal/ai/probe_test.go` and
    `internal/simulator/probe_settings_test.go` are deleted by the
    implementation session. No other file uses a helper defined in
    either.
  - `internal/ai/settings_test.go` is rewritten for criterion 1, and
    `internal/simulator/removed_settings_test.go` gains the five names of
    criterion 2. Both are named to the test engineer, as is
    `TestPinnedRecord` for criterion 6.
  - Tests of `atLeast` are new (criterion 3). It is unexported, so they go
    in `internal/ai/chance_test.go`, which is in package `ai`.
- **`docs/setup/ai-players-stream.md`,** in the same change:
  - "What was agreed, and why": point 7 loses its last sentence about the
    probe fields. Points 12 and 13 gain the own-table line-up of decision 5.
  - "What is built": `settings.go` is ten numbers and no switch; the probe
    is gone. The "Measured" paragraph and its table by hand size are
    replaced with figures of the new player, taken from the finished code:
    `just simulate -games 2400 -seed 1 -o FILE rule rule rule rule` (and
    seed 2 for the mean score) prints the mean score, bids made, mean bid,
    mean tricks and decision time; `just simulate bids -by hand,chose
    -player rule FILE` gives the rows for 2, 8 and 13 cards.
  - "Known simplifications": add the five findings of decision 7 in a
    sentence or two each.
  - "The numbers": say that the rows for `RuffVoid` and `RuffSingleton`
    describe the old model of trumping, and that `RuffSingleton` is gone.
  - "Why higher bids lose": keep what is there, and add after the probe's
    tables a section, "What the probe was measuring", holding decision 1's
    table and reasoning; then a section, "The cause: trumps valued too
    low", holding decisions 2, 3, 4 and 6 with every table and figure
    above, and the calibration figures quoted in decisions 2, 3 and 7. The
    "Reproducing them" block gains a sentence that the probe exists only at
    the commit on `main` before this unit's, and that the figures of the new
    sections that use the probe or the calibration cannot be reproduced
    from `main`: the own-table and neighbour figures of decisions 2 and 3
    can, from the finished code, with `RuffVoid` and `TrumpLaterDiscount`
    given on the command line (`TrumpLaterDiscount=0.6` is the old
    discount).
  - "What is left, in order": item 2 no longer says that nothing was found
    to gain for the numbers. It says that the valuation of trumps was
    corrected, worth about seven points, and that the numbers have not been
    tried in the new player. Nothing else in the list changes.
  - "Every idea, and where it stands": in the bidding table, the row "Trump
    choice by length, entries, and the voids and short suits created" now
    says that trumping is counted round by round.
  - "Points for the next design session": replace the first point (the
    verdicts and the probe) with these: the findings of decision 7 are the
    measured faults left in the valuation; a lasting calibration report in
    the simulator (decision 6) would let each be measured again after a
    change; every number in "The numbers" was tried in a player two models
    old and none in the new one. Keep the other points.
  - "Learned the hard way" gains: a gain against three of the present
    player can come from that table's habits, and the own-table line-up
    tells the two apart; the probe showed the size and place of a fault and
    the calibration showed its cause, and the fix came from the second.
- **`docs/setup/handover-to-claude-code.md`:** the AI players' status line
  only, and the date.

### Suggested shape

Measured with exactly this code in the design session's scratch copy; the
fingerprints of criterion 5 are its output.

In `chance.go`:

```go
// atLeast returns the chance of k or more successes in n tries, each
// succeeding with chance p independently of the others.
func atLeast(n, k int, p float64) float64 {
	sum := 0.0
	for i := k; i <= n; i++ {
		sum += choose(n, i) * math.Pow(p, float64(i)) * math.Pow(1-p, float64(n-i))
	}
	return sum
}
```

In `worth`, replacing the `switch length` that appends to `ruffs`:

```go
if hasTrump && !isTrump && t.unseenIn(suit) > 0 {
	for round := length + 1; round <= len(list) && round <= length+t.unseenIn(suit); round++ {
		ruffs = append(ruffs, set.RuffVoid*atLeast(len(list), round, set.SuitLedChance))
	}
}
```

and in the `byRank` loop:

```go
discount := set.LaterRoundDiscount
if isTrump {
	discount = set.TrumpLaterDiscount
}
byRank += holds(wait, pool, higher, opponents) * math.Pow(discount, float64(wait))
```

`worth`'s comments on trumping are rewritten to state the rule of decision
2 in a sentence.

## Open questions

None.

## Tasks

- [ ] `settings.go`: remove the probe fields and `RuffSingleton`, add
      `TrumpLaterDiscount`, rewrite the comments.
- [ ] `rules.go`: delete `shifted`; `Bid` returns the best option.
- [ ] `chance.go`: `atLeast`.
- [ ] `worth.go`: trumping by rounds; the trump's own discount.
- [ ] Delete `probe_test.go` and `probe_settings_test.go`.
- [ ] Test engineer: criteria 1, 2, 3 and 6, with `settings_test.go`,
      `removed_settings_test.go` and `TestPinnedRecord` named to it.
- [ ] Plant faults in `atLeast` and confirm its tests catch them.
- [ ] Run the fingerprint check (criterion 5), all four rows.
- [ ] Run the `grep` of criterion 7.
- [ ] Measure the new player for "What is built" and update
      `docs/setup/ai-players-stream.md` as "Binding" lists.
- [ ] Update the status line and date in
      `docs/setup/handover-to-claude-code.md`.
- [ ] Code review, then `scripts/generate --check`,
      `scripts/test backend --integration` and `scripts/vuln`.

## Notes
