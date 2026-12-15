# Port v2's Heuristic

## Goal

Add a fifth AI player, Heuristic, that hosts can choose and the simulator can
seat. It is v2's player of the same name, ported by its behaviour with one
correction. It is a simple player: it bids from the shape of its hand and not
its high cards, leads low from its longest suit, and follows by whether it
still needs tricks. It is far weaker than Tactician and far stronger than the
random player, so it gives hosts an opponent between the two.

This is the last of three ports: Strategist and Tactician are done. Reckoner,
Strategist, Tactician and the random player play exactly as before.

## Acceptance criteria

"The offered list" is `ai.Offered()`. Criteria 1 to 7 are tests. Criteria 8
to 10 are checks made by hand with the simulator, and their results are
reported.

1. The offered list is, in order: `reckoner` ("Reckoner", strong only),
   `strategist` ("Strategist", strong only), `tactician` ("Tactician",
   strong only), `heuristic` ("Heuristic", strong only), `random` ("Random",
   strong, medium and weak). `ai.Personalities()` gives the same labels in
   the same order.
2. `ai.Offers("heuristic", "strong")` is true. `"medium"`, `"weak"` and any
   other text as its difficulty are false.
3. `ai.Version("heuristic")` is 1.1. Strategist is still at 1.3, Tactician
   at 1.4, Reckoner and Random at 1.0. `ai.Default()` is still Reckoner at
   strong.
4. A whole game with `heuristic` at strong in all four seats finishes after
   26 rounds. Every move is one of the engine's legal actions and no turn
   reports a fault. Checked over `fixedSeeds` in `internal/ai/ai_test.go`:
   the tests of criteria 1 to 7 belong in `internal/ai`, in package
   `ai_test`, beside Tactician's.
5. The same seed and the same four `heuristic` seats give the same game,
   state for state.
6. A game that seats four different personalities, `heuristic` always one of
   them, in any order, finishes with no fault, over generated seeds, choices
   of the other three and orders.
7. Taking a `heuristic` turn does not change the state it was given.
8. **The other players play as before.** `TestPinnedRecord` passes with its
   hash unchanged, and each run below, with `-games 240 -seed 1`, has game
   lines (every line of the record after the header) with this SHA-256:

   | Line-up | SHA-256 of the game lines |
   |---|---|
   | `reckoner reckoner reckoner reckoner` | `b5e26504803eaea2b6dd90e8eb06653ad10abab14ee6055b1d1ae87beb3708c4` |
   | `strategist strategist strategist strategist` | `6c40d365a91a2917718874135b8e0aa222516558da8e8726db67bab78b3b4d46` |
   | `tactician tactician tactician tactician` | `5ef99009ccbd6b541ea6ed5c47799062a3dd699a7b8f4bf0a3b472576cf25b27` |
   | `random random random random` | `a4504b8a91ab699a7601b815654cbf601f84e65ad6d7a222d3de52884fdaed4a` |
   | `reckoner strategist tactician random` | `cd3322606fe93ac1043cae7052fd0f9e6d99e140ef4929dce6cd629f92d6d0c6` |

   They were taken from `main` at `5c284d4`. If `main` has since changed a
   player, take them again from the code as it was before the first edit.
9. **Heuristic plays exactly by the rules below.** The game lines of these
   runs have these hashes:

   | Run | SHA-256 of the game lines |
   |---|---|
   | `-games 4800 -seed 1`, `heuristic` in all four seats | `5de66c814b9a5ac1ee40450e81199ff893a4d9da4db66f51218de0431c838482` |
   | `-games 240 -seed 1`, `heuristic heuristic random random` | `e243ecfd6eae54af99e8e8633b08131b6a365212d6f47b35962986bcb45a272d` |
   | `-games 240 -seed 1`, `reckoner strategist tactician heuristic` | `ff0acc660eb9d8ffbc6988472b66cf42c214ab20ff6fad308a16472d6d618b81` |

   They come from throwaway code checked against v2 move by move
   ("Reference figures"). A different hash means that the port differs from
   the rules below: find the difference. Do not adjust a number of the
   player. The hashes hold for Go 1.27.5 on amd64; the last two also depend
   on the other players, as criterion 8 does.
10. In a run of its own, `-workers 1 -games 240 -seed 1` with `heuristic` in
    all four seats, the longest decision is under 50 ms. The throwaway code
    took 0.5 ms.

How Heuristic chooses is not tested: `docs/testing.md` rules such tests out.
Criterion 9 judges it with the simulator, and its hashes are not pinned in a
test.

## Decisions

1. **The port is exact but for the discard.** Every other rule and number
   under "How Heuristic plays" is v2's, weaknesses included. It is wanted as
   a different and beatable opponent, and an exact port can be proved.
2. **The discard is corrected.** When it does not hold the suit led and is
   not playing a trump on purpose, v2 plays its first card by suit order and then rank: its lowest
   club if it holds one, even where clubs are trumps and the card takes a
   trick it does not want. Here it plays its lowest-ranked card that is not
   a trump, and a trump only when it holds nothing else. Two seats of the
   corrected player against two of the original, 9,600 games on each of seeds
   1 and 2: +4.09 ±0.48 and +3.32 ±0.49. Rejected: leaving it, since
   throwing trumps away is an accident of how v2 sorts cards and not a
   weakness of its judgement.
3. **Other corrections were measured and are not made.** Scores are two
   seats against two, 9,600 games on each of seeds 1 and 2:

   | Correction | Against | Score |
   |---|---|---|
   | It never chooses no trumps | v2's player | +0.90 ±0.48, +0.25 ±0.49 |
   | It stops playing a trump that cannot win ("Following, needing tricks", rule 2) | the player of this plan | +1.48 ±0.49, +0.70 ±0.50 |

   Both are choices v2 made on purpose, and the gains are small. An
   improvement is a later unit, measured and with a raised version.
4. **Equal longest suits are settled by a draw when it leads.** v2 calls
   itself deterministic, but takes the suit from a Rust `HashMap`, whose
   order is random: it settled 34% of v2's leads. The draw comes from the
   generator the player is given, so games still replay. Each suit has an
   equal chance, where v2's accident leaned to the later suits (56% to 44%
   between two). That lean is worth about half a point (106.60 and 106.50
   with it, 106.14 and 106.03 without, four copies of v2's player on two
   seeds) and is not copied. Rejected: always the first or always the last
   of the equal suits, which scored −1.07 and −1.90, and +1.98 and +1.14
   (margins ±0.48) against the draw. Either would tell an opponent which
   suit is led, and is not how v2 played.
5. **The bid and the trump score are written in their simple form.** v2
   builds its estimate from a "high card" score that never looks at a rank.
   It comes to the formula below: the two give the same nearest bid, ties
   included, for every one of the 2,375 ways a hand of 2 to 13 cards can be
   split among the suits. Its trump score likewise comes to the longest
   suit, the first of equals. v2's form is not reproduced and nothing in the
   code mentions it.
6. **It is offered at strong only**, as Reckoner, Strategist and Tactician
   are. Strong means a personality at its best, not a strong player. The
   weaker levels weaken the memory of the cards played, and Heuristic uses
   none. Rejected: all three levels, as the random player has; weak only,
   since a difficulty is independent of the personality.
7. **It is named Heuristic, with the label `heuristic`, in every language.**
   It keeps v2's name. This is an exception to the rule that a name never
   names a technique: the word says that it plays by rules of thumb but not
   which, so it tells an opponent nothing to use. It is not translated: no
   message is added to the page's message files. Rejected: a role with no
   link to v2, such as Navigator, Marshal or Surveyor.
8. **It comes fourth in the list, after Tactician and before Random.**
   Reckoner stays the default and the player that takes over a leaver's
   seat.
9. **It starts at version 1.1.** v2's Heuristic was at 1.0 (1.0.0), and the
   corrected discard is a minor change to how it plays. Rejected: 1.0, by
   the rule in `docs/setup/ai-players-stream.md` that a ported player starts
   where v2 left it, since this one does not play as v2's 1.0 did.
   Strategist's version, 1.3, is left as it is.
10. **Nothing enters the toolkit.** Heuristic uses facts already there. Its
    choice of the lowest card resembles Tactician's `lowest`, but which card
    to throw is a judgement, so it has its own.
11. **It has no settings struct**, and the simulator takes no settings for
    it. Its numbers are constants with names in its own package.

None of these needs an ADR: the records on the layout of the players (39),
their versions (38) and how a personality is offered (40) already cover
them, and the rest is cheap to change.

## Affected

### Binding

**Interfaces**

- New package `internal/ai/heuristic`, with one exported type,
  `heuristic.Player`, whose zero value is ready to use. It has the three
  methods of `ai.Player`. It imports only what the `ai-players` rule in
  `.golangci.yml` allows; that rule needs no change.
- `internal/ai/player.go` gains one entry in `table`, between Tactician's and
  Random's. The label is written in the table, with no constant, as
  Tactician's is.

**What must not change:** how the other four players play; the toolkit; the
API definitions; the schema; the page and its message files; the linter's
rules.

**How Heuristic plays**

This is the whole specification. Its source is
`apps/backend/src/ai/heuristic.rs` in the old repository `nommie-v2` (cloned
beside the main checkout) at commit `01c1a97`; read it to settle a doubt, and
do not translate it line by line. Where the two differ, decisions 2, 4 and 5
say so; any other difference is an error in this plan, to be raised.

Terms used throughout:

- Suits are in the order clubs, diamonds, hearts, spades. Cards are ordered
  by suit and then by rank from two up, the order of `toolkit.Cards.List`.
- The *lowest* card of a suit is the one of lowest rank.
- With no trumps, no card is a trump.

*Bidding.*

1. `longest` is the number of cards in the longest suit held, `held` the
   number of suits held at all (1 to 4), `H` the hand size.
2. The estimate is `0.9 · min(0.4·longest + 0.45·held, 0.6·H)`. It is not
   rounded.
3. The bid is the allowed bid nearest to the estimate, the lower of two
   equally near. An option with a reason set is not allowed.

*Choosing trump.* No trumps if `H >= 9` and each of the four suits has 2 to 5
cards. Otherwise the longest suit, the first of equals.

*Leading*, whether or not it needs tricks. The lowest card of the suit it
holds most of now, trumps included. With `k > 1` suits equally long, take
the one at position `rng.IntN(k)` among them in suit order, counted from 0.
The generator is asked for nothing in any other case.

*Following, needing tricks*: the tricks won are fewer than the bid.

1. If any playable card beats the card winning now, the lowest that does.
   (All such cards are of one suit: the suit led if it is held, trumps if
   not.)
2. Otherwise, if it does not hold the suit led, at least two cards have been
   played to the trick and it holds a trump, its lowest trump. That trump
   cannot win.
3. Otherwise the lowest card, as below.

*Following, needing none*: the tricks won have reached the bid or passed it.
The lowest card, as below, whether or not it takes the trick.

*The lowest card.* Holding the suit led, the lowest of that suit. Not holding
it, the card of lowest rank among those that are not trumps, the first of
equal ranks in suit order; with trumps only, the lowest trump.

**Reference figures**

A copy of v2 at `01c1a97`, with one fault of its rules corrected (where the
first three bids already came to more than the hand size, v2 refused the
dealer a bid of 0, which `docs/game-rules.md` allows) and the discard changed
as in decision 2, logged its games. The throwaway code was given the same
position at each decision. It made the same choice in 998,400 bids, 249,600
trumps and 7,065,600 cards of games among four Heuristics, and in 156,000
bids and 1,104,000 cards of games against Tactician, Strategic and the random
player. A lead counted as the same when it was the lowest card of any of the
equally long suits. The rules with v2's own discard were checked against the
unchanged player in the same way, with the same result.

Four copies, v2 with the corrected discard (9,600 games) and the throwaway
code on this project's engine (the first run of criterion 9):

| | v2 | Throwaway |
|---|---|---|
| Mean score | 109.67 ±0.21 | 109.33 |
| Bids made | 24.5% | 24.4% |
| Mean bid | 2.392 | 2.39 |
| Mean tricks | 1.769 | 1.77 |

The small difference in score fits v2's lean to the later suits (decision 4).

The throwaway code by hand size, for the seat that chose trump and for the
others, as `simulate bids -by hand,chose` prints it. Use it to find where a
port that fails criterion 9 differs:

| Hand size | Chooser: made | Chooser: mean bid | Chooser: mean tricks | Others: made | Others: mean bid | Others: mean tricks |
|---|---|---|---|---|---|---|
| 2 | 51.1% | 1.00 | 0.94 | 24.3% | 1.00 | 0.35 |
| 3 | 29.8% | 2.00 | 1.25 | 9.5% | 1.93 | 0.58 |
| 4 | 34.3% | 2.00 | 1.60 | 14.3% | 2.00 | 0.80 |
| 5 | 38.0% | 2.00 | 1.94 | 19.8% | 2.00 | 1.02 |
| 6 | 38.1% | 2.61 | 2.48 | 24.0% | 2.07 | 1.17 |
| 7 | 35.0% | 2.96 | 2.78 | 23.2% | 2.41 | 1.41 |
| 8 | 32.2% | 3.00 | 2.95 | 19.7% | 2.79 | 1.68 |
| 9 | 31.6% | 3.02 | 3.14 | 19.8% | 2.97 | 1.95 |
| 10 | 28.6% | 3.08 | 3.44 | 21.2% | 3.00 | 2.19 |
| 11 | 25.6% | 3.20 | 3.75 | 24.2% | 3.01 | 2.42 |
| 12 | 21.9% | 3.97 | 4.29 | 25.2% | 3.01 | 2.57 |
| 13 | 21.4% | 3.48 | 4.38 | 26.6% | 3.16 | 2.87 |

In that run 14,782 of the 124,800 rounds had no trumps, all of 9 cards or
more (`simulate bids -by trump` shows them as 59,128 bids, four to a round).

### Suggested shape

- `internal/ai/heuristic/player.go` holds the whole player: the package
  comment, `Player` and its three methods, with a helper for the longest
  suits and one for the lowest card. The package comment says what the
  player is and that its numbers are judgements kept as they are so that it
  stays the player it is, as Tactician's does. It mentions neither v2 nor a
  port.
- A helper returns the suits of which a set holds most, in suit order, and
  how many cards: the bid and the lead use it. `Cards.CountIn` counts.
- The card winning now is `toolkit.Winning`, "beats" is `engine.Beats`, and
  the first playable card in `List` order that beats it is the lowest that
  does. Whether it holds the suit led is the suit of any playable card.
- The player reads neither `toolkit.Table` nor the completed tricks.
- Arithmetic in `float64`. The estimate written as in "Bidding" gives the
  hashes of criterion 9; one shape, 8-1-1-1 with 11 cards, is exactly 4.5
  and bids 4 when 4 is allowed.
- `view.Playable`, `view.Choices` and `view.Options` are never empty for the
  seat to act, so no fallback is written; the framework handles a fault.

Tests that list the personalities, which fail until they are changed:

- `TestOfferedListsTheOfferedPersonalitiesInOrder` in
  `internal/ai/offered_test.go`;
- `TestPersonalitiesOrder` in `internal/ai/reckoner_label_test.go`;
- `TestPersonalitiesAreAtTheirVersions` in `internal/ai/version_test.go`;
- the test in `internal/api/aipersonality_integration_test.go` that checks
  today's list by position, under the comment "As the plan states today's
  list".

`TestOffersByPersonality` in `reckoner_label_test.go` still passes; rows for
`heuristic` are added to it for criterion 2.
`TestMixedSeatsOfEveryPersonalityFinish` in `internal/ai/strategist_test.go`
seats the four older personalities and stays as it is, since there are now
more personalities than seats; its name then says too much, so rename it.
Criterion 6 is a test of its own. The other tests that go through
`ai.Personalities()` cover the new player unchanged.

Documents:

- `docs/architecture.md`, the map of packages: a row for `ai/heuristic`.
- `docs/api.md`, "AI players offered": today's list.
- `docs/simulator.md`, "Running it": the labels named in brackets.
- `docs/rewrite/decisions.md`, D-01's point on AI difficulty: Heuristic too
  is offered at strong only.
- `docs/rewrite/open-items.md`, O-30: record under "Decided" that v2's
  Heuristic keeps its name, not translated. The item stays open for how AI
  seats are named.
- `docs/setup/ai-players-stream.md`:
  - "What is built": the package, the number of packages and of players in
    the host's menu;
  - "Porting three v2 players": a section for Heuristic, with the corrected
    discard, the corrections tried, the draw in place of v2's map order, and
    the measurements of this unit;
  - "Versions shown to players": Heuristic starts at 1.1, one minor version
    above v2's, for the corrected discard;
  - "What is left": the three ports done, so the sampling player is next;
  - "What was agreed, and why", point 15: its rule that a name never names
    the technique gains the exception of Heuristic, with the reason in
    decision 7;
  - "Points for the next design session": delete the whole group "For the v2
    players", all five points, and the heading "Carried over from earlier
    work:" that then has nothing to set apart. In what was carried over,
    replace the point that the mixed line-up should become one player of each
    kind when the sampling player exists with: it can now be
    `reckoner strategist tactician heuristic`, and whether it replaces the
    present one is for the next unit that measures Reckoner. Replace the
    point that every result so far is against copies or the random player
    with: Reckoner's numbers were tuned only against those, and the ported
    players are now there to check them against;
  - "Learned the hard way": v2 code that iterates a `HashMap` is not
    deterministic, whatever its comments say, so a move-by-move check must
    accept any of the equal choices.
- `docs/setup/handover-to-claude-code.md`: the AI track's status line and
  the order of work.

## Open questions

None.

## Tasks

- [ ] Write `internal/ai/heuristic` and its entry in the table.
- [ ] Have the test engineer write the tests of criteria 1 to 7, naming to it
      the tests that change. Plant faults and confirm they are caught.
- [ ] Run `scripts/test backend` and `scripts/lint`.
- [ ] Check criteria 8 and 9: `just simulate -games <n> -seed 1 -o <record>
      <line-up>`, the record outside the checkout, then
      `tail -n +2 <record> | sha256sum`.
- [ ] Check criterion 10.
- [ ] Measure Heuristic, 2,400 games of each line-up on seeds 1 and 2,
      reading only each run's report:

      | Line-up | Heuristic, throwaway code, seeds 1 and 2 |
      |---|---|
      | `reckoner heuristic heuristic heuristic` | 110.14, 110.53 |
      | `heuristic reckoner reckoner reckoner` | 110.00, 109.19 |
      | `reckoner reckoner heuristic heuristic` | 109.57, 109.84 |
      | `tactician tactician heuristic heuristic` | 109.23, 109.97 |
      | `heuristic heuristic random random` | 117.60, 118.32 |
      | `reckoner strategist tactician heuristic` | 111.48, 111.63 |

      Record each player's mean score and share of wins in the stream's
      document. No result is required: the player is offered however weak it
      proves.
- [ ] Update the documents listed above.
- [ ] Request the `code-reviewer`, then run `scripts/generate --check` and
      `scripts/vuln`.

## Notes
