# Port v2's Strategic player as Strategist

## Goal

Add a third AI player, Strategist, that hosts can choose and the simulator
can seat. It is v2's player Strategic, ported by its behaviour: it values a
hand from a table of card values, aims to land its bid exactly, and plays
with no randomness. It gives Reckoner an opponent that is not a copy of
itself, and hosts a different player to play against.

This is the first of three ports (Tactician and Heuristic follow, one unit
each). Reckoner and the random player play exactly as before.

## Acceptance criteria

"The offered list" is `ai.Offered()`. Criteria 1 to 8 are tests. Criteria 9
to 12 are checks made by hand with the simulator, and their results are
reported.

1. The offered list is, in order: `reckoner` ("Reckoner", strong only),
   `strategist` ("Strategist", strong only), `random` ("Random", strong,
   medium and weak). `ai.Personalities()` gives the same labels in the same
   order.
2. `ai.Offers("strategist", "strong")` is true. `"medium"`, `"weak"` and any
   other text as its difficulty are false.
3. `ai.Version("strategist")` is 1.3; Reckoner and Random are still at 1.0.
   `ai.Default()` is still Reckoner at strong.
4. A whole game with `strategist` at strong in all four seats finishes after
   26 rounds. Every move is one of the engine's legal actions and no turn
   reports a fault. Checked over `fixedSeeds` in `internal/ai/ai_test.go`:
   the tests of criteria 1 to 7 belong in `internal/ai`, in package
   `ai_test`, beside Reckoner's.
5. The same seed and the same four `strategist` seats give the same game,
   state for state.
6. A game that seats `reckoner`, `strategist` and `random` together finishes
   with no fault, over generated seeds.
7. Taking a `strategist` turn does not change the state it was given.
8. `toolkit.Winning(plays, trump)` returns the card that is winning a trick
   in progress, for one to four cards in the order played:
   - one card: that card;
   - for every completed trick of a game played by random picks from
     `engine.LegalActions`, the four cards in the order played give the card
     of the trick's `Winner`;
   - the tricks checked include some with a trump suit and some of a round
     with no trumps, and the test fails if either kind is missing;
   - the slice given is not changed.

   Its tests belong in `internal/ai/toolkit`, whose `gameStates` helper plays
   such a game.
9. **Reckoner and the random player play as before.** `TestPinnedRecord`
   passes with its hash unchanged. Four runs of 240 games, each played by a
   simulator built before the first edit and by one built after the last,
   have identical game lines (every line after the header):
   `reckoner reckoner reckoner reckoner`,
   `a=reckoner reckoner random random`,
   `a=reckoner random random random` and `random random random random`, all
   with `-seed 1`.
10. **Strategist plays as v2's player did, with decision 11's correction.**
    Over 4,800 games of `strategist strategist strategist strategist` with
    `-seed 1`, the figures fall within these ranges. The v2 figures are under "Reference figures".

    | Figure | Range |
    |---|---|
    | Mean score | 151.9 to 153.3 |
    | Bids made | 40.5% to 41.6% |
    | Mean bid | 1.79 to 1.82 |
    | Mean bid, each row by hand size and chooser | within 0.05 of v2's |
    | Mean tricks, each row by hand size and chooser | within 0.10 of v2's |

    A figure outside its range means that the port differs from the rules
    below: find the difference. Do not adjust a number of the player to
    reach the range.
11. In the run of criterion 10, no round is played with no trumps
    (`simulate bids -by trump`). v2's player never chose it in 249,600
    rounds.
12. In a run of its own, `-workers 1 -games 240 -seed 1` with `strategist` in
    all four seats, the longest decision is under 50 ms. The run of criterion
    10 does not count: games played at once inflate the times.

How Strategist chooses is not tested: `docs/testing.md` rules such tests
out. Criteria 10 and 11 judge it with the simulator.

## Decisions

1. **The port is faithful, but for decisions 3 and 11.** Every other formula
   and number under "How Strategist plays" is v2's, weaknesses included: for
   one, once it has its bid it keeps high cards and plays low ones. Reason:
   it is wanted as a different opponent, and only a player so close can be
   checked against v2's figures. v2's fault in the dealer's bid of 0 (see
   "Reference figures") is not carried over: it was in v2's rules and not in
   the player, this project's engine has the rule right, and Strategist
   chooses among the bids the engine allows. Any further improvement is a
   later unit, measured and with a raised version. Rejected: correcting the
   other known weaknesses during the port, which would leave nothing to
   check against.
2. **Code in v2 that can change no choice is left out**, and nothing is
   written in its place:
   - the second way of choosing trump (a suit score and a test for
     preferring no trumps), reached only if no trump was valued;
   - the factor on a trump's value from the sum of the bids, which
     multiplies every option alike (it could only move the edge of the 0.001
     within which two options count as equal, which is accepted);
   - the smaller penalties for winning a trick when it wants none yet still
     needs some, which cannot happen.
3. **It uses the shared facts, so the cards of the trick in progress count
   as seen.** v2 looked only at completed tricks: a king lying on the table
   was still counted as out against the ace about to be played, and a seat
   that had just failed to follow was not yet known void. These are facts,
   not judgement, and the project keeps one copy of the facts for every
   player. Measured in v2's simulator, two seats against two, 9,600 games
   for each pair of seats: the variant that counts them scored −0.38 ±0.51
   in one pair of seats and +0.94 ±0.50 in the other. The mean of the two,
   which cancels the advantage of the seats, is +0.28 ±0.36: no clear
   difference.
   Rejected: a second way of reading the tricks in Strategist's package, to
   match v2 exactly.
4. **`toolkit.Winning` is added, and Reckoner uses it.** Which card is
   winning the trick is a fact that judges nothing, and Strategist is the
   second player to need it. Reckoner's own loop in `winsTrick` is replaced.
   Nothing else moves to the toolkit: the count of tens and higher cards out
   is Strategist's own choice of what to count.
5. **The history is read from the tricks each seat won.** v2 did not store
   tricks and worked them out from the score. The engine's view has them.
   The bid then drops out of v2's formula, so the rule below is shorter. It
   gives the same number, except where v2 misread a score: a bid missed by
   exactly 10 tricks looked to it like a bid made.
6. **It is offered at strong only**, as Reckoner is. No weaker level is
   built, and a seat labelled weak would play at full strength. Rejected:
   all three levels, as the random player has.
7. **It comes second in the list, after Reckoner and before Random.**
   Reckoner stays the default and the player that takes over a leaver's
   seat.
8. **It is named Strategist, with the label `strategist`, in every
   language.** As for Reckoner, the name is not translated: no message is
   added to the page's message files. The name Strategic was rejected
   because it describes how the player plays.
9. **It starts at version 1.3**, the version v2's Strategic had reached
   (1.3.0), because it arrives already improved over several iterations.
   Rejected: 1.0, as Reckoner and Random had, which would present it as a
   first attempt.
10. **It has no settings struct**, and the simulator takes no settings for
    it. Reckoner has one because its numbers are still being tuned. These
    are v2's and are not. Its numbers are constants and small tables with
    names, in its own package.
11. **No card is worth more than one that ranks above it.** v2 raises the
    value of low cards in small rounds, and so far that a ten or a jack
    passed the queen in rounds of up to five cards, and the ace in a round of
    two. The raised values of seven to jack are limited to the queen's, 0.55.
    Measured against the uncorrected player, two seats against two, 9,600
    games on each of two seeds: 152.39 against 150.84, and 152.26 against
    150.64. Four copies score about 2 points a seat more than four of the
    uncorrected player. Rejected: raising the queen to the jack's value with
    all of them limited to the king's, which gained only 0.66 and 0.42 in the
    same line-up.

None of these needs an ADR: the records on the layout of the players (39),
their versions (38) and how a personality is offered (40) already cover
them, and the rest is cheap to change.

## Affected

### Binding

**Interfaces**

- New package `internal/ai/strategist`, with one exported type,
  `strategist.Player`, whose zero value is ready to use, as
  `random.Player` is. It has the three methods of `ai.Player`. It ignores
  the generator it is given. It imports only what the `ai-players` rule in
  `.golangci.yml` allows; that rule needs no change.
- `internal/ai/toolkit` gains
  `func Winning(plays []engine.Card, trump engine.Trump) engine.Card`. The
  plays are in the order played, and there must be at least one. It asks
  `engine.Beats`.
- `internal/ai/player.go` gains one entry in `table`, between the two that
  exist. The label is written in the table: a constant is added only if code
  outside the package names it, and none does.

**What must not change:** how Reckoner and the random player play; the API
definitions; the schema; the page and its message files; the linter's rules.

**How Strategist plays**

This is the whole specification. Its source is
`apps/backend/src/ai/strategic.rs` in the old repository `nommie-v2` (cloned
beside the main checkout) at commit `01c1a97`; read it to settle a doubt,
and do not translate it line by line. Where the two differ, the decisions
above say so; any other difference is an error in this plan, to be raised.

Terms used throughout:

- `H` is the cards dealt to each seat this round (`HandSize`). `L` is the
  cards the seat holds now, which is also the tricks left, the one in
  progress included.
- Cards are ordered by suit (clubs, diamonds, hearts, spades), then by rank
  from two up. "First" and "last" below mean in this order. It is the order
  of `toolkit.Cards.List`.
- `clamp(x, a, b)` limits x to the range a to b.
- **Plain value** of a card: ace 1.0, king 0.85, queen 0.55, jack 0.35, ten
  0.25, others 0.
- **Scaled value** of a card: with `s = min(13/H, 6.5) - 1`, ace 1.0, king
  0.85, queen 0.55, jack `0.35 + 0.15s`, ten `0.25 + 0.2s`, nine `0.15s`,
  eight `0.1s`, seven `0.05s`, lower 0; those of jack to seven are limited to
  0.55 (decision 11, not v2's). `H` is the dealt size, also during play.
- **Highs out** in a suit: how many of its ten, jack, queen, king and ace
  are unseen (`toolkit.Table.Unseen`). `u` is that number divided by 5.

*Bidding.* Steps 1 to 7 build an estimate of tricks, `est`, each from the
result of the one before.

1. The hand. `avg = H/4`. `longest` and `second` are the lengths of its two
   longest suits.
   - `shapeScale = max(H/13, 0.3)`; `shortScale = max(H/13, 0.4)`.
   - `est` = (sum of scaled values) × `(0.8 + 0.15·min(13/H, 2.5))`
     + `max(longest - avg, 0)·0.35·shapeScale`
     + `0.3·shortScale` for each suit held not at all
     + `0.18·shortScale` for each suit of one card.
   - If `longest >= 1.5·avg` and `second >= 1.2·avg`, add
     `max(second - avg, 0)·0.15·shapeScale`.
   - If `H >= 6` and `est/H > 0.5`, multiply `est` by
     `1 - 0.25·(est/H - 0.5)`.
   - `est = clamp(est, 0, H)`.
2. Bids already made, if any. `d` = their mean less `H/4`.
   `a = d·0.08·min(13/H, 3)`, and if `|d| > 1`, `a` is multiplied by
   `1 + 0.2·(|d| - 1)`. `est` is multiplied by `1 - clamp(a, -0.15, 0.15)`.
3. If the seat is left of the dealer, and so leads the first trick, add
   `0.1 · min(13/H, 3) · min(m/0.5, 2)`, where `m` is the sum of scaled
   values divided by `H`.
4. The bidding so far.
   - The last bidder (three bids made): `r = max(H - sum of bids, 0)`. If `r`
     is more than `H/2` in whole-number division, add 0.2. Otherwise, if `r`
     is above 0, add `0.1·r/H`.
   - Any other: if `est > highest bid so far + 0.3` (the highest is 0 when no
     bid is made), let `q = est/H` and add `min(0.8, 0.5 + 0.4·(q - 0.5))`
     when `q > 0.5`, or `0.5·q` when not.
5. The history, only when at least 8 rounds are completed. For each
   opponent, take the 8 latest rounds and leave out those in which it won no
   trick although it bid more than 0. If fewer than 3 remain, the opponent is
   ignored. Otherwise `w` is the weighted mean of the tricks it won, where of
   `n` rounds kept the latest weighs `n` and the oldest 1, and its
   adjustment is `-0.6·(w - H/4)`, `H` being this round's hand size whatever
   the past rounds' were. Add the mean of the opponents' adjustments, clamped
   to -1 and 1, or nothing if every opponent was ignored.
6. Subtract `c·(0.5 + 0.5·min(13/H, 2))`, where `c` is 0.8 if `est < 2`, 0.7
   if `est < 3.5`, 0.5 if `est < 5`, and 0.3 otherwise.
7. `est = clamp(est, 0, H)`.

The bid is the allowed bid nearest to `est`, the lower of two equally near.
An option with a reason set is not allowed.

*Tricks to expect from a hand.* Choosing trump and playing both use this
estimate, for a hand, a trump choice, the facts known and the tricks left. It
is the sum of four parts.

- **High cards.** For every suit, the trump suit included, the three highest
  cards held. Each gives its scaled value times a discount: ace
  `1 - 0.1u`, king `1 - 0.3u`, queen `1 - 0.5u`, any other `1 - 0.6u`, `u`
  being that of its suit.
- **Trumps**, with a trump suit only. `hi` is how many trumps of ten or
  higher it holds, `lo` the rest, `n` both. With `n = 0` the part is 0.
  Winners: `hi + 0.7·lo` if `n >= 5` and `hi >= 3`; else `hi + 0.6·lo` if
  `n >= 4` and `hi >= 2`; else `hi + 0.5·lo` if `hi >= 2`; else
  `0.9·hi + 0.4·lo`. The part is
  `(winners + 0.2·lo) · min(13/H, 2.5)`.
- **Short suits**, with a trump suit and at least 2 trumps held: 0.55 for
  each other suit held not at all and 0.25 for each of one card, the sum
  times `clamp(n/H, 0.2, 1)`.
- **Length.**
  - With no trumps: for every suit, `0.55·max(cards - 3, 0)`, plus 0.15 for
    each ace, king and queen held, however short the suit.
  - With a trump suit: for every other suit, `max(cards - 3, 0)·f`. `f` is 0
    if any seat has shown out of the suit. Otherwise it is 0.55 with 5 or
    more trumps held, 0.45 with 4, 0.35 with 3 and 0.2 with fewer, plus 0.2
    if at most 4 tricks are left, or 0.1 if at most 6, and is limited to 0.8.

*Choosing trump.* Work out the estimate for each choice offered, in the order
the view lists them (clubs to spades, then no trumps), from the facts at the
deal, with `H` tricks left. Go through them keeping a best value and a list: a
choice with a higher value than the best becomes the best and empties the
list to itself; one not higher but within 0.001 of the best joins the list.
With several left, take the one at position
`(round number + seat) mod length of the list`, the round counted from 1, the
seat and the list from 0.

*Playing a card.* `need = max(bid - tricks won, 0)`.

The last tricks: `L <= 4` when `H >= 10`, `L <= 3` otherwise. In these:

- If `need` is 0: when following, the first playable card that would not be
  winning the trick, or the first playable card if all would. When leading,
  the first playable card.
- If `need >= L`: when following, the first playable card that would be
  winning, or the first playable card if none would. When leading, the
  highest trump held, or the last playable card if it holds none.
- Otherwise it plays as in any earlier trick.

In any other case each playable card gets a score, and the highest is played,
the first of equals. `E` is the estimate above for the cards held now,
the card being scored included. `left` is the number of seats still to play
after this one.

1. How surely the card wins:
   - Leading: *likely* for a trump ace, king or queen and for the ace of
     any suit; *fragile* for any other card.
   - Following: *no* if it does not beat the card winning now; *sure* if it
     does and `left` is 0. Otherwise `v = b - 0.5·u - 0.08·left`, where `b` is
     by the card's rank, whatever its suit (ace 1.0, king 0.85, queen 0.65,
     jack 0.5, ten 0.4, others 0.25) and `u` is that of the suit led:
     *likely* if `v >= 0.75`, *fragile* if not.
2. If `need` is 0, start from 0 and subtract:
   - 8 for sure, 5 for likely, 2.5 for fragile, 0 for no;
   - twice the risk of winning by accident: 0.8 for a trump; otherwise, when
     leading, ace 0.9, king 0.75, queen 0.55, jack 0.4, ten 0.3, others
     0.15; when following with another suit, 0.05; when following suit, ace
     0.85, king 0.7, queen 0.5, jack 0.35, ten 0.25, others 0.1;
   - plain value × 0.8 if `E > 2`, or × 0.4 if not and `E > 1`. If neither
     holds and `E > 0.75`, **add** plain value × 0.15;
   - plain value × 0.2, and 0.1 more for a trump;
   - when leading, 0.1 for each opponent that has shown out of the card's
     suit.
3. If `need` is above 0:
   - `reward` is 3 for sure, 2.4 for likely, 1.2 for fragile, 0 for no.
     `pressure` is 2 if `need >= L`, otherwise `clamp(1.5·need/L, -0.2, 1.5)`.
     The score starts at `reward·t + 0.35·pressure·reward`, where `t` is 0.6
     for a fragile card with `left > 0` and 1 otherwise;
   - with `gap = need - E`: if `gap > 1.5` add plain value, and 1.5 for a
     trump; else if `gap > 0.5` add plain value × 0.5, and 0.75 for a trump;
     else if `gap > 0.25` add plain value × 0.25, and 0.45 for a trump;
   - if `need <= 2` and `E >= need`, subtract plain value × 0.2, and 0.1 more
     for a trump;
   - when leading, for each opponent that has shown out of the card's suit
     subtract 0.15 if `need > 2` and 0.35 if not.

**Reference figures**

v2's Strategic in all four seats, 9,600 games, in v2's simulator at
`01c1a97` with perfect memory and one fault of its rules corrected: where the
first three bids already came to more than the hand size, v2 refused the
dealer a bid of 0, which `docs/game-rules.md` allows. With the fault left in,
v2's player scores over a point less and bids more in small rounds, so
figures from an uncorrected v2 are not comparable. "Original" is the player
as it was; "as ported" has the differences of decisions 3 and 11, made in a
copy of v2's code, and is what the port is checked against.

| | Original | As ported |
|---|---|---|
| Mean score | 150.35 ±0.23 | 152.52 ±0.23 |
| Bids made | 40.14% | 40.97% |
| Mean bid | 1.835 | 1.804 |
| Mean tricks | 1.769 | 1.769 |

As ported, by hand size, for the seat that chose trump and for the others:

| Hand size | Chooser: mean bid | Chooser: mean tricks | Others: mean bid | Others: mean tricks |
|---|---|---|---|---|
| 2 | 1.22 | 1.28 | 0.32 | 0.24 |
| 3 | 1.75 | 1.88 | 0.39 | 0.37 |
| 4 | 2.21 | 2.40 | 0.54 | 0.53 |
| 5 | 2.72 | 2.85 | 0.74 | 0.72 |
| 6 | 3.19 | 3.25 | 1.12 | 0.92 |
| 7 | 3.43 | 3.70 | 1.32 | 1.10 |
| 8 | 3.70 | 4.13 | 1.57 | 1.29 |
| 9 | 3.98 | 4.54 | 1.78 | 1.49 |
| 10 | 4.23 | 4.94 | 2.00 | 1.69 |
| 11 | 4.42 | 5.33 | 2.19 | 1.89 |
| 12 | 4.69 | 5.72 | 2.42 | 2.09 |
| 13 | 4.95 | 6.13 | 2.66 | 2.29 |

The rules above were also tried as throwaway code on this project's engine,
not kept. The run of criterion 10 gave a mean score of 152.73, 41.1% of bids
made, a mean bid of 1.80 and no round without a trump suit, and every row was
in range. A correct port should come out at or very near these figures on the
same seed.

### Suggested shape

- `internal/ai/strategist/player.go`: the package comment, `Player` and its
  three methods. The package comment says what the player is and that its
  numbers are judgements kept as they are so that it stays the player it is.
  It mentions neither v2 nor a port.
- `internal/ai/strategist/values.go`: plain and scaled values, and the
  estimate of tricks with its four parts.
- `internal/ai/strategist/bid.go`: the steps of the bid, one function each.
- `internal/ai/strategist/play.go`: the last tricks, and the score of a card.
- Arithmetic in `float64`. v2 used 32 bits; the difference can matter only
  in a near tie.
- The facts come from `toolkit.AtDeal` when choosing trump and
  `toolkit.InPlay` when playing. The highs of a suit are
  `toolkit.HigherCards` of its nine, intersected with `Unseen`. `InPlay`
  records the seat's own voids too. That is harmless for length, since it
  holds none of such a suit; for a lead, count opponents only.
- "Would be winning" is `engine.Beats(c, toolkit.Winning(view.Plays, trump),
  trump)`.
- `view.Playable`, `view.Choices` and `view.Options` are never empty for the
  seat to act, so no fallback is written; the framework handles a fault.
- In `table`, the comment on Reckoner's `levels` gives the reason for strong
  only. Strategist's entry needs the same reason in a few words.

Two tests list the personalities and fail until they are changed:
`TestOfferedListsTheOfferedPersonalitiesInOrder` in
`internal/ai/offered_test.go` and `TestPersonalitiesOrder` in
`internal/ai/reckoner_label_test.go`. `TestOffersByPersonality`, in the
latter file, still passes; rows for `strategist` are added to it to cover
criterion 2. `TestEveryPersonalityIsAtVersionOnePointZero` in
`internal/ai/version_test.go` also fails, and becomes a test of the versions
in criterion 3 under a name that fits. The tests
that go through `ai.Personalities()`, in `internal/simulator/kinds_test.go`
and `internal/api/aipersonality_integration_test.go`, cover the new player
unchanged.

Documents:

- `docs/architecture.md`, the map of packages: a row for `ai/strategist`.
- `docs/api.md`, "AI players offered": today's list.
- `docs/simulator.md`, "Running it": the labels named in brackets.
- `docs/rewrite/decisions.md`: D-01's point on AI difficulty says that only
  Reckoner is offered at strong only; it becomes Reckoner and Strategist. In
  D-01 and D-30, the player ported from v2's Strategic is named as
  Strategist.
- `docs/rewrite/open-items.md`, O-30: record under "Decided" that v2's
  Strategic is called Strategist. The item stays open for the other two and
  for the names of seats.
- `docs/setup/ai-players-stream.md`: "What is built" (the package, the
  toolkit's `Winning`, the menu of three), "Porting three v2 players" (the
  measurements of this unit, decisions 3 and 11 with their figures, and that the
  figures there from v2's simulator were played with the fault in v2's rules
  named under "Reference figures", which must be corrected in a copy of v2
  before the next two ports are checked against it), "Versions shown to
  players" (it says that every personality starts at 1.0: Strategist starts
  at the version it had in v2), "What is
  left" (Strategic done, Tactician next; the note on `winsTrick` done) and
  "Points for the next design session" (remove what is settled).
- `docs/setup/handover-to-claude-code.md`: the AI track's status line and
  the order of work.

## Open questions

None.

## Tasks

- [ ] Before any edit, build the simulator
      (`go build -o <folder outside the checkout>/sim-before ./cmd/simulator`)
      and play the four runs of criterion 9, keeping the records outside the
      checkout.
- [ ] Add `toolkit.Winning` and use it in Reckoner's `winsTrick`.
- [ ] Write `internal/ai/strategist` and its entry in the table.
- [ ] Have the test engineer write the tests of criteria 1 to 8, naming to it
      the four tests that change. Plant faults and confirm they are caught.
- [ ] Run `scripts/test backend` and `scripts/lint`.
- [ ] Build the simulator again and check criterion 9.
- [ ] Check criteria 10, 11 and 12, with the record outside the checkout:
      `just simulate -games 4800 -seed 1 -o <record> strategist strategist strategist strategist`,
      then `just simulate bids -by hand,chose <record>` and
      `just simulate bids -by trump <record>`; and, for criterion 12,
      `just simulate -workers 1 -games 240 -seed 1 strategist strategist strategist strategist`.
- [ ] Measure Strategist against Reckoner, 2,400 games of each line-up on
      seeds 1 and 2, reading only each run's report:
      `reckoner strategist strategist strategist`,
      `strategist reckoner reckoner reckoner`,
      `reckoner reckoner strategist strategist` and
      `reckoner strategist random random`. Record each player's mean score
      and share of wins in the stream's document. No result is required:
      the player is offered however strong it proves. The throwaway code
      scored about 154.5 in one seat against three Reckoners at about 194,
      and won 2.4% of the games.
- [ ] Update the documents listed above.
- [ ] Request the `code-reviewer`, then run `scripts/generate --check` and
      `scripts/vuln`.

## Notes
