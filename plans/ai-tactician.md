# Port v2's Tactician

## Goal

Add a fourth AI player, Tactician, that hosts can choose and the simulator
can seat. It is v2's player of the same name, ported by its behaviour: it
bids boldly when its hand could top the bidding and modestly when not, and
in play it either tries to win a trick or tries to lose it, waiting when it
needs few of the tricks left. It gives Reckoner a second opponent that is
not a copy of itself, and hosts another player to play against.

This is the second of three ports: Strategist is done and Heuristic follows
in a unit of its own. Reckoner, Strategist and the random player play
exactly as before.

## Acceptance criteria

"The offered list" is `ai.Offered()`. Criteria 1 to 8 are tests. Criteria 9
to 11 are checks made by hand with the simulator, and their results are
reported.

1. The offered list is, in order: `reckoner` ("Reckoner", strong only),
   `strategist` ("Strategist", strong only), `tactician` ("Tactician",
   strong only), `random` ("Random", strong, medium and weak).
   `ai.Personalities()` gives the same labels in the same order.
2. `ai.Offers("tactician", "strong")` is true. `"medium"`, `"weak"` and any
   other text as its difficulty are false.
3. `ai.Version("tactician")` is 1.4. Strategist is still at 1.3, Reckoner
   and Random at 1.0. `ai.Default()` is still Reckoner at strong.
4. A whole game with `tactician` at strong in all four seats finishes after
   26 rounds. Every move is one of the engine's legal actions and no turn
   reports a fault. Checked over `fixedSeeds` in `internal/ai/ai_test.go`:
   the tests of criteria 1 to 7 belong in `internal/ai`, in package
   `ai_test`, beside Strategist's.
5. The same seed and the same four `tactician` seats give the same game,
   state for state.
6. A game that seats `reckoner`, `strategist`, `tactician` and `random`,
   one each in any order, finishes with no fault, over generated seeds.
7. Taking a `tactician` turn does not change the state it was given.
8. Three facts in `internal/ai/toolkit`, tested in that package:
   - `Cards.CountIn(suit)` is how many cards of the suit the set holds. For
     any set, the four suits' counts add up to `Count()`, and each equals a
     count of the matching cards in `List()`.
   - `IsTrump(c, trump)` is true exactly when the trump is a suit and `c` is
     of it. It is false for every card under `engine.NoTrumps`.
   - `Table.OpponentsVoid(suit)` is how many seats other than `Me` have
     shown out of the suit. A void of `Me` is not counted. It is 0 for every
     suit at the deal.
9. **The other players play as before.** `TestPinnedRecord` passes with its
   hash unchanged, and each run below, with `-games 240 -seed 1`, has game
   lines (every line of the record after the header) with this SHA-256:

   | Line-up | SHA-256 of the game lines |
   |---|---|
   | `reckoner reckoner reckoner reckoner` | `b5e26504803eaea2b6dd90e8eb06653ad10abab14ee6055b1d1ae87beb3708c4` |
   | `strategist strategist strategist strategist` | `6c40d365a91a2917718874135b8e0aa222516558da8e8726db67bab78b3b4d46` |
   | `random random random random` | `a4504b8a91ab699a7601b815654cbf601f84e65ad6d7a222d3de52884fdaed4a` |
   | `a=reckoner reckoner strategist random` | `d7ad82981662bdb143b247272e8a6fc338c18e9b71adbe5caa5d07bc45e41e5d` |

   They were taken from `main` at `9a21382`. If `main` has since changed a
   player, take them again from the code as it was before the first edit.
10. **Tactician plays exactly as v2's player does.** The game lines of these
    runs have these hashes:

    | Run | SHA-256 of the game lines |
    |---|---|
    | `-games 4800 -seed 1`, `tactician` in all four seats | `0e0e32797e929ad5378141b3649ab079c14e5b98a1755c054e40333913439cfb` |
    | `-games 240 -seed 1`, `reckoner strategist tactician random` | `cd3322606fe93ac1043cae7052fd0f9e6d99e140ef4929dce6cd629f92d6d0c6` |

    They come from throwaway code that made the same choice as v2's player
    in every one of 1,300,000 decisions on bids and trumps and 7,360,000
    cards played ("Reference figures"). A different hash means that the port
    differs from the rules below: find the difference. "Reference figures"
    shows where to look. Do not adjust a number of the player. The hashes
    hold for Go 1.27.5 on amd64; the second also depends on the other three
    players, as criterion 9 does.
11. In a run of its own, `-workers 1 -games 240 -seed 1` with `tactician` in
    all four seats, the longest decision is under 50 ms. The throwaway code
    took 0.6 ms.

How Tactician chooses is not tested: `docs/testing.md` rules such tests out.
Criterion 10 judges it with the simulator, and its hashes are not pinned in
a test.

## Decisions

1. **The port is exact.** Every rule and number under "How Tactician plays"
   is v2's, weaknesses included. Reason: it is wanted as a different
   opponent, and an exact port can be proved. Three corrections were tried
   on the throwaway code, two seats of the corrected player against two of
   the original, 9,600 games on each of seeds 1 and 2:

   | Correction | Score against the original |
   |---|---|
   | The chance that an opponent is out of a suit allows for cards never dealt | +0.43 ±0.52, +0.39 ±0.52 |
   | It discards its highest card when it wants no more tricks, where v2 keeps aces and kings | −3.43 ±0.51, −3.32 ±0.52 |
   | No raised estimate for hands of ten cards and more (0.95 in place of 1.05) | −3.75 ±0.51, −3.57 ±0.51 |

   The first shows no clear gain and the others lose. An improvement is a
   later unit, measured and with a raised version.
2. **The shared facts change nothing here.** Strategist differs from v2
   because the shared facts count the trick in progress. Tactician reads the
   cards gone and the suits shown out only when it leads, when no trick is
   in progress.
3. **It keeps v2's one use of chance.** When two allowed bids are equally
   near its target, it picks one at random. It happens in 4.5% of bids, and
   only when the target itself is not allowed. The draw comes from the
   generator the player is given, so games still replay. Rejected: always
   taking the lower, which would be a change of play to no purpose.
4. **Code in v2 that can change no choice is left out**, and nothing is
   written in its place: the rules for trumping inside the discard, which is
   reached only when it wants to lose; the check that no suit is too weak
   for no trumps, which the need for a jack or better in every suit already
   covers; and the four degrees of patience on the first lead, of which only
   one distinction is ever used.
5. **`CountIn`, `IsTrump` and `OpponentsVoid` move from Strategist's package
   to the toolkit.** They are facts that judge nothing, and Tactician is the
   second player to need them. Strategist's own `suitLength`, `isTrump` and
   `opponentsVoid` are deleted and it calls the shared ones. Reckoner is not
   touched. The chance that an opponent is out of a suit stays in
   Tactician's package: it is a judgement.
6. **It is offered at strong only**, as Reckoner and Strategist are. No
   weaker level is built, and a seat labelled weak would play at full
   strength. Rejected: all three levels, as the random player has.
7. **It comes third in the list, after Strategist and before Random.**
   Reckoner stays the default and the player that takes over a leaver's
   seat.
8. **It is named Tactician, with the label `tactician`, in every language.**
   The name is a role, like Reckoner and Strategist, and tells an opponent
   no more about how it plays than Strategist does. It is not translated: no
   message is added to the page's message files. Rejected: a new name with
   no link to v2, such as Marshal or Navigator.
9. **It starts at version 1.4**, the version v2's Tactician had reached
   (1.4.0). `docs/setup/ai-players-stream.md` has the rule: a ported player
   starts where v2 left it.
10. **It has no settings struct**, and the simulator takes no settings for
    it. Its numbers are constants and small tables with names, in its own
    package, as Strategist's are.

None of these needs an ADR: the records on the layout of the players (39),
their versions (38) and how a personality is offered (40) already cover
them, and the rest is cheap to change.

## Affected

### Binding

**Interfaces**

- New package `internal/ai/tactician`, with one exported type,
  `tactician.Player`, whose zero value is ready to use. It has the three
  methods of `ai.Player`. It imports only what the `ai-players` rule in
  `.golangci.yml` allows; that rule needs no change.
- `internal/ai/toolkit` gains
  `func (s Cards) CountIn(suit engine.Suit) int`,
  `func IsTrump(c engine.Card, trump engine.Trump) bool` and
  `func (t Table) OpponentsVoid(suit engine.Suit) int`.
- `internal/ai/player.go` gains one entry in `table`, between Strategist's
  and Random's. The label is written in the table, with no constant, as
  Strategist's is.

**What must not change:** how Reckoner, Strategist and the random player
play; the API definitions; the schema; the page and its message files; the
linter's rules.

**How Tactician plays**

This is the whole specification. Its source is
`apps/backend/src/ai/tactician.rs` in the old repository `nommie-v2` (cloned
beside the main checkout) at commit `01c1a97`; read it to settle a doubt,
and do not translate it line by line. Where the two differ, the decisions
above say so; any other difference is an error in this plan, to be raised.

Terms used throughout:

- `H` is the cards dealt to each seat this round (`HandSize`). `left` is the
  cards the seat holds now, which is also the tricks left, the one in
  progress included.
- Cards are ordered by suit (clubs, diamonds, hearts, spades), then by rank
  from two up, the order of `toolkit.Cards.List`. "First" means in this
  order, and whenever scores are compared the first of the highest wins,
  unless a rule says otherwise.
- `n` is how many cards of a card's suit the seat holds now, that card
  included.
- `pips` of a card: two is 0, three is 1, and so on to ace, 12.
- A *side* suit or card is any that is not trump. With no trumps, all are.
- "Rounded" is to the nearest whole number, halves up (`math.Round`).

*Valuing a hand for a bid.* The value under a trump suit, or under none:

1. For each suit held, add its honours: ace 0.95, king 0.55, queen 0.30,
   jack 0.15, ten 0.08.
2. For each suit of 4 cards or more, add `(cards - 3)·0.25`, or
   `(cards - 3)·0.5` if it is the trump suit.
3. With a trump suit, add 0.15 for each trump held. If at least 2 trumps are
   held, add 0.5 for each suit held not at all and 0.25 for each suit of one
   card.
4. Multiply the total by 0.85 if `H <= 5`, by 0.95 if `H` is 6 to 9, and by
   1.05 if `H >= 10`.

*Bidding.*

1. `chooser` is the highest of the values under each of the four trump
   suits. `other` is 0.75 times the value under no trump suit.
2. `high` is the highest bid made so far, 0 if none.
3. If `chooser` rounded is above `high`, and `chooser >= 2`, the estimate is
   `chooser + 0.8`. Otherwise it is `w·chooser + (1 - w)·other`, where `w` is
   0.45, 0.35, 0.30 or 0.25 for the first, second, third or last to bid.
4. The target is the estimate rounded. It may be above `H`.
5. The bid is the allowed bid nearest to the target. With two equally near,
   take the one at position `rng.IntN(2)`, the lower bid being at 0. The
   generator is asked for nothing in any other case. An option with a reason
   set is not allowed.

*Choosing trump.* Each suit scores 2 for each card held, plus ace 3, king
2.5, queen 1.5, jack 1, ten 0.5 and any lower card 0.1. The best suit is the
highest, **the last of equals**. If the best scores under 8 and the hand has
a jack or better in all four suits, the choice is no trumps. Otherwise it is
the best suit.

*Whether to win.* Decided anew for each card. `need` is the bid less the
tricks won, 0 if that is negative. It wants to win when `need` is above 0
and either `need >= left - 1` or `need/left > 0.3`. Otherwise it wants to
lose. When it wants to win, its `urgency` is 1 if `need >= left`, 0.9 if
`need` is `left - 1`, and `need/left` if not.

*The chance that an opponent is out of a suit*, `out`, used for leads after
the first trick:

- If `k` opponents have shown out of it and `k > 0`: `0.9k`. It can pass 1.
- Otherwise let `r` be the cards of the suit not seen
  (`toolkit.Table.UnseenIn`), `H` the dealt size. The first that applies:
  `r = 0` gives 0.9; `r >= 3H` gives 0; `r <= 3` gives `0.5 + 0.15·(3 - r)`;
  anything else gives `0.4·(1 - r/(3H))`.

*Leading the first trick, wanting to win.* The highest score. `patient` is
true when the bid divided by `H` is at most 0.4. `v` is by how many of the
suit the seat does not hold, `13 - n`: 0.05 for 9 or more, 0.15 for 6 to 8,
0.35 for 3 to 5, 0.6 for fewer.

- A trump: 3 if `n >= 5` and it is a queen or higher; else 4 if it is the
  ace and `n >= 4`; else -4 if `patient`; else -1.
- A side card, less `3v` if it is a jack or higher and `v` if not:
  - ace: -2 if `patient`; else 4 if `v < 0.2`; else 1;
  - king: 3 if the ace of the suit is held; else -1 if `patient`; else 1;
  - queen or jack: 2 if `n >= 3`, else 0.5;
  - lower: 4 if `n >= 4`, and 1.5 more if it is a five or lower; 2 if
    `n = 3`; else 1.
- Any card: if `urgency > 0.85`, add `0.25·pips`.

*Leading a later trick, wanting to win.*

1. If `urgency > 0.7`: the first side ace whose suit has `out < 0.3`; failing
   that, the ace of trumps if it is held with `n >= 4`.
2. Otherwise the highest score. Start from 12 less 2 for each card not seen
   that ranks above it in its suit (`toolkit.Table.UnseenAbove`).
   - A side card: subtract `6·out`.
   - A trump: add 3 if `n >= 4`; else subtract 2 if `urgency < 0.6`.
   - A king or ace of any suit with `n >= 4`: add 1.5.

*Leading any trick, wanting to lose.* The highest score. Start from `-pips`.

- Add 4 if `n = 1`, 2 if `n = 2`.
- Add 2.5 if `n >= 3` and it is a five or lower.
- A trump: subtract 15.
- A side card: on the first trick, add 1 if `13 - n >= 9`. On a later trick,
  subtract 2 if `out > 0.5`.

*Following, wanting to win.* The *winners* are the playable cards that beat
the card winning now, trumps included.

- With no winner, play the *lowest* card: the lowest rank among the side
  cards, or among the trumps if every playable card is one; the first of
  equal ranks.
- Otherwise put the winners in order, side cards before trumps and each from
  the lowest rank. Play the first; but if the seat is not last to play and
  `urgency > 0.8`, play the one at position `(number of winners)/3` in
  whole-number division, counted from 0.

*Following, wanting to lose.*

- Holding the suit led: the highest playable card that does not beat the
  card winning now; or the lowest playable card if all of them do. Seats
  still to play are not considered.
- Not holding it, with a side card: the side card with the highest score.
  Start from `-0.3·pips`, add 5 if `n = 1` or 3 if `n = 2`, and subtract 8
  for a king or an ace.
- Not holding it, with trumps only: the lowest trump.

**Reference figures**

v2's Tactician in all four seats, 9,600 games, in v2's simulator at
`01c1a97` with perfect memory and one fault of its rules corrected: where the
first three bids already came to more than the hand size, v2 refused the
dealer a bid of 0, which `docs/game-rules.md` allows. The player itself was
not changed. "Throwaway" is the rules above on this project's engine, the
first run of criterion 10.

| | v2 | Throwaway |
|---|---|---|
| Mean score | 152.48 ±0.23 | 152.32 |
| Bids made | 40.95% | 40.9% |
| Mean bid | 1.857 | 1.86 |
| Mean tricks | 1.769 | 1.77 |

The throwaway code by hand size, for the seat that chose trump and for the
others, as `simulate bids -by hand,chose` prints it:

| Hand size | Chooser: made | Chooser: mean bid | Chooser: mean tricks | Others: made | Others: mean bid | Others: mean tricks |
|---|---|---|---|---|---|---|
| 2 | 54.7% | 1.08 | 1.36 | 64.9% | 0.27 | 0.21 |
| 3 | 35.6% | 2.10 | 1.87 | 56.0% | 0.49 | 0.38 |
| 4 | 35.5% | 2.51 | 2.44 | 49.2% | 0.66 | 0.52 |
| 5 | 37.8% | 2.76 | 2.98 | 44.8% | 0.81 | 0.67 |
| 6 | 39.2% | 3.37 | 3.50 | 41.1% | 1.00 | 0.83 |
| 7 | 37.4% | 3.61 | 4.06 | 40.4% | 1.11 | 0.98 |
| 8 | 33.6% | 3.86 | 4.55 | 39.8% | 1.27 | 1.15 |
| 9 | 27.7% | 4.15 | 5.00 | 37.5% | 1.46 | 1.33 |
| 10 | 32.6% | 4.91 | 5.49 | 31.6% | 1.91 | 1.50 |
| 11 | 30.1% | 5.26 | 5.92 | 29.4% | 2.17 | 1.69 |
| 12 | 28.5% | 5.66 | 6.37 | 26.8% | 2.48 | 1.88 |
| 13 | 27.9% | 6.10 | 6.79 | 24.0% | 2.80 | 2.07 |

In that run 554 of the 124,800 rounds had no trumps, all of 4 to 10 cards
(`simulate bids -by trump` shows them as 2,216 bids, four to a round).

The comparison with v2 was made move by move. A copy of v2 logged the deals,
bids, trumps and cards of 10,000 games; the throwaway code was given the same
position at each decision. It allowed the bid v2 made in 1,040,000 of
1,040,000 bids, either of the two counting in a tie, and made the same choice
in all 260,000 trumps and all 7,360,000 cards.

### Suggested shape

- `internal/ai/tactician/player.go`: the package comment, `Player` and its
  three methods. The package comment says what the player is and that its
  numbers are judgements kept as they are so that it stays the player it is.
  It mentions neither v2 nor a port.
- `internal/ai/tactician/bid.go`: the value of a hand and the bid.
- `internal/ai/tactician/trump.go`: the choice of trump.
- `internal/ai/tactician/lead.go` and `follow.go`: the play, with whether to
  win beside the method that calls them.
- Arithmetic in `float64`, as v2's. Adding the parts of a hand's value in
  another order was tried and changed no game.
- A small helper that returns the first card with the highest score serves
  the three scored leads and the discard.
- The facts come from `toolkit.InPlay`, and the card winning now from
  `toolkit.Winning`. "Beats" is `engine.Beats`.
- `view.Playable`, `view.Choices` and `view.Options` are never empty for the
  seat to act, so no fallback is written; the framework handles a fault.
- In the toolkit, `CountIn` and `IsTrump` go in `cards.go` and
  `OpponentsVoid` in `table.go`. Strategist's `anyVoid` and its list `suits`
  stay where they are: no second player needs the first, and a loop from
  `engine.Clubs` to `engine.Spades` serves for the second.

Tests that list the personalities, which fail until they are changed:

- `TestOfferedListsTheOfferedPersonalitiesInOrder` in
  `internal/ai/offered_test.go`;
- `TestPersonalitiesOrder` in `internal/ai/reckoner_label_test.go`;
- `TestPersonalitiesAreAtTheirVersions` in `internal/ai/version_test.go`;
- the test in `internal/api/aipersonality_integration_test.go` that checks
  today's list by position, under the comment "As the plan states today's
  list".

`TestOffersByPersonality` in `reckoner_label_test.go` still passes; rows for
`tactician` are added to it for criterion 2.
`TestMixedSeatsOfEveryPersonalityFinish` in `internal/ai/strategist_test.go`
seats three kinds and a drawn fourth; it becomes the test of criterion 6.
The other tests that go through `ai.Personalities()` cover the new player
unchanged.

Documents:

- `docs/architecture.md`, the map of packages: a row for `ai/tactician`.
- `docs/api.md`, "AI players offered": today's list.
- `docs/simulator.md`, "Running it": the labels named in brackets.
- `docs/rewrite/decisions.md`, D-01's point on AI difficulty: Reckoner,
  Strategist and Tactician are offered at strong only.
- `docs/rewrite/open-items.md`, O-30: record under "Decided" that v2's
  Tactician keeps its name, not translated. The item stays open for
  Heuristic and for the names of seats.
- `docs/setup/ai-players-stream.md`:
  - "What is built": the package and the toolkit's three facts;
  - "Porting three v2 players": a section for Tactician, with the exact
    port, the three corrections tried and the measurements of this unit;
  - "Versions shown to players": Tactician starts at 1.4;
  - "What is left": Tactician done, Heuristic next;
  - "Points for the next design session": the name and the levels are
    settled for Tactician and open for Heuristic;
  - "Learned the hard way": a port is checked best move by move. A copy of
    v2, with the fault in its rules corrected, logs each deal, bid, trump
    and card; throwaway code of the port is given the same positions and
    must choose the same. That proves the rules, and a hash of the games it
    plays then checks the real port.
- `docs/setup/handover-to-claude-code.md`: the AI track's status line and
  the order of work.

## Open questions

None.

## Tasks

- [ ] Add `CountIn`, `IsTrump` and `OpponentsVoid` to the toolkit, and use
      them in Strategist in place of its own.
- [ ] Write `internal/ai/tactician` and its entry in the table.
- [ ] Have the test engineer write the tests of criteria 1 to 8, naming to it
      the tests that change. Plant faults and confirm they are caught.
- [ ] Run `scripts/test backend` and `scripts/lint`.
- [ ] Check criteria 9 and 10: `just simulate -games <n> -seed 1 -o <record>
      <line-up>`, the record outside the checkout, then
      `tail -n +2 <record> | sha256sum`.
- [ ] Check criterion 11.
- [ ] Measure Tactician, 2,400 games of each line-up on seeds 1 and 2,
      reading only each run's report:
      `reckoner tactician tactician tactician`,
      `tactician reckoner reckoner reckoner`,
      `reckoner reckoner tactician tactician`,
      `strategist strategist tactician tactician` and
      `reckoner strategist tactician random`. Record each player's mean score
      and share of wins in the stream's document. No result is required: the
      player is offered however strong it proves. The throwaway code scored
      151 to 153 in the first three line-ups, 44 to 46 points below
      Reckoner, and 1.8 to 2.8 below Strategist in the fourth.
- [ ] Update the documents listed above.
- [ ] Request the `code-reviewer`, then run `scripts/generate --check` and
      `scripts/vuln`.

## Notes
