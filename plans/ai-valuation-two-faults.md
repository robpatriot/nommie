# Correct two faults of Reckoner's valuation

## Goal

`simulator worth`, the calibration report, shows two faults in the chance
Reckoner gives a card of winning a trick
(`docs/setup/ai-players-stream.md`, "Known simplifications"):

- a card that is certain to win is scaled down with the rest of the hand
  when another seat chooses trump: the highest trump out is given 0.850 and
  wins every time;
- a side-suit card is protected from being trumped only on the first round
  of its suit, though many such cards can win only on the second round or
  later, when more opponents have run out of the suit.

This unit corrects both, with no switch and no new number. Both were
measured in a scratch copy of the code before this plan was written;
"Decisions" holds the figures. Together they are worth about three points a
game against three of the present player.

The unit is limited to these two faults. The other findings of the report
are not touched; they are read again from the report afterwards and
recorded.

## Acceptance criteria

Terms: `unruffed`, `scaled`, `worth`, `table` and the chance helpers are
unexported names of package `internal/ai`. "The present player" is
Reckoner at `origin/main` commit `b57e8cd`.

**The chance that a round of a side suit is not trumped**

1. `table.unruffed(suit, round)` takes the round as its second argument,
   counted from 1, and returns a chance from 0 to 1.
2. For round 1 it returns, for any table, the product over the three other
   seats of `1 − voidChance(seat, suit) × holdsTrump(seat)`: what
   `unruffed(suit)` returns in the present player.
3. For any table and suit it does not rise as the round rises:
   `unruffed(suit, r+1) ≤ unruffed(suit, r)`.
4. It is 1 for every round when the table has no trump suit, and when every
   other seat is known to be void in the trump suit.
5. For a seat known to be void in the suit, that seat's factor is
   `1 − holdsTrump(seat)` at every round.
6. A worked example. At the deal of a 13-card round (nothing undealt, three
   opponents of 13 cards, pool 39), trump spades, the viewer holding five
   hearts and no spade, so that 8 hearts and 13 spades are unseen. Each
   opponent holds a trump with chance `h = 1 − holds(0, 39, 13, 13)`.
   `unruffed(hearts, 1)` is `(1 − v × h)³` with `v = holds(0, 39, 8, 13)`,
   and `unruffed(hearts, 2)` is `(1 − w × h)³` with
   `w = holdsAtMost(1, 39, 8, 13)`.

**Scaling**

7. `scaled(chances, factor)` returns 1 for a chance of 1 or more, whatever
   the factor, 0 included. For a chance below 1 it returns
   `min(chance × factor, 1)`, as now. It still returns a new slice of the
   same length and leaves its argument unchanged.
8. `ReckonerPlayer.DealWorth(view, false)` gives a chance of exactly 1 to
   the highest trump not yet seen when the viewer holds it, in any round
   with a trump suit, for any settings whose numbers lie between 0 and 1.
   (At present it gives `FollowDiscount`.)

**What does not change**

9. In a round with no trump suit, `worth` returns for every hand and
   table what the present player returns. No new test is required: the
   change to `worth` is confined to side suits under a trump suit, and the
   second checksum of criterion 11 would show a slip.
10. Every existing test of legality, replay and fault fallback passes
    unchanged. `ai.Settings` keeps exactly its ten fields with their
    present defaults.

**The play is the play that was measured**

A record's first line holds the build and the settings; the lines after it
hold the games. The checks below compare the game lines only.

11. Built from the finished branch, these commands print these checksums
    (on amd64, the processor type the pinned record is taken on):

    ```
    just simulate -games 240 -seed 1 -o /tmp/n1.jsonl reckoner reckoner reckoner reckoner
    tail -n +2 /tmp/n1.jsonl | sha256sum
    b5e26504803eaea2b6dd90e8eb06653ad10abab14ee6055b1d1ae87beb3708c4

    just simulate -games 240 -seed 2 -o /tmp/n2.jsonl reckoner reckoner random random
    tail -n +2 /tmp/n2.jsonl | sha256sum
    42cffdaf415259e2e9a0c106a022ff62877f227e2547b150125f10e19e8abfd7
    ```

    For comparison, the first command at `b57e8cd` gives
    `c6d73c6e536d10a2c873dd817d8f4a69d71507fd65f27ee7e7de597cdcdbccb1`.
    These are checks run by hand and reported in the summary, not tests in
    the repository: a test may not pin how a player chooses beyond
    `TestPinnedRecord`.
12. `TestPinnedRecord` in `internal/simulator/simulator_test.go` passes
    with its pinned hash updated to the value the finished build gives,
    and no other change to the test. The new value is not given here: the
    hash covers the record's first line, which the scratch copy's
    temporary settings changed. Criterion 11 alone shows that the play is
    right; the hash is updated only once both its checksums match.
13. Four copies of the finished player, 2,400 games, report a mean score of
    191.18 on seed 1 and 191.53 on seed 2
    (`just simulate -games 2400 -seed 1 reckoner reckoner reckoner reckoner`).

## Decisions

Every figure below is the changed seat's mean final score less the
unchanged seat's, with its 95% margin, seed 1 then seed 2, at 2,400 games
unless 9,600 is stated. The line-ups are those of
`docs/setup/ai-players-stream.md`, point 12: copies (the candidate against
three of the base player), own table (the candidate less the base player in
one seat, among three of the candidate) and mixed (the candidate, one base
player and two random players). They were played by a scratch copy of the
code at `b57e8cd` with temporary switches, checked to play the same games
as `main` with the switches off. Those records replay only under that
build, so they are not kept as evidence; the figures are.

### 1. A side-suit card is protected for the round on which it would win

In `worth`, a side-suit card in a round with a trump suit is multiplied by
`unruffed`, the chance that no opponent can trump the suit. At present that
is always the chance for the first round: that no opponent is void in the
suit and holds a trump. But the valuation already knows on which round each
way of winning happens:

- by rank after `wait` higher cards held by opponents have been drawn by
  lower cards of the hand: round `wait + 1`;
- by length, once the `rounds` cards held above it have been played: round
  `rounds + 1`.

Each way is now multiplied by the chance for its own round. An opponent can
trump round `r` of a suit if it holds fewer than `r` cards of it and holds
a trump, so `unruffed(suit, r)` is the product over the other seats of
`1 − short × holdsTrump(seat)`, where `short` is the chance that the seat
holds at most `r − 1` cards of the suit: 1 for a seat known to be void in
it, otherwise `holdsAtMost(r − 1, pool(suit), unseenIn(suit), held[seat])`.

Measured, the base player being the present player:

| Line-up | Seed 1 | Seed 2 |
|---|---|---|
| Copies | +2.81 ±0.71 | +3.32 ±0.73 |
| Own table | +2.46 ±0.71 | +3.49 ±0.72 |
| Mixed | −0.09 ±0.66 | −0.38 ±0.67 |
| Mixed, 9,600 games | −0.22 ±0.34 | +0.05 ±0.34 |

The share of wins rose in copies (+2.5% ±1.8%, +3.7% ±1.7%) and in own
table (+3.8% ±1.8%, +3.1% ±1.7%). In mixed it fell on seed 1 at 2,400
games (−2.3% ±1.8%) and not at 9,600 (−0.8% ±0.9%, +0.5% ±0.9%), so the
fall is not clear.

Alternatives rejected:

- **The round for winning by rank only, winning by length left at the first
  round.** Copies +2.34 ±0.70 and +2.98 ±0.72; own table +2.11 ±0.70 and
  +3.34 ±0.71; mixed at 9,600 games −0.41 ±0.33 and −0.21 ±0.33, a clear
  loss on seed 1. It gains less and is less consistent.
- **A weaker form, with a new number.** The extra chance of being trumped
  after the first round was multiplied by a strength. With winning by
  length included, copies and own table:

  | Strength | Copies | Own table |
  |---|---|---|
  | 0.25 | +0.89 ±0.49, +1.47 ±0.47 | +1.00 ±0.47, +1.19 ±0.47 |
  | 0.5 | +1.80 ±0.60, +2.57 ±0.61 | +2.07 ±0.60, +2.52 ±0.59 |
  | 0.75 | +2.38 ±0.68, +3.22 ±0.68 | +1.78 ±0.67, +3.22 ±0.66 |
  | 1 (chosen) | +2.81 ±0.71, +3.32 ±0.73 | +2.46 ±0.71, +3.49 ±0.72 |

  The gain rises with the strength and full strength needs no number. The
  report suggested a weaker form: at full strength the second and third
  cards of a side suit are given less than they win (see "Notes for the
  handover"). The score decides, not the report.
- **Removing `SideLength`,** on the ground that the round for winning by
  length now covers what it stood for. Not measured; it is one of the
  numbers, outside this unit.

### 2. A certain winner is not scaled

The bidding multiplies every card's chance by a factor for the bids already
made (`bidScale`) and, for a bid made under another seat's trump, by
`FollowDiscount`. The choice of trump uses the first factor. A card whose
chance is 1 is one nothing unseen can beat, played to a trick it cannot
lose: neither the other seats' bids nor their choice of trump changes that.
`scaled` now leaves a chance of 1 at 1. That covers the bidding, the choice
of trump and `DealWorth`, which all scale through it.

A chance of 1 arises exactly, with no rounding: the highest trump not yet
seen; and a side-suit or plain card nothing unseen beats that no opponent
can trump and that the seat itself will lead.

Measured at 9,600 games:

| Base player | Line-up | Seed 1 | Seed 2 |
|---|---|---|---|
| The present player | Copies | +0.19 ±0.09 | +0.06 ±0.09 |
| | Own table | +0.17 ±0.09 | +0.06 ±0.09 |
| With decision 1 | Copies | +0.15 ±0.08 | +0.12 ±0.08 |
| | Own table | +0.14 ±0.08 | +0.15 ±0.08 |
| | Mixed | +1.42 ±0.12 | +1.44 ±0.12 |

On the present player alone the interval on seed 2 contains zero, at 2,400
games and at 9,600. On top of decision 1, which is what is built, it is
clear of zero on both seeds in copies and in own table, so the rule for
keeping (point 13 of the track file) keeps it. The share of wins did not
fall in any line-up.

Alternative rejected: **exempt a certain winner from `FollowDiscount` but
not from the factor for the bids made.** On top of decision 1 at 9,600
games: copies +0.07 ±0.06 and +0.06 ±0.06, own table +0.07 ±0.06 and
+0.07 ±0.06. It is kept by the rule too, gains half as much, and needs a
second scaling function. A smooth form, which would discount a likely
winner less than an unlikely one, was rejected unmeasured: it changes the
strength of `FollowDiscount` for every card, which is a change to a number.

### 3. Both together, with no switch

| Line-up | Seed 1 score | Seed 1 wins | Seed 2 score | Seed 2 wins |
|---|---|---|---|---|
| Copies | +3.04 ±0.72 | +2.9% ±1.8% | +3.59 ±0.74 | +4.6% ±1.8% |
| Own table | +2.69 ±0.72 | +3.7% ±1.7% | +3.65 ±0.73 | +3.6% ±1.7% |
| Mixed | +1.56 ±0.68 | +0.3% ±1.8% | +1.17 ±0.69 | +2.4% ±1.9% |

Each piece is measured and kept, so neither gets a switch (point 7 of the
track file).

### 4. No record in `docs/adr/`

Neither decision is costly to reverse, and the track file holds the
measurements.

## Affected

### Binding

- `internal/ai/knowledge.go`: `unruffed` gains the round, as criteria 1 to
  6 and decision 1 state. No other function of `table` changes.
- `internal/ai/worth.go`:
  - `worth`, for a side-suit card in a round with a trump suit: each term
    of winning by rank is multiplied by `unruffed(suit, wait + 1)`, and
    winning by length by `unruffed(suit, rounds + 1)`; the card's worth is
    the larger of the two products, then multiplied by the chance that the
    suit is led exactly as now.
  - The chain from card to card is unchanged: the value carried down as
    `above`, from which a lower card's chance of winning by length is
    made, is the larger of the two ways **before** either is multiplied by
    `unruffed`, as it is now.
  - Trumps, plain cards in a round with no trump suit, the chances a hand's
    own trumps gain by trumping (`ruffs`), and `leading` are unchanged.
  - `scaled` as criterion 7 states.
- `internal/ai/reckoner.go`: no change of behaviour beyond what `scaled`
  brings. The comment of `DealWorth` says that a certain winner is not
  discounted.
- `ai.Settings` and `DefaultSettings`: unchanged.
- The simulator's code: unchanged. `TestPinnedRecord`'s hash is updated.
- `docs/simulator.md`, "The valuation against tricks": the sentence on
  what the chance is says that the scaling for a seat that did not choose
  trump leaves a certain winner at 1.
- `docs/setup/ai-players-stream.md` and the status line of
  `docs/setup/handover-to-claude-code.md`: updated as `CLAUDE.md` says,
  with what "For the track file" below holds.

### Suggested shape

This is the scratch copy's code with its switches taken out. In that form
it has not been compiled or run.

`knowledge.go`, replacing `unruffed`:

```go
// unruffed returns the chance that no opponent is able to trump the given
// round of a suit, counted from 1 among the rounds still to be played: an
// opponent can if it holds fewer cards of the suit than the round's number
// and holds a trump.
func (t table) unruffed(suit engine.Suit, round int) float64 {
	chance := 1.0
	pool, unseen := t.pool(suit), t.unseenIn(suit)
	for seat, held := range t.held {
		s := engine.Seat(seat)
		if s == t.me {
			continue
		}
		short := 1.0
		if !t.isVoid(s, suit) {
			short = holdsAtMost(round-1, pool, unseen, held)
		}
		chance *= 1 - short*t.holdsTrump(s)
	}
	return chance
}
```

For round 1 this is the present `unruffed`: `holdsAtMost(0, …)` equals
`holdsNone(…)`, which `voidChance` uses.

`worth.go`, the loop over a suit's cards:

```go
		side := hasTrump && !isTrump
		safe := func(round int) float64 {
			if !side {
				return 1
			}
			return t.unruffed(suit, round)
		}
		above := 0.0 // the worth of the card held just above this one, before trumping
		for i := first + length - 1; i >= first; i-- {
			higher := t.unseenAbove(list[i])
			discount := set.LaterRoundDiscount
			if isTrump {
				discount = set.TrumpLaterDiscount
			}
			byRank, rankWorth := 0.0, 0.0
			for wait := 0; wait <= min(i-first, higher); wait++ {
				term := holds(wait, pool, higher, opponents) * math.Pow(discount, float64(wait))
				byRank += term
				rankWorth += term * safe(wait+1)
			}
			byLength, lengthWorth := 0.0, 0.0
			if rounds := first + length - 1 - i; rounds > 0 {
				byLength = above * t.allShorterThan(suit, rounds)
				if side {
					byLength *= set.SideLength
				}
				lengthWorth = byLength * safe(rounds+1)
			}
			above = max(byRank, byLength)
			worth[i] = max(rankWorth, lengthWorth)
			...
```

`scaled`:

```go
// scaled returns the chances multiplied by factor, none above 1. A certain
// winner stays certain: nothing the other seats bid or choose can beat it.
func scaled(chances []float64, factor float64) []float64 {
	out := make([]float64, len(chances))
	for i, chance := range chances {
		if chance >= 1 {
			out[i] = 1
			continue
		}
		out[i] = min(chance*factor, 1)
	}
	return out
}
```

The mean time of a decision rose in the scratch copy from about 70 µs to
about 103 µs, with the longest about 20 ms, because `unruffed` is now
worked out for each round. That is within the limit of 50 ms. Do not
optimise it in this unit unless criterion 11 still holds afterwards and the
code is no harder to read.

### For the track file

What the documents record, beside what `CLAUDE.md` asks of every unit.

- **What was built and what it is worth:** the tables of decisions 1 to 3,
  under "Why higher bids lose" or a new section beside it, with the
  statement of how they were measured from the head of "Decisions".
- **`DealWorth` in "What is built":** the line that says each chance is
  scaled by `FollowDiscount` for a seat that did not choose trump adds
  that a certain winner stays at 1.
- **"Measured" in "What is built":** the figures of criterion 13; bids
  made 55.8% and 56.0%; mean bid 1.66 and 1.65 against mean tricks 1.77;
  a mean decision about 103 µs. The table by hand size is read again from
  `just simulate bids`.
- **"Known simplifications":** replace the report's findings with those
  read from the new records. Expect, from the scratch copy on seed 1 with
  decision 1 alone, at hands of 10 to 13: the highest trump out given
  1.000 by every seat; the top card of a side suit of five or more still
  high (0.862 against 0.788 for the seat that chose, 0.718 against 0.624
  otherwise), since a top card wins on the first round and decision 1
  leaves the first round as it was; the second and third cards of a side
  suit now given too little at every length (seat that did not choose:
  second, 0.343 against 0.478, 0.355 against 0.415 and 0.266 against
  0.308 for holdings of one or two, three or four, and five or more;
  third, 0.080 against 0.222, 0.104 against 0.209 and 0.057 against
  0.136). Use the figures the finished build gives, not these.
- **The numbers, measured in the present player** (before this unit), on
  two seeds, in the three line-ups:

  | Candidate | Copies | Own table | Mixed |
  |---|---|---|---|
  | `SuitLedChance=0.18` | +1.12 ±0.80, +1.64 ±0.79 | +1.14 ±0.82, +1.33 ±0.80 | −1.31 ±0.71, −2.22 ±0.72 |
  | `BidPressure=0.8` | −0.60 ±0.36, −0.39 ±0.36 | −0.64 ±0.36, −0.61 ±0.37 | −2.00 ±0.37, −2.21 ±0.36 |

  `SuitLedChance=0.18` gains against copies and in its own table and
  clearly loses in mixed, with the share of wins down 3.3% ±1.9% and
  3.1% ±1.9% there and 2.0% ±1.8% in own table on seed 1: not moved.
  `BidPressure=0.8` loses everywhere: not moved. Both are reproduced from
  `b57e8cd` with the fields on the command line. Neither was measured
  again on top of this unit.
- **`LaterRoundDiscount=0.8` on top of decision 1** loses: copies
  −4.01 ±0.60 and −3.70 ±0.62, own table −5.00 ±0.65 and −4.13 ±0.66.
  The report shows second and third side cards given too little after
  decision 1, and raising this number is the obvious answer to that; it
  is the wrong one. A player does better valuing those cards below how
  often they win, which is a point to raise: how often a card won is not
  what it is worth to a player that must hit its bid exactly.
- **Points for the next design session:** the top card of a long side
  suit is still given too much, and nothing in this unit explains it; the
  two findings on trumps (a low trump in a short holding, the
  third-highest trump for the seat that chose) are to be read again; the
  mixed line-up gains from decision 2 ten times what the other line-ups
  do, which says the random players leave certain winners unclaimed and
  says nothing about strength.

## Open questions

None.

## Tasks

- [ ] Change `unruffed`, `worth` and `scaled` as "Binding" states.
- [ ] Write the tests for criteria 1 to 7, and update `TestScaled` in
      `internal/ai/worth_test.go` for criterion 7 (its property draws
      chances up to 1, and must expect 1 for a chance of 1). These test
      unexported names, so they sit inside package `ai`, and
      `docs/testing.md` gives tests that must sit inside a package to the
      implementation session: write them in `knowledge_test.go` and
      `worth_test.go`.
- [ ] Give criterion 8 to the `test-engineer` subagent: it is on the
      exported `DealWorth`, beside the tests of
      `internal/ai/dealworth_test.go` (package `ai_test`).
- [ ] Plant faults one at a time and confirm the tests catch them.
- [ ] Run the two commands of criterion 11 and compare the checksums. If
      either differs, the code does not play as measured: find the
      difference before going on, and do not change the checksum.
- [ ] Update the pinned hash of `TestPinnedRecord` (criterion 12).
- [ ] Check criterion 13.
- [ ] Play the baseline of four copies again at the finished build, 2,400
      games on seeds 1 and 2, keep the records outside the checkout, and
      read the report from each:
      `just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner <record>`
      with the line-up `a=reckoner reckoner reckoner reckoner`.
- [ ] Update `docs/simulator.md`, `docs/setup/ai-players-stream.md` and
      the handover's status line ("For the track file").
- [ ] Request the code review; run the checks `CLAUDE.md` lists.

## Notes
