# nommie-v2 test suites as a scenario checklist for the rewrite

Source: every test file in the v2 repository (backend in-source test modules, `apps/backend/tests/`, frontend `apps/frontend/**/*.test.*`), read statically. **Nothing was built, run or installed**; statements describe what the test code asserts, not whether it passes. Paths are relative to the v2 repository root.

How to read this file:
- Sections A to L are organised for the new architecture (pure engine, sqlc queries, Connect RPC with server streaming, React SPA). Each bullet is one asserted behaviour followed by the v2 file it came from.
- Inside each section, items are grouped under `### From: <source group>` (the batch of v2 files they were extracted from), then by topic.
- v2 transport vocabulary (HTTP status, ETag, WebSocket message names) is kept where it is the only precise statement of the rule; translate it to Connect codes / error codes / stream messages when porting.
- "PROPERTY" marks a property-based test; its generator shape and invariant are stated in full.
- Tests that exercise only v2 machinery are listed under "Intentionally dropped". Behaviours v2 never tested are under "Gaps": first a cross-cutting summary, then the detailed list per source group.

Headline facts:
- About 570 backend test functions and about 267 frontend test cases (see "Counts").
- 18 property tests exist, all in the engine, all at a default of 8 cases each; 3 of them only check their own generators.
- The `performance` suite is empty (`apps/backend/tests/performance_tests.rs`, `apps/backend/tests/suites/performance/mod.rs`: 0 tests).
- `packages/ai-simulator`, `packages/backend-test-support`, `packages/migration`, `apps/migration-cli`, `apps/backend/src/ws/` contain no tests. No browser/e2e test directory exists.
- `docs/backend-testing-guide.md` asserts only harness rules: the test database name must end in `_test` (fail fast otherwise), connection URLs are built from environment parts, and an empty test database gets its schema initialised automatically.
- No v2 test calls these endpoints at all: create game (as a route), list joinable / overview / in-progress games, join, spectate, leave, rejoin, game history, user options (get/put), realtime token issue, waiting-longest (route level; the service is tested). Section D is therefore thin and section J has no user-options items.


## A. Engine rules

Notes for the engine property tests (from `apps/backend/src/domain/test_prelude.rs`, `test_gens.rs`, `domain_prop_helpers.rs`):
- Seats are 0..3; "next seat" is (seat + 1) mod 4 (clockwise / "left of").
- Property-test configuration (`apps/backend/src/domain/test_prelude.rs`): cases per property = env `PROPTEST_CASES`, default **8**, clamped to at least 1; optional shrink-time cap from env `PROPTEST_MAX_SHRINK_MS`; failure persistence disabled (regression files are neither written nor read). Stated practice: no `prop_assume!`/filtering, generators valid by construction (max global rejects 1024 never approached).
- Generators (`apps/backend/src/domain/test_gens.rs`): `suit` = uniform over 4 suits; `trump` = uniform over 4 suits + NoTrumps; `trump_suit` = 4 suits only; `rank` = uniform over 13 ranks 2..A; `card` = (suit, rank) independent; `unique_cards(n)` = first n of a partial Fisher-Yates shuffle of the 52-card deck (distinct by construction); `unique_cards_up_to(m)` = n in 1..=m then `unique_cards(n)`; `hand` = 1..=13 distinct cards; `player_id` = 0..=3; `four_unique_hands` = 4..=20 distinct cards dealt round-robin into 4 hands (so hands are disjoint, each 1..=5 cards); `complete_trick` = (leader in 0..=3, 4 distinct cards with NO follow-suit constraint, trump from 5 values) mapped to plays[i] = ((leader + i) mod 4, card i), lead suit = suit of card 0; `hand_without_suit(s)` = 1..=13 distinct cards drawn from the 39 cards of the other three suits; `two_distinct_cards` = `unique_cards(2)`.
- Independent trick-winner oracle (`apps/backend/src/domain/domain_prop_helpers.rs`): lead = suit of first play; each play keyed by (is_trump, is_lead_suit, rank score 2=1 .. A=13); winner = play with maximal key (strict `>`, so earliest wins a tie, which cannot occur with distinct cards).


### From: Game domain (in-source engine tests, round progression, first-trick leader)

#### Rule constants
- Game has exactly 4 players and 26 rounds; hand size per round 1..26 is 13,12,11,10,9,8,7,6,5,4,3,2,2,2,2,3,4,5,6,7,8,9,10,11,12,13 (four consecutive rounds of 2 at rounds 12-15); round 0 and round 27 have no hand size (lookup returns "none"). — `apps/backend/src/domain/rules.rs`
- Valid bid range for a hand size hs is 0..=hs inclusive, checked for every hs in 0..=13. — `apps/backend/src/domain/rules.rs`

#### Cards: parsing, encoding, comparison
- Two-character card token parses as rank char then suit char: ranks `2`-`9`,`T`,`J`,`Q`,`K`,`A`; suits `C`,`D`,`H`,`S` (examples `AS`, `TD`, `9C`, `2H`); rejected: `1H` (bad rank), `11S` and `10H` (length 3), `Ah` (lowercase suit), `ZZ`, empty string. — `apps/backend/src/domain/cards_parsing.rs`
- Parsing a list of tokens succeeds preserving order (`AS`,`TD`,`9C`) and fails as a whole if any token is invalid (`AS`,`1H`,`9C`). — `apps/backend/src/domain/cards_parsing.rs`
- Decoding a card from a JSON string rejects the same invalid tokens (`1H`,`11S`,`Ah`,`ZZ`,``,`10H`). — `apps/backend/src/domain/cards_parsing.rs`
- Long-form card decoding from (suit, rank) names accepts upper-case `CLUBS|DIAMONDS|HEARTS|SPADES` and `TWO`..`ACE` (e.g. CLUBS/ACE, DIAMONDS/KING, HEARTS/TWO, SPADES/TEN) and rejects unknown names and lowercase (`clubs`, `ace`, `INVALID`). — `apps/backend/src/domain/cards_parsing.rs`
- A card serialises to its 2-char token as a JSON string and round-trips (`AS`, `TD`, `3H`, `9C`). — `apps/backend/src/domain/cards_serde.rs`
- Suit serialises/deserialises as `CLUBS`, `DIAMONDS`, `HEARTS`, `SPADES`; trump as the same four plus `NO_TRUMPS` (both directions). — `apps/backend/src/domain/cards_serde.rs`, `apps/backend/src/domain/tests_conversions.rs`
- Each suit converts to the same-named trump; each suited trump converts back to its suit; converting NoTrumps to a suit fails with validation kind InvalidTrumpConversion ("Cannot convert NoTrumps to Suit"). — `apps/backend/src/domain/tests_conversions.rs`
- `hand_has_suit`: hand {2C, AD} has Clubs, does not have Hearts. — `apps/backend/src/domain/cards_logic.rs`
- `card_beats(a, b, lead, trump)` with lead=Hearts, trump=Spades: AH beats KH; TH does not beat AH; TS beats AH (trump beats lead); TS beats TD; AH beats TD (lead beats off-suit); 2S beats AH. — `apps/backend/src/domain/cards_logic.rs`
- `card_beats` with lead=Hearts, NoTrumps: AH beats KH; TH does not beat AH; TS does not beat AH; TS does not beat TD (neither lead suit); AH beats TD; AS does not beat 2H. — `apps/backend/src/domain/cards_logic.rs`
- Within lead suit rank decides (QD beats JD, lead Diamonds, trump Hearts); within trump suit rank decides (AS beats QS, lead Clubs, trump Spades). — `apps/backend/src/domain/cards_logic.rs`
- `card_beats` asymmetry examples: trump 2H beats AC but not vice versa (lead Clubs, trump Hearts); lead 2H beats off-suit AC but not vice versa (lead Hearts, trump Spades); AH beats 2H but not vice versa; two off-suit non-trump cards (AC vs KD, lead Hearts, trump Spades) are incomparable: neither beats the other. — `apps/backend/src/domain/tests_domain_consistency.rs`
- PROPERTY (card-beats antisymmetry). Generator: `two_distinct_cards`, `suit` for lead, `trump` (5 values); 8 cases default. Invariant: never both `card_beats(a,b)` and `card_beats(b,a)`; and if either beats the other then the cards differ in at least one of (is-trump, is-lead-suit, rank). Both false is allowed (incomparable off-suit cards). — `apps/backend/src/domain/tests_props_consistency.rs`
- Saved regression seed for that property: a=2 of Spades, b=2 of Clubs, lead=Diamonds, trump=Diamonds, i.e. two equal-rank cards that are neither lead nor trump (with lead suit == trump suit): the comparison must report neither beats the other, not force a total order. — `apps/backend/tests/suites/services/domain_prop_tests.proptest-regressions`

#### Dealing and seeds
- Dealing is deterministic: same 32-byte seed, same hand size gives identical four hands (hand sizes 5 checked); different seeds give different hands (hand sizes 5 and 13). — `apps/backend/src/domain/dealing.rs`, `apps/backend/src/domain/tests_domain_dealing.rs`
- Dealing rejects player counts 3 and 5 (only 4 accepted); rejects hand sizes 1 and 14; accepts 2 and 13. — `apps/backend/src/domain/dealing.rs`, `apps/backend/src/domain/tests_domain_dealing.rs`
- Each dealt hand is returned in sorted order (the card type's natural ordering; hand sizes 10 and 13). — `apps/backend/src/domain/dealing.rs`, `apps/backend/src/domain/tests_domain_dealing.rs`
- No card appears twice across the four hands (hand sizes 10 and 13); each hand has exactly hand_size cards and 4 x hand_size in total (5 -> 20). — `apps/backend/src/domain/dealing.rs`, `apps/backend/src/domain/tests_domain_dealing.rs`
- For hand sizes 13, 8 and 2, over 200 seeds each: dealt cards plus the undealt remainder of the shuffled deck form exactly the 52 distinct cards (hands are the first 4 x hand_size cards of the shuffle, seat k gets the k-th block of hand_size). — `apps/backend/src/domain/tests_domain_dealing.rs`
- Fairness, suits (hand sizes 13, 8, 2; 10 batches x 500 deals, fixed seeds): per-seat suit counts pass chi-square goodness-of-fit vs uniform (df=3, critical 16.266, alpha 0.001); seat x suit independence passes (df=9, critical 27.877); for hand sizes < 13 the undealt cards' suit counts pass GOF (df=3). — `apps/backend/src/domain/tests_domain_dealing.rs`
- Fairness, ranks (same sampling): per-seat rank counts pass GOF vs uniform (df=12, critical 32.909); the seat holding the highest rank-sum hand (2=2..A=14) is uniform across seats (df=3); undealt rank counts pass GOF for hand sizes < 13. — `apps/backend/src/domain/tests_domain_dealing.rs`
- Fairness, shape (13-card hands, 10 batches x 500 deals): per-seat rate of "longest suit >= 6" has max-min spread <= 0.08 within a batch; seat allocation of "longest suit >= 7" and of "has at least one void" each pass chi-square (df=3, critical 16.266). — `apps/backend/src/domain/tests_domain_dealing.rs`
- Shuffle clumping: mean number of same-suit adjacent pairs in the shuffled 52-card deck over 500 deals per batch is within |z| <= 8 of the exact expectation 12.0 (z from the sample standard error). — `apps/backend/src/domain/tests_domain_dealing.rs`
- Per-round dealing seed derived from (game seed, round number) is deterministic and differs between rounds 1 and 2 of the same game. — `apps/backend/src/domain/seed_derivation.rs`
- A game seed must be exactly 32 bytes: 32 accepted and returned unchanged; 31 and 33 rejected. — `apps/backend/src/domain/seed_derivation.rs`

#### Bidding
- Legal bids for hand size 5 run from 0 to 5; table: hand size 2 -> [0,1,2], 5 -> [0..5], 13 -> [0..13], in ascending order. — `apps/backend/src/domain/tests_bidding.rs`, `apps/backend/src/domain/tests_props_bidding.rs`
- PROPERTY (legal bids match hand size). Generator: hand_size in 2..=13; state = Bidding, round 1, dealer 3, seat 0 to act (first bidder); 8 cases default. Invariant: legal bid list has exactly hand_size + 1 entries, every value <= hand_size, includes 0 and hand_size. — `apps/backend/src/domain/tests_props_bidding.rs`
- PROPERTY (out-of-range bids rejected). Generator: hand_size in 2..=13, bid in 14..=255, seat 0 to act. Invariant: placing the bid fails with validation kind InvalidBid. — `apps/backend/src/domain/tests_props_bidding.rs`
- Table: bids 3,4,5,100 rejected for hand size 2; 6,7,8,100 for hand size 5; 14,15,100 for hand size 13; each with InvalidBid. — `apps/backend/src/domain/tests_props_bidding.rs`
- PROPERTY (cannot bid twice). Generator: hand_size in 2..=13, first and second bid each in 0..=hand_size (dependent). Invariant: first bid by seat 0 succeeds; if the turn is forced back to seat 0, a second bid by seat 0 fails, with InvalidBid. — `apps/backend/src/domain/tests_props_bidding.rs`
- PROPERTY (out-of-turn bid rejected). Generator: hand_size in 2..=13, bid in 0..=hand_size, wrong seat in 1..=3 while seat 0 is to act. Invariant: bid fails, with validation kind OutOfTurn. — `apps/backend/src/domain/tests_props_bidding.rs`
- Bidding in a non-bidding phase (Init) fails with PhaseMismatch. — `apps/backend/src/domain/tests_props_bidding.rs`
- Bidding starts with the seat left of the dealer and proceeds clockwise, dealer last (dealer 3: order 0,1,2,3; dealer 0: order 1,2,3,0); turn advances by one seat after each bid; after the fourth bid the phase becomes TrumpSelect. — `apps/backend/src/domain/tests_props_bidding.rs`, `apps/backend/src/domain/tests_bidding.rs`
- Highest bid wins the bidding: bids [1,5,2,3] -> seat 1; bids [2,3,1,4] -> seat 3 (last bidder can win). — `apps/backend/src/domain/tests_props_bidding.rs`
- Bid ties go to the earliest bidder in bidding order: all four bid 3 (first bidder seat 0) -> seat 0; bids 3,4,1,4 in order 0..3 -> seat 1; bids 0,2,2,1 -> seat 1; all bid 0 -> first bidder. — `apps/backend/src/domain/tests_props_bidding.rs`, `apps/backend/src/domain/tests_bidding.rs`, `apps/backend/src/domain/tests_tricks.rs`
- Dealer restriction: the final bidder (dealer) may not bid a value making the sum of all four bids equal the hand size: hand size 2, dealer 0, bids 0,1,0 by seats 1,2,3, then dealer bid 1 fails with InvalidBid and a message containing "Dealer cannot bid". — `apps/backend/src/domain/tests_bidding.rs`
- Dealer restriction, accepted side: hand size 2 with prior bids 2,0,0, dealer bids 1 (sum 3) accepted; hand size 1 with prior bids 0,0,1, dealer bids 1 (sum 2) accepted; sums above or below hand size are fine (e.g. 12 on hand size 5, 0 on hand size 3). — `apps/backend/src/domain/tests_snapshot_phases.rs`, `apps/backend/src/domain/tests_bidding.rs`
- Zero-bid limit: a bid of 0 is rejected (InvalidBid) when the same player bid 0 in each of the three immediately preceding rounds (rounds 1-3 all 0 -> round 4 zero rejected). — `apps/backend/src/domain/tests_consecutive_zeros.rs`
- Zero-bid limit allows: a 0 bid with fewer than three prior rounds (1 or 2 rounds of history, even if all were 0, so a third consecutive 0 is allowed); a 0 bid after a non-zero bid in any of the last three rounds (0,0,1 -> allowed). — `apps/backend/src/domain/tests_consecutive_zeros.rs`
- Zero-bid limit is per player: with seat 0 at 0,0,0 and seat 1 at 1,0,2 and seat 2 never 0, only seat 0 is blocked in round 4. — `apps/backend/src/domain/tests_consecutive_zeros.rs`
- Zero-bid streak resets: 0,0,0,2,0,0 -> 0 allowed in round 7; only the last three rounds are examined (history 0,0,0,0,1 -> 0 allowed in round 6). — `apps/backend/src/domain/tests_consecutive_zeros.rs`
- Zero-bid limit applies late in the game too: non-zero in rounds 1-19, 0 in rounds 20-22 -> 0 rejected in round 23. — `apps/backend/src/domain/tests_consecutive_zeros.rs`

#### Trump selection
- Only the winning bidder may choose trump: another seat's attempt fails; the winner's succeeds, sets the round's trump, and moves to trick 1 with an empty current trick and no lead suit. — `apps/backend/src/domain/tests_bidding.rs`
- NoTrumps is a selectable trump choice (phase moves to trick 1, trump recorded as NoTrumps). — `apps/backend/src/domain/tests_bidding.rs`
- The first trick of a round is led by the seat left of the dealer (dealer + 1), NOT by the winning bidder: dealer 3, winning bidder seat 1 -> leader and turn are seat 0; dealer 0, winning bidder seat 2 -> leader seat 1. — `apps/backend/src/domain/tests_bidding.rs`, `apps/backend/src/domain/tests_snapshot_phases.rs`
- Through the persistence layer: round 1 has dealer seat 0 and first-trick leader and turn = seat 1; after round 1 is scored the next round is dealt automatically with dealer seat 1 (dealer rotates +1 per round), bidding starts at seat 2, hand size 12, and after trump is set leader and turn = seat 2 at trick 1. — `apps/backend/tests/suites/services/test_first_trick_leader.rs`
- A game state loaded from storage in trick 1 has the same dealer (0), the same derived round-start seat (1) and leader == round-start seat as a state built directly in the engine. — `apps/backend/tests/suites/services/test_first_trick_leader.rs`

#### Playing cards and following suit
- PROPERTY (first card establishes lead). Generator: any `card`; seat 0 holds only that card, is leader and to act, trick 1, NoTrumps. Invariant: play succeeds and the trick's lead suit becomes that card's suit. — `apps/backend/src/domain/tests_props_tricks.rs`
- PROPERTY (must follow suit when able). Generator: lead suit from `suit`; a rank; an off-suit card = (one of the three other suits, any rank). Seat 0 holds (lead suit, rank) and the off-suit card; a lead-suit Two already played by seat 1; NoTrumps. Invariant: playing the off-suit card fails with validation kind MustFollowSuit. — `apps/backend/src/domain/tests_props_tricks.rs`
- PROPERTY (void may play anything). Generator: lead suit; a card of one of the three other suits. Seat 0 holds only that card; lead-suit Ace already played. Invariant: legal moves for seat 0 contain that card. — `apps/backend/src/domain/tests_props_tricks.rs`
- PROPERTY (follow-suit legality, holding lead suit). Generator: lead suit, lead rank, plus 1..=12 other distinct cards (duplicate of the lead card removed), so the hand always holds at least one lead-suit card. Invariant: every legal play is of the lead suit and the number of legal plays equals the number of lead-suit cards in hand. (Runs against a test-side mirror of the legal-move rule; re-target at the engine.) — `apps/backend/src/domain/tests_props_legality.rs`
- PROPERTY (follow-suit legality, void). Generator: lead suit s, then `hand_without_suit(s)` (1..=13 cards). Invariant: legal plays == the whole hand, sorted. — `apps/backend/src/domain/tests_props_legality.rs`
- PROPERTY (legal plays are a subset). Generator: `hand` (1..=13 distinct cards), optional lead suit (none or any suit). Invariant: legal plays contain no duplicates and every legal play is in the hand. — `apps/backend/src/domain/tests_props_legality.rs`
- Legal moves examples: hand {2H,5H,7C} with lead Hearts -> exactly {2H,5H}; hand {7C,KD,AS} with lead Hearts -> all three; hand {2H,5H,7C} with no lead yet -> all three; after AS is led, a hand {TS,3H,4C} may play only spades (non-empty). — `apps/backend/src/domain/tests_props_tricks.rs`, `apps/backend/src/domain/tests_tricks.rs`
- Playing a card not in the hand fails with CardNotInHand ("Card not in hand"); playing when another seat is to act fails with OutOfTurn ("Out of turn"); playing a card during Bidding fails with PhaseMismatch. — `apps/backend/src/domain/tests_props_tricks.rs`, `apps/backend/src/domain/tests_tricks.rs`

#### Trick resolution
- PROPERTY (winner, NoTrumps). Generator: `complete_trick` with trump forced to NoTrumps. Invariant: a 4-play trick always has a winner; winner equals the independent oracle's; winner's card is of the lead suit and its rank is >= every lead-suit card played. — `apps/backend/src/domain/tests_props_trick_winner.rs`
- PROPERTY (winner, suited trump). Generator: `complete_trick` with trump replaced by `trump_suit` (never NoTrumps). Invariant: winner equals oracle; if any trump card was played the winner's card is trump with rank >= all trumps played; otherwise the winner's card is lead suit with rank >= all lead-suit cards played. — `apps/backend/src/domain/tests_props_trick_winner.rs`
- PROPERTY (oracle cross-check, any trump). Generator: `complete_trick` (trump over all 5 values). Invariant: engine winner == oracle winner (max of (is_trump, is_lead, rank)). — `apps/backend/src/domain/tests_props_trick_winner.rs`
- PROPERTY (winner is a valid seat). Generator: `complete_trick`. Invariant: a winner exists and is a seat in 0..=3 (the stated intent "next leader is the trick winner" is only asserted by example tests). — `apps/backend/src/domain/tests_props_trick_winner.rs`
- Trick-winner examples: trump Hearts, lead Clubs, plays TC, AS, 2H, KH -> seat 3 (highest trump); trump Spades, lead Diamonds, plays 9D, AC, QD, 2H -> seat 2 (no trump played, highest of lead); trump Spades, lead Diamonds, plays 9D, KD, 2S, AD -> seat 2 (a late low trump wins); trump Spades, lead Hearts, plays 2H, QS, 3S, AS -> seat 3. — `apps/backend/src/domain/tests_tricks.rs`
- NoTrumps examples: lead Diamonds, plays 9D, AS, QD, AH -> seat 2; all clubs 2C, TC, KC, AC -> seat 3; lead Clubs, plays 2C, AS, KD, QH -> seat 0 (lone lead-suit card wins over higher off-suit cards). — `apps/backend/src/domain/tests_tricks.rs`
- After a completed trick the winner's trick count increases by 1 and the winner becomes both leader and seat to act for the next trick (5H, AH, 3H, KC NoTrumps -> seat 1; AH, KH, 2S, 5S trump Spades -> seat 3; AS, TS, QS, 9S -> seat 0). — `apps/backend/src/domain/tests_props_tricks.rs`, `apps/backend/src/domain/tests_tricks.rs`
- Within a trick, play proceeds clockwise from the leader; completing a non-final trick advances to trick number + 1 (trick 1 -> trick 2, hand size 2); completing the final trick (trick number == hand size) moves the round to Scoring. — `apps/backend/src/domain/tests_props_tricks.rs`

#### Scoring and round progression
- Round score = tricks won, plus a bonus of 10 only when tricks won == bid (including bid 0 / 0 tricks = 10): bids [2,0,1,0], tricks [2,1,0,0] -> [12,1,0,10]; bids [3,2,4,1], tricks [3,2,7,1] -> [13,12,7,11]; bids [0,5,8,0], tricks [0,5,8,0] with NoTrumps -> [10,15,18,10] (trump choice does not affect scoring). — `apps/backend/src/domain/tests_scoring.rs`
- Applying round scoring adds the round scores to cumulative totals and moves the phase from Scoring to Complete. — `apps/backend/src/domain/tests_scoring.rs`
- Scoring is applied once only: a second application after the phase is Complete leaves totals and phase unchanged. — `apps/backend/src/domain/tests_scoring.rs`
- If tricks won do not sum to the hand size (e.g. [3,1,2,0] on hand size 5), scoring is a no-op: phase stays Scoring, totals unchanged, reported per-seat deltas all 0. — `apps/backend/src/domain/tests_scoring.rs`
- Full small round end to end (hand size 3, dealer 3, hands AS KH 2C / TS 3H 4C / QS 5D 6C / 9S 7H 8C): bids 1,2,2,1 -> winning bidder seat 1; trump Hearts; seat 0 leads all three tricks (AS wins spade trick; KH wins with seat 2 discarding 5D; 8C wins the club trick for seat 3); phase is Scoring after the third trick; totals after scoring [2,0,0,11]. — `apps/backend/src/domain/tests_integration.rs`
- Through the persistence layer: a new game starts in Lobby; dealing the first round moves it to Bidding; after four bids in order seats 1,2,3,0 (round 1: dealer 0, hand size 13; e.g. 6,3,4,5 or 5,3,2,4) it is in TrumpSelection; the lifecycle state never moves backwards (Lobby < Bidding < TrumpSelection). — `apps/backend/tests/suites/services/game_round_progression_props.rs`
- Two games set up identically and dealt have the same hand size, dealer seat and current round number after the first deal (both in Bidding). — `apps/backend/tests/suites/services/game_round_progression_props.rs`


### From: Game services and game routes

#### Dealing and round progression
- Dealing the first round of a 4-player game moves it from lobby to Bidding with current round 1, hand size 13 and dealer at seat 0 (starting dealer 0). — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- Two separate games (different seeds) can each be dealt independently and both reach Bidding (test name claims "different seeds produce different outcomes" but only the phase is asserted). — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- After the deal, each of the 4 seats holds 13 cards in round 1; bids are all unset, trump unset, tricks won [0,0,0,0], total scores [0,0,0,0], round number 1. — `apps/backend/tests/suites/services/game_state_loading.rs`
- Dealer rotates one seat per round from the starting dealer: with starting dealer 0, round 2 dealer is seat 1, round 13 dealer is seat 0, round 26 dealer is seat 1; bidding always starts at dealer+1. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`, `apps/backend/tests/suites/services/game_flow_validations.rs`
- Hand size by round: round 1 = 13 cards, round 13 = 2 cards, round 26 (final) = 13 cards. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`, `apps/backend/tests/suites/services/game_flow_validations.rs`
- Scoring a completed round marks the round completed (completion timestamp set) and automatically advances to and deals the next round (round 2 exists and accepts bids starting at seat 2). — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- From a game with 25 completed rounds, dealing produces round 26 in Bidding with hand size 13; after its bids, trump choice, 13 tricks and scoring, the game state is Completed and the current round stays 26 (no round 27 is dealt). — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`

#### Bidding
- The first bidder (dealer+1) can submit a bid immediately after the deal; the bid is stored against that seat and the game stays in Bidding until all four have bid. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`, `apps/backend/tests/suites/routes/handler_games_bid.rs`
- Bids are recorded in bidding order (first stored bid is dealer+1's): with dealer 0 and bids seat1=4, seat2=3, seat3=0, seat0=5, four bids are stored and the first two values are 4 then 3. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- A bid from the dealer while it is dealer+1's turn is rejected with OutOfTurn and no bid is stored. — `apps/backend/tests/suites/routes/handler_games_bid.rs`
- Submitting a bid while the game is still in the lobby (not dealt) is rejected with PhaseMismatch. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- Dealer restriction: with hand size 13 and prior bids 5+4+3=12, the dealer bidding 1 (total = 13) is rejected with validation code INVALID_BID; the dealer bidding 0 (total 12) is accepted. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- The total-equals-hand-size restriction applies only to the dealer: a non-dealer may bid the maximum 13; after bids 13, 0, 0 the dealer bidding 0 (total 13) is rejected. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- Dealer restriction uses the current hand size: in a 2-card round (round 13) with prior bids 0, 1, 0 the dealer bidding 1 (total 2) is rejected. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- When the fourth bid is submitted the phase becomes trump selection and the winning bidder is the highest bidder (bids by seat [5,4,3,0] with dealer 0 → winning bidder seat 0). — `apps/backend/tests/suites/services/game_state_loading.rs`

#### Trump selection
- Only the winning bidder may choose trump: with bids by seat [2,3,4,3] (dealer 0), attempts by seat 0 and seat 1 are rejected (error text "Only the winning bidder" / "Out of turn"), seat 2 succeeds; the round's trump is then the chosen suit (Diamonds) and the phase becomes trick play. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- Tied highest bids are won by the earliest bidder in bidding order: bids by seat [2,4,2,4] with dealer 0 (order 1,2,3,0) → seat 3 is rejected, seat 1 chooses trump. — `apps/backend/tests/suites/services/game_flow_validations.rs`
- Same tie rule with a different dealer: dealer 2 (order 3,0,1,2), seats 3 and 1 both bid 5 → trump selector is seat 3. — `apps/backend/tests/suites/services/player_view.rs`

#### Trick play
- Immediately after trump is chosen the phase is trick 1 with no plays and no lead suit. — `apps/backend/tests/suites/services/game_state_loading.rs`
- Mid-trick state: after two plays (seat 0 A♥, seat 1 K♥) the current trick shows 2 plays in play order, lead suit Hearts, first play attributed to seat 0 with the exact card. — `apps/backend/tests/suites/services/game_state_loading.rs`
- The winner of a trick leads the next: with trick 1 won by seat 3 and seat 3 having played first in trick 2, phase is trick 2, leader is seat 3, and the turn is seat 0 (next seat clockwise). — `apps/backend/tests/suites/services/game_state_loading.rs`
- Playing a card removes it from the player's hand and adds it to the current trick's plays under that seat. — `apps/backend/tests/suites/services/game_state_loading.rs`
- A card already played cannot be played again: after a full trick, the leader replaying their trick-1 card is rejected with CardNotInHand or OutOfTurn (either accepted). — `apps/backend/tests/suites/services/game_flow_validations.rs`

#### Scoring
- Round score = tricks won, plus a 10-point bonus only if tricks won equals the bid exactly: bid 5/won 5 → base 5, bonus 10, score 15; bid 4/won 4 → 14; bid 3/won 3 → 13; bid 0/won 1 → bid not met, score 1 (no bonus). One score row per seat (4), each recording bid, tricks won, bid-met flag, base, bonus, round score and running total. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- Totals accumulate across rounds: round 1 (bids by seat [7,3,2,0], tricks [7,3,2,1]) → [17,13,12,1]; round 2 (bids by seat [5,4,2,0], tricks [5,4,2,1]) → [32,27,24,2]. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- Round with bids by seat [3,3,4,2], trump Hearts, tricks won [3,3,4,3]: seat 0 scores 13, seat 2 scores 14. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- Final-round totals: each seat at 100 after 25 rounds; round 26 bids by seat [4,2,3,3], tricks [4,2,3,4] → final totals [114,112,113,104] (seat 3 over-took: 4 points, no bonus). — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`


### From: Realtime, persistence adapters, transactions

- Highest bidder lookup over a round's stored bids: with bids seat0=5, seat1=9, seat2=3 the winning bid is value 9 by seat 1. — `apps/backend/tests/suites/adapters/bids_sea.rs`
- Winning-bid tie-break: with bids seat0=7 (order 0), seat1=7 (order 1), seat2=5 the winner is seat 0 / bid order 0 (earliest bid among equal highest wins). — `apps/backend/tests/suites/adapters/bids_sea.rs`
- Winning bid for a round with no bids is "none" (not an error). — `apps/backend/tests/suites/adapters/bids_sea.rs`
- Bids of a round are returned ordered by bid order (0,1,2), each keeping its value and seat; bid count for a round is 0 before any bid and 2 after two bids. — `apps/backend/tests/suites/adapters/bids_sea.rs`
- A stored bid row round-trips seat, value and bid order unchanged (seat 0, value 5, order 0). — `apps/backend/tests/suites/adapters/bids_sea_simple.rs`
- A new game has defaults: state Lobby, visibility Private, no name, no creator, 32-byte RNG seed, no current round, no starting dealer position, current trick number 0, version 1; an explicit name and visibility are stored as given. — `apps/backend/tests/suites/adapters/games_sea.rs`
- Game progress fields are independently updatable: setting current round = 1, starting dealer = 2, trick number = 3 in one update stores all three; setting only current round = 5 leaves dealer unset and trick number 0; a later update of only dealer = 3 leaves current round 5 and trick number 0. — `apps/backend/tests/suites/adapters/games_sea.rs`
- Game state can be persisted through Lobby -> Bidding -> TrumpSelection -> TrickPlay, each read back as stored. — `apps/backend/tests/suites/adapters/games_sea.rs`
- A new round has the given round number, no trump and no completion time, and is retrievable by (game, round number); looking up round 2 returns round 2 and round 1 returns round 1; a non-existent round number (99) returns "none". — `apps/backend/tests/suites/adapters/rounds_sea.rs`
- Trump for a round can be set to a suit (Hearts) or to NoTrumps and is read back as stored. — `apps/backend/tests/suites/adapters/rounds_sea.rs`
- Completing a round sets its completion timestamp, visible on re-read. — `apps/backend/tests/suites/adapters/rounds_sea.rs`
- Hands are stored per (round, seat) and read back with identical cards in identical order (3-card hands for seats 0 and 1); all four seats' hands are returned for a round; a seat with no stored hand returns "none"; an empty hand (0 cards) is storable and read back as present with 0 cards. — `apps/backend/tests/suites/adapters/hands_sea.rs`
- A trick stores round, trick number (0-based), lead suit and winner seat and is retrievable by (round, trick number); each of the four suits (Clubs, Diamonds, Hearts, Spades) is storable as lead suit. — `apps/backend/tests/suites/adapters/tricks_sea.rs`
- Tricks of a round are returned ordered by trick number regardless of insertion order (inserted 2,0,1 -> returned 0,1,2); a round with no tricks returns an empty list. — `apps/backend/tests/suites/adapters/tricks_sea.rs`
- Plays of a trick are returned ordered by play order regardless of insertion order (inserted 2,0,3,1 -> returned 0,1,2,3), each keeping its seat and card; play count is 0 for a new trick, 3 after three plays, 4 for a full trick (which may include an off-suit card). — `apps/backend/tests/suites/adapters/plays_sea.rs`
- A round score row stores seat, bid value, tricks won, bid-met flag, base score, bonus, round score and running total exactly as given (e.g. bid 5, won 5, met, base 5, bonus 10, round 15, total 15); a missed bid is stored with bid-met false and bonus 0. — `apps/backend/tests/suites/adapters/scores_sea.rs`
- Scores of a round are returned ordered by seat (inserted 2,0,3,1 -> returned 0,1,2,3). — `apps/backend/tests/suites/adapters/scores_sea.rs`
- Current game totals come from the latest completed round's running totals: after two completed rounds with totals-after [15,3,13,2] then [31,7,27,14], totals are [31,7,27,14]; a game with no rounds has totals [0,0,0,0]. — `apps/backend/tests/suites/adapters/scores_sea.rs`


## B. Player view, hidden information, legal actions, snapshot contents


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- Snapshot before the game starts (Init): no round number, no dealer, four empty seats (0..3), totals [0,0,0,0], phase Init. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Bidding snapshot (round 1, dealer 0, 13 cards): seat to act = 1 (left of dealer), bids all empty, min bid 0, max bid 13, round hand size 13. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Trump-select snapshot: seat to act = bid winner (bids 0,1,0,0 from seat 1 -> seat 2 wins), round's bid winner exposed, allowed trumps contain Clubs, Diamonds, Hearts, Spades and NoTrumps. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Trick snapshot at start of trick 1 (dealer 0, 3-card single-suit hands): trick number 1, leader 1, seat to act 1, current trick empty, playable cards = the acting seat's whole hand (3). — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Trick snapshot mid-trick: after seat 1 leads AD, seat to act = 2, current trick has 1 play, playable = seat 2's 3 hearts (void in lead, anything playable); after seat 2 plays, seat to act = 3 with 3 playable cards. Playable always describes the seat to act. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Trick snapshot after a trick resolves: current trick is empty and both leader and seat to act are the trick winner (seat 3 trumping with AS over AD/2D/3D); after the winner leads, current trick has 1 play, leader stays 3, seat to act = 0. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Scoring snapshot (hand size 2, bids 1,0,0,0 for seats 1,2,3,0, trump Diamonds, seat 1 wins both tricks): shows per-seat round scores [10,2,10,10] before totals are applied. — `apps/backend/src/domain/tests_snapshot_phases.rs`
- Complete snapshot exposes the round's tricks won per seat and the bid winner (seat 1 took 1 trick, bid winner seat 3); GameOver snapshot (round 26) keeps cumulative totals (seat 1 has 1 point). — `apps/backend/src/domain/tests_snapshot_phases.rs`


### From: Game services and game routes

#### State as loaded/shown per phase
- Lobby (no round dealt): phase is the initial/not-started phase, no round number, no hand size, hands empty. — `apps/backend/tests/suites/services/game_state_loading.rs`
- After a round is scored, total scores reflect the completed round ([17,13,12,1]), the current round's tricks-won counters belong to the new round, and the just-completed round is available as a "previous round" summary with tricks won [7,3,2,1]. — `apps/backend/tests/suites/services/game_state_loading.rs`
- Game snapshot for an authenticated viewer contains a game header (round number, dealer, seating, total scores) and a phase object with a discriminator tag. — `apps/backend/tests/suites/services/games_snapshot.rs`
- Bidding-phase snapshot is tagged "Bidding" and carries: round info, seat to act, bids so far, minimum bid and maximum bid. — `apps/backend/tests/suites/services/games_snapshot.rs`

#### Game history (score table, public to all players)
- A game with no rounds has an empty history. — `apps/backend/tests/suites/services/player_view.rs`
- History lists rounds in order with, per round: round number, dealer seat (starting dealer 0 → round 1 dealer 0, round 2 dealer 1), bids by seat, trump selector seat (highest bidder: bids [3,4,5,2] → seat 2; [2,3,4,6] → seat 3), trump (present for completed round, absent when not yet chosen), and per-seat round score plus cumulative score (e.g. 3/3 and 14/14); an in-progress round shows round scores of 0. — `apps/backend/tests/suites/services/player_view.rs`

#### Display names
- A seat's display name is the user's username when set ("Alice"); falls back to the account's subject identifier when no username is set ("bob"); for an AI seat it is the AI profile's display name; each seat resolves independently (seats 0,1,2 → Alice, Bob, Charlie). — `apps/backend/tests/suites/services/services_players.rs`, `apps/backend/tests/suites/routes/handler_players.rs`


### From: Frontend hooks, providers, lib

- Game snapshot wire shape survives a JSON round trip: Bidding phase has 4-entry `bids` and 4-entry `round.bids`, `previous_round` carries bids `[2,3,1,1]` and tricks_won `[2,1,0,1]`, and `min_bid <= max_bid`. — `apps/frontend/test/lib/game-snapshot.test.ts`
- Trick phase snapshot carries `current_trick` as ordered (seat, card) pairs (first entry `[2,'AS']`), a `playable` card list (contains `KD`), and the round's bids (`[2,4,5,3]`). — `apps/frontend/test/lib/game-snapshot.test.ts`
- Phase is a discriminated union whose tags include exactly `Init`, `Bidding`, `Trick`, `Scoring`, `GameOver` (plus `TrumpSelect` used elsewhere). — `apps/frontend/test/lib/game-snapshot.test.ts`
- Scoring phase snapshot retains round metadata: trump (may be `NO_TRUMPS`), `tricks_won` summing to more than 0, and 4-entry `round_scores`. — `apps/frontend/test/lib/game-snapshot.test.ts`


## C. AI


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- Per-AI memory seed derived from (game seed, round number, seat) is deterministic for the same inputs and differs when the round, the seat, or the game seed differs. — `apps/backend/src/domain/seed_derivation.rs`
- Memory seed and dealing seed for the same game and round are domain-separated (differ, comparing the first 8 bytes of the dealing seed). — `apps/backend/src/domain/seed_derivation.rs`


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

#### Conformance suite (every registered AI)
- The suite enumerates AIs from the static registry (`registered_ais()`), asserts the registry is non-empty, and runs every check below against every factory; in v2 that is 5 AIs: RandomPlayer, Heuristic, Strategic, Reckoner, Tactician. Each check runs once per AI (no loops over seeds or random states); a fresh AI instance is constructed per decision via `factory.make(Some(seed))`. — `apps/backend/tests/ai_conformance.rs`
- Each AI decision method (choose bid, choose trump, choose play) must return a value, not an error, in the three fixed scenarios below. — `apps/backend/tests/ai_conformance.rs`
- Dealer restriction: seat 0 is dealer and last to bid, hand size 5, hand 2C 5D 7H 9S AC, other bids are seat1=2, seat2=1, seat3=1 (sum 4), round 1, scores all 0, no history; with seed 101 the bid must be a member of the engine's legal-bid set for that state (so never 1, which would make the total equal the hand size). — `apps/backend/tests/ai_conformance.rs`
- Must follow suit: seat 2 to play in trick 1, hand size 3, dealer seat 1, leader seat 1 led QH, hand 2H 10H JC, trump Spades, bids [2,1,1,0], scores [10,8,6,4]; with seed 202 the card must be a member of the engine's legal-play set (so 2H or 10H, never JC). — `apps/backend/tests/ai_conformance.rs`
- Seeded determinism, bid: two separately constructed instances with seed 303 return the same bid in the dealer-restriction scenario. — `apps/backend/tests/ai_conformance.rs`
- Seeded determinism, play: two separately constructed instances with seed 404 return the same card in the follow-suit scenario, and that card is legal. — `apps/backend/tests/ai_conformance.rs`
- Seeded determinism, trump: in a trump-selection scenario (seat 0 is the caller and dealer, hand size 3, hand KC AD 3S, bids [3,1,0,2], scores [12,9,7,5], phase TrumpSelect) two separately constructed instances with seed 505 return the same trump, and it is a member of the engine's legal-trump set. — `apps/backend/tests/ai_conformance.rs`
- Legality in the conformance suite is judged only by the engine's own helpers (legal bids from game context + round state; legal plays and legal trumps from the round state), never by test-local rules. — `apps/backend/tests/ai_conformance.rs`

#### Registry
- The registry contains factories named for RandomPlayer, Heuristic, Strategic, Reckoner and Tactician; lookup by name finds each of them and returns nothing for an unknown name ("NotARealAI"). — `apps/backend/src/ai/registry.rs`
- A factory found by name can construct two instances from the same seed (123), each usable as a thread-safe (Send + Sync) AI player. — `apps/backend/src/ai/registry.rs`
- The seeded AI profile catalogue has a "default" variant per registry AI carrying a memory level: RandomPlayer default = 50, Heuristic default = 80 (looked up by registry name + version + variant). — `apps/backend/tests/suites/services/ai_memory.rs`

#### AI config
- AI config parsed from JSON extracts an optional numeric `seed` (e.g. 12345, 67890, 99999) and preserves every other key as a custom field readable by name (e.g. `difficulty: 7`, `playstyle: "aggressive"`). — `apps/backend/src/ai/config.rs`
- Config from absent JSON, or the explicit empty config, has no seed and no custom fields; JSON without `seed` has no seed but still keeps its custom fields. — `apps/backend/src/ai/config.rs`

#### Memory model
- Memory level maps to a mode: absent or 100 = Full, 0 = None, 1..99 = Partial with that level (e.g. 50, 75); the reverse mapping gives Full = 100, None = 0, Partial(n) = n. — `apps/backend/tests/suites/services/ai_memory.rs`
- Memory covers only completed tricks of the current round; a round with no tricks yields an empty memory in Full, None and Partial(50, seed 42) modes alike. — `apps/backend/tests/suites/services/ai_memory.rs`
- Full mode returns every completed trick in trick-number order (trick 1 then trick 2), each with all 4 plays as (seat, memory) pairs, and every play is an exact card. — `apps/backend/tests/suites/services/ai_memory.rs`
- None mode returns no tricks at all, even when completed tricks exist (with or without a seed). — `apps/backend/tests/suites/services/ai_memory.rs`, `apps/backend/tests/suites/services/ai_memory_degradation.rs`
- Partial mode never drops tricks: Partial(50, seed 42) over 2 completed tricks returns 2 tricks; degradation applies per play, not per trick. — `apps/backend/tests/suites/services/ai_memory.rs`
- Partial degradation is deterministic per seed: two calls with Partial(50) and the same seed give identical trick numbers, play counts, seats and per-play memory values. — `apps/backend/tests/suites/services/ai_memory_degradation.rs`
- Partial degradation depends on the seed: Partial(50) with two different seeds over one trick (AH, 2H, KH, 3H by seats 0..3) differs in at least one play (holds for the two fixed test seeds; probabilistic in general). — `apps/backend/tests/suites/services/ai_memory_degradation.rs`
- Partial(10) with seed 42 over that one 4-card trick forgets (fully, not partially) strictly more than half of the plays. — `apps/backend/tests/suites/services/ai_memory_degradation.rs`
- Partial(50) with seed 42 over that trick yields at least one exact play and at least one non-exact play (suit-only, rank-category-only or forgotten). — `apps/backend/tests/suites/services/ai_memory_degradation.rs`
- A remembered play has one of four fidelities: exact card; suit only; rank category only; forgotten. "Is exact" is true only for the exact form; "exact card" returns the card for the exact form and nothing for the others. — `apps/backend/src/domain/round_memory.rs`
- Rank categories: High = J, Q, K, A; Medium = 7, 8, 9, 10; Low = 2..6 (asserted for A, K, 10, 7, 2, 6). — `apps/backend/src/domain/round_memory.rs`
- A round memory carries its mode plus a list of trick memories (trick number + plays); it may be empty, and a trick memory may have zero plays. — `apps/backend/src/domain/round_memory.rs`
- An AI profile's memory level persists (create with 75, read back 75) and can be updated (to 100, which maps to Full). — `apps/backend/tests/suites/services/ai_memory.rs`

#### AI orchestration
- When adding an AI seat fills the last open seat and all humans are ready, the game starts in that same request (state Bidding, round 1) and pending AI turns are played immediately: with 3 ready humans at seats 0, 2, 3 and the AI at seat 1 (first bidder), exactly 1 bid exists for seat 1 in round 1 afterwards. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- (Ignored test in v2) A game with 4 AI seats (RandomPlayer default profile, per-seat overrides for name, seed and, on seat 3, memory level 50) auto-starts when the fourth AI is added and plays to completion with no human input: final state Completed, current round 26. — `apps/backend/tests/suites/services/game_flow_ai.rs`
- Per-seat AI instance overrides exist for display name, memory level and config (including `seed`), applied on top of the catalogue profile. — `apps/backend/tests/suites/services/game_flow_ai.rs`

#### Strategic AI behaviour (unseeded instance; seat 0, trump Spades unless stated)
- Needs 0 more tricks (bid 2, won 2; 5-card round, trick 3): following 3H with AH and 2H in hand, plays 2H. — `apps/backend/src/ai/strategic.rs`
- Already over bid (bid 1, won 2; same position): plays 2H rather than AH. — `apps/backend/src/ai/strategic.rs`
- Critical need (bid 3, won 0, trick 3 of 5): following 3H with 2H, AH, KC in hand, plays AH. — `apps/backend/src/ai/strategic.rs`
- Endgame, need 0 (bid 3, won 3, trick 4 of 5): following 3H with AH and 2H, plays 2H. — `apps/backend/src/ai/strategic.rs`
- Endgame, must win out (bid 5, won 2, trick 3 of 5): following 3H with 2H, AH, KC, plays AH. — `apps/backend/src/ai/strategic.rs`
- Non-endgame (bid 3, won 0, trick 5 of a 10-card round): following 3H with AH, 2H, KC, returns a heart that is in the hand (follows suit, no error). — `apps/backend/src/ai/strategic.rs`
- On lead needing far more than expected (bid 5, won 0, trick 3 of 13, hand AH 2H 3C): leads AH. — `apps/backend/src/ai/strategic.rs`
- On lead expecting more than needed (bid 2, won 1, trick 3 of 13, hand AH 2H KC QC AS KS AD): returns some card from the hand without error (no stronger assertion). — `apps/backend/src/ai/strategic.rs`
- Tricks already won are derived from remembered tricks only when all 4 plays are remembered exactly (test helper mirrors the backend rule). — `apps/backend/src/ai/strategic.rs`
- Bidding first on 13 cards: a swingy hand (2H..8H, 9S 10S, JD QD KD AD) bids no higher than a balanced strong hand (AKQ9 clubs, AKJ diamonds, AK10 hearts, AK9 spades). — `apps/backend/src/ai/strategic.rs`
- Bidding first on 13 cards: balanced hand AKQ7 clubs, AKJ diamonds, A109 hearts, KQ8 spades bids within 3..=9. — `apps/backend/src/ai/strategic.rs`
- Bidding first on 13 cards: a two-void hand (A..8 hearts, A..9 diamonds) bids at most 1 more than the same shape with singletons in clubs and spades (A..8 hearts, AKQJ diamonds, 2C, 2S). — `apps/backend/src/ai/strategic.rs`
- Bidding with a 9-card hand in a state declaring hand size 13 (AKQJ10 hearts, 2C 3C 2D 3D) returns a bid in 0..=13 without error. — `apps/backend/src/ai/strategic.rs`
- Remaining-trick estimate by bucket (trump, cash, length, ruff): the length bucket is below 0.1 for a 5-card low heart suit when memory shows an opponent discarding on a heart lead (void in hearts). — `apps/backend/src/ai/strategic.rs`
- Remaining-trick estimate under No Trumps: trump bucket and ruff bucket are exactly 0.0 (with no round memory available). — `apps/backend/src/ai/strategic.rs`

#### Reckoner AI bid finalisation (inputs: pick raw bid, follow raw bid, pick estimate, follow estimate, bids so far, hand size, whether No Trumps is best; output: mode Pick/Follow + final bid; "required to win" = current highest bid + 1, strictly greater than the highest)
- Follow mode is forced whenever the pick raw bid is below the bid required to win (e.g. pick 4 vs highest 4; pick 4 vs highest 5; pick 3 vs highest 3; pick 5 vs highest 6). — `apps/backend/src/ai/reckoner.rs`
- Follow mode leaves raw bids below 4 unchanged: follow 3 gives 3 (hand 13, highest 4); follow 2 gives 2 (hand 13, highest 3, follow estimate 2.0); follow 1 gives 1 (hand 8, highest 0, estimate 1.3; and hand 5, highest 0, estimate 1.0). — `apps/backend/src/ai/reckoner.rs`
- Follow mode reduces a raw bid of 4 to 3 (hand 13, highest 6, pick 5; and hand 8, highest 5, pick 5). — `apps/backend/src/ai/reckoner.rs`
- Pick mode is chosen when pick raw meets the required bid with an edge over the follow bid: pick 4 / follow 2 / highest 3 / hand 13 / pick estimate 4.2 gives Pick with final bid 4 (bumped to 5, then dampened because estimate < 5.6). — `apps/backend/src/ai/reckoner.rs`
- Pick with pick 4 / follow 2 / highest 3 / estimate 4.5 / hand 13: mode Pick and final bid at least 3. — `apps/backend/src/ai/reckoner.rs`
- Pick with no prior bids, hand 13, pick 2 / follow 1: estimate 2.5 gives final 3 (nudge + bump to 4, dampened to 3); estimate 2.2 gives final 3 (bump only). — `apps/backend/src/ai/reckoner.rs`
- Cheap-win trigger: highest 1 (required 2), pick 2 / follow 2 (no edge), hand 13 still chooses Pick. — `apps/backend/src/ai/reckoner.rs`
- Pick with no prior bids, hand 8, pick 3 / follow 2 / estimate 3.0: Pick, final 3 (bumped to 4, dampened to 3). — `apps/backend/src/ai/reckoner.rs`
- High-bid dampener: pick 5 / follow 4 / highest 4 / estimate 5.4 / hand 8 gives final 4. — `apps/backend/src/ai/reckoner.rs`
- No-Trumps penalty applies after the dampener and only to bids of 4 or more: pick 4 / follow 3 / highest 3 / estimate 4.0 / hand 8 / NT best gives 3; pick 5 / follow 4 / highest 4 / estimate 5.4 / hand 8 / NT best gives 3. — `apps/backend/src/ai/reckoner.rs`
- Pick 3 / follow 2 / highest 2 / estimate 3.5 / hand 7: Pick, final 3. — `apps/backend/src/ai/reckoner.rs`
- Pick 5 / follow 2 / highest 4 / estimate 5.5: final 4 for hand size 7 and also for hand size 8. — `apps/backend/src/ai/reckoner.rs`
- Pick 2 / follow 0 / no prior bids / hand 8: if mode is Pick the final bid is at least 2; pick 3 / follow 1 / highest 3 / hand 8: final bid does not exceed 8. — `apps/backend/src/ai/reckoner.rs`
- Estimate-to-bid on tiny hands: estimate 0.6 with hand 2 gives 0; 0.85 with hand 3 gives 0; 1.1 with hand 3 gives 1 (threshold 0.90 per the test comments). — `apps/backend/src/ai/reckoner.rs`


### From: Errors, HTTP cross-cutting, readiness

- AI conformance, run for every AI in the registry (registry must be non-empty): (1) dealer-restriction bidding scenario (seat 0 is dealer and bids last, hand size 5, other bids 2,1,1, so bid 1 is forbidden) - the AI's bid must be in the legal-bid set; (2) must-follow-suit scenario (hearts led with Q, hand 2H 10H JC, trump spades) - the chosen card must be in the legal-play set; (3) determinism - two instances built with the same seed return the same bid (seed 303), the same play (seed 404, and legal) and the same trump choice (seed 505, and in the legal-trump set, 3-card hand, seat 0 won the bid with 3). — `apps/backend/tests/ai_conformance.rs`


## D. Lobby and seat lifecycle


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- The host can add an AI seat to a lobby game (POST add-AI with a registry name and the current game version): 204; the game then has 2 memberships (host at seat 0 + AI); the AI takes the lowest free seat (1), is already marked ready, and is linked to a profile whose registry name and version match the requested AI (Heuristic). — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- Add-AI without a registry name succeeds (204), using a default AI type. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- The host can change an existing AI seat's type (update with seat 1, registry name RandomPlayer, current version): 204; the seat's profile now has RandomPlayer's registry name and version; if a per-seat override config exists for that seat it contains a `seed`. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- The host can remove an AI seat (remove with only the current version, no seat given): 204; only the host's human membership remains. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- Each AI seat mutation requires the game's current version and bumps it: the tests re-read the version after add before sending update/remove. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- Adding the last AI seat when every human is ready auto-starts the game (lobby to Bidding, round 1) with no separate start action. — `apps/backend/tests/suites/routes/handler_games_ai.rs`
- The AI registry listing endpoint returns 200 with `{ "ais": [ { "name": ... }, ... ] }` and includes at least Heuristic and RandomPlayer; any signed-in user (not a member of any game) can read it. — `apps/backend/tests/suites/routes/handler_games_ai.rs`


### From: Game services and game routes

- Marking ready in a lobby (with the current game version) succeeds with 204 and sets the caller's own membership ready flag. — `apps/backend/tests/suites/routes/handler_games_ready.rs`
- When the last of four seated players marks ready (other three already ready), the game auto-starts: round 1 is dealt and the game is in Bidding with current round 1. — `apps/backend/tests/suites/routes/handler_games_ready.rs`
- The host (creator) can delete a lobby game with the current version: 204 and the game no longer exists. — `apps/backend/tests/suites/routes/handler_games_if_match.rs`
- A newly created game row defaults to lobby state with lock version 0 (the route-level factory seeds 1) and records visibility and rules version. — `apps/backend/tests/suites/services/game.rs`


### From: Realtime, persistence adapters, transactions

- Creating a seat membership sets both created-at and updated-at (within 1 second of each other); marking it ready sets ready = true, leaves created-at unchanged and does not move updated-at backwards. — `apps/backend/tests/suites/adapters/memberships_sea.rs`
- Seat display name for a human seat is the user's username when set ("AliceUser"); with no username it falls back to the user's subject identifier ("bob"). — `apps/backend/tests/suites/adapters/players_sea.rs`
- Seat display name for an AI seat is the AI profile's display name. — `apps/backend/tests/suites/adapters/players_sea.rs`
- Seat display name for an empty seat fails with a not-found error; for a seat whose user row has been deleted it fails (either data-corruption infra error or not-found of kind Player), never succeeds. — `apps/backend/tests/suites/adapters/players_sea.rs`
- Game creation timestamps: created-at is within the last 5 seconds and updated-at equals created-at; an update leaves created-at unchanged and updated-at does not go backwards. — `apps/backend/tests/suites/adapters/games_sea.rs`


## E. Concurrency and versioning


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- The game's version strictly increases after dealing a round and again after an accepted bid (the bid is submitted with the current version). — `apps/backend/tests/suites/services/game_round_progression_props.rs`
- A game's created-at never changes across a mutation; updated-at never decreases (asserted as >=). — `apps/backend/tests/suites/services/game_round_progression_props.rs`


### From: Game services and game routes

Note: despite the file name `handler_games_if_match.rs`, no test sends an If-Match header; the expected version travels in the JSON request body (`version`). There is no test for a malformed version or a malformed If-Match.
- Bid, trump and play-card mutations with the current version succeed (204), strictly increase the game's version, and return the new version to the caller (ETag header `"game-{id}-v{version}"` equal to the post-mutation version). — `apps/backend/tests/suites/routes/handler_games_if_match.rs`
- Bid, trump, play-card and delete with a stale version (current − 1) are rejected with 409 and code `OPTIMISTIC_LOCK`; a stale delete leaves the game in place. — `apps/backend/tests/suites/routes/handler_games_if_match.rs`
- Bid and delete requests with no version at all are rejected with 400 (no error code asserted). — `apps/backend/tests/suites/routes/handler_games_if_match.rs`
- Every service-level mutation (bid, trump, play) takes the expected version and each successful one changes it, so consecutive actions must re-read the version. — `apps/backend/tests/suites/services/game_flow_happy_paths.rs`
- Snapshot read returns a version tag derived from game id and lock version: ETag exactly `"game-{id}-v{version}"` (e.g. v5). — `apps/backend/tests/suites/services/games_snapshot_caching.rs`
- Conditional read (If-None-Match): matching the current tag → 304 with empty body and the same ETag; a stale tag (v3 vs v5) → 200 with full snapshot and the current ETag; wildcard `*` → 304 with current ETag and empty body; comma-separated list with one match (v8, v9, v10 at v10) → 304; list with no match (v12, v13, v14 at v15) → 200 with body and current ETag. 304 is only ever returned for the snapshot GET. — `apps/backend/tests/suites/services/games_snapshot_caching.rs`
- Shared (viewer-independent) snapshot data is keyed by (game id, version): entries for different versions of one game and for different games never mix; a version change means a different entry; 10 concurrent builders of the same key all receive the identical single value; entries can be removed individually or all cleared. — `apps/backend/tests/suites/routes/snapshot_cache.rs`


### From: Errors, HTTP cross-cutting, readiness

- Game ETag format is exactly `"game-{id}-v{version}"` including the double quotes: (123,5) -> `"game-123-v5"`, (1,0) -> `"game-1-v0"`, (999999,42) -> `"game-999999-v42"`. (Only generation is tested here; no ETag parsing tests exist in this file.) — `apps/backend/src/http/etag.rs`
- Optimistic-lock conflict payload: status 409, code `OPTIMISTIC_LOCK`, detail contains "expected version 5" and "actual version 7", `trace_id` is a string, and an `extensions` object carries the numbers `expected: 5` and `actual: 7` (i.e. the version conflict exposes expected and actual version as structured params). — `apps/backend/tests/suites/routes/error_shape.rs`


### From: Auth, admission, users, admin

- Two simultaneous first logins for the same new email and same Google sub (two tasks released together by a barrier, each in its own committing transaction; the loser is allowed one retry in a fresh transaction if it gets the `UNIQUE_EMAIL` conflict) both resolve to the same user id; afterwards exactly 1 identity row exists for (provider=google, normalised email), and the user that identity points at exists exactly once (no orphan user row committed by the loser). — `apps/backend/tests/suites/services/ensure_user_unique_retry_commit.rs`
- Logging in twice in sequence with the same Google sub (HTTP login endpoint) succeeds both times and leaves exactly 1 identity row for (provider=google, sub): repeated login never duplicates users or identities. — `apps/backend/tests/suites/auth/admission.rs`


### From: Realtime, persistence adapters, transactions

- Game version starts at 1 and increments by exactly 1 on every successful game update of any kind (state change -> 2, state change -> 3, current-round change -> 4). — `apps/backend/tests/suites/adapters/games_sea.rs`
- Updating a game with a stale expected version (expected 1 when actual is 2) is rejected with a Conflict of kind OptimisticLock whose detail contains "expected version 1" and "actual version 2"; the game is not changed. — `apps/backend/tests/suites/adapters/optimistic_lock_repo_tests.rs`
- After two successful updates (version 3), updates carrying version 1 and version 2 are both rejected with OptimisticLock conflicts (every stale version fails, not just the immediately previous one). — `apps/backend/tests/suites/adapters/optimistic_lock_repo_tests.rs`
- Updating a non-existent game id (999999999) is rejected with NotFound of kind Game (detail mentions "not found"), not with an optimistic-lock conflict. — `apps/backend/tests/suites/adapters/optimistic_lock_repo_tests.rs`
- At most one bid per (round, seat): a second bid by the same seat in the same round is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/bids_sea.rs`
- Bid order is unique per round: a second bid with the same bid order (different seat) is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/bids_sea.rs`
- At most one play per (trick, seat): a second card from the same seat in the same trick is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/plays_sea.rs`
- Play order is unique per trick: a second play with the same play order (different seat) is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/plays_sea.rs`
- At most one hand per (round, seat): storing a second hand for the same seat and round is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/hands_sea.rs`
- At most one round per (game, round number): creating a duplicate round number is rejected with a Conflict error (generic kind, not OptimisticLock). — `apps/backend/tests/suites/adapters/rounds_sea.rs`
- At most one trick per (round, trick number): a duplicate trick number is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/tricks_sea.rs`
- At most one score row per (round, seat): a duplicate is rejected with a Conflict error. — `apps/backend/tests/suites/adapters/scores_sea.rs`
- A unit of work that returns success commits (row visible from a separate connection afterwards); a unit of work that returns an error after writing rolls back (row count unchanged) and the error is propagated to the caller. — `apps/backend/tests/suites/db_txn/txn_policy_default.rs`
- Schema migration under contention: 6 concurrent bootstraps each finish within 6 s with a usable pool, the number of migrations applied equals exactly the number pending (0 if already migrated), and a second identical burst applies nothing. — `apps/backend/tests/suites/adapters/db_bootstrap_contention.rs`
- Migration lock is mutually exclusive and non-blocking: while one holder has it, a second try-acquire returns "not acquired" (no error); after release the second acquires. — `apps/backend/tests/suites/adapters/migration_lock_tests.rs`
- Migration lock is released on every exit path: holder task cancelled mid-migration, migration body returning an error, and migration body exceeding its timeout (200 ms configured) all leave the lock acquirable by another contender promptly. — `apps/backend/tests/suites/adapters/migration_lock_tests.rs`


## F. Auth and admission


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- AI seat management is host-only: a non-host human member of the same game (seat 1) calling add-AI gets 403. — `apps/backend/tests/suites/routes/handler_games_ai.rs`


### From: Game services and game routes

- Game-scoped endpoint for a signed-in member: resolves user, game and membership together and exposes membership id, seat (turn order), ready flag and role "Player". — `apps/backend/tests/suites/routes/extractor_game_membership.rs`
- Signed-in user who is not a member of the game → 403 `NOT_A_MEMBER`, detail "User is not a member of game {id}". — `apps/backend/tests/suites/routes/extractor_game_membership.rs`
- Session referring to a user id that no longer exists → 401 `UNAUTHORIZED`, detail "Authentication required", with `WWW-Authenticate: Bearer`. — `apps/backend/tests/suites/routes/extractor_game_membership.rs`
- Game existence is checked before membership: unknown game id → 404 `GAME_NOT_FOUND` even for a valid user. — `apps/backend/tests/suites/routes/extractor_game_membership.rs`
- A member with role Player passes a player-only check (non-players would get 403 `INSUFFICIENT_ROLE`, defined in the test handler but never exercised); any member passes a members-allowed (view) check. — `apps/backend/tests/suites/routes/extractor_game_membership_roles.rs`
- Seat display-name lookup works without a session (tests call it with no authenticated user). — `apps/backend/tests/suites/routes/handler_players.rs`


### From: Errors, HTTP cross-cutting, readiness

- Login with a valid JSON body `{"id_token": ...}` for an admitted email returns 200 with a `token` field that is a non-empty 32-character string (hex session token); 503 is tolerated only when the session store is unavailable. — `apps/backend/tests/suites/routes/validated_json.rs`
- Login body is parsed as JSON regardless of the Content-Type header: a valid JSON body sent as `text/plain` still returns 200 with a `token`. — `apps/backend/tests/suites/routes/validated_json.rs`


### From: Auth, admission, users, admin

#### Login endpoint (Google ID token exchanged for a backend session)
- Login with a verified Google token (verifier mocked to return sub, email, name) for an admitted email returns 200 with a body containing a non-empty `token`; the session token is exactly 32 characters long (UUID v4 in simple hex form). — `apps/backend/tests/suites/auth/login.rs`
- A second login with the same Google token returns 200 with a different 32-character token: every login creates a new session, and the existing user is reused. — `apps/backend/tests/suites/auth/login.rs`
- Login body without `id_token` (`{}`) is rejected 400 `BAD_REQUEST` with detail "Invalid JSON: wrong types for one or more fields". — `apps/backend/tests/suites/auth/login.rs`
- Login body with `id_token` of the wrong type (number 123) is rejected 400 `BAD_REQUEST` with the same detail. — `apps/backend/tests/suites/auth/login.rs`
- Login body with an empty-string `id_token` is rejected 400 `INVALID_ID_TOKEN` with detail "id_token cannot be empty". — `apps/backend/tests/suites/auth/login.rs`
- Logout returns 200 even when no session cookie is sent (logout always succeeds). — `apps/backend/tests/suites/auth/login.rs`

#### First login: user creation and identity linking
- First login for an unknown identity creates a user (username = the Google `name` claim, not an AI user, positive id) plus one identity row with provider `google`, the Google sub as provider user id, the normalised email, linked to that user, with `last_login_at` set. — `apps/backend/tests/suites/services/services_users.rs`
- A repeat login with the same email and sub but a different Google `name` returns the same user id and does NOT change the username (username is fixed at first login); still exactly 1 identity row, and the stored sub is unchanged. — `apps/backend/tests/suites/services/services_users.rs`
- A login with an email that already has an identity but a DIFFERENT Google sub fails with 409 `GOOGLE_SUB_MISMATCH`, and the stored sub of the existing identity is left unchanged. — `apps/backend/tests/suites/services/services_users.rs`
- First login over HTTP for an admitted email (open mode, email also present in the admission table) succeeds with a `token` in the body and leaves exactly 1 identity row for (google, lower-cased email). — `apps/backend/tests/suites/auth/admission.rs`
- Email is normalised before lookup/storage: `"  ALICE@EXAMPLE.COM  "`, `"alice@example.com"` and `"Alice@Example.Com"` (same sub) all resolve to the same user, with exactly 1 identity row stored under `alice@example.com` (trim + lower-case). — `apps/backend/tests/suites/services/services_users.rs`
- Email is Unicode-normalised (NFKC): composed `café@example.com` and decomposed `cafe\u{0301}@example.com` resolve to the same user. — `apps/backend/tests/suites/services/services_users.rs`
- A structurally invalid email in the verified claims is rejected with 422 `INVALID_EMAIL`, for each of: no `@` (`invalidemail.com`), two `@` (`user@@example.com`), empty local part (`@example.com`), empty domain (`user@`), whitespace only (`"   "`). — `apps/backend/tests/suites/services/services_users.rs`

#### Role assignment at first login (admin bootstrap)
- First login with an email whose exact admission row is not flagged admin creates the user with role `user`. — `apps/backend/tests/suites/services/services_users.rs`
- First login with an email whose exact admission row is flagged admin creates the user with role `admin`. — `apps/backend/tests/suites/services/services_users.rs`
- First login admitted only through a wildcard pattern (`*@example.test`) creates the user with role `user`: a wildcard never confers admin. — `apps/backend/tests/suites/services/services_users.rs`
- Role is evaluated only at first login: a user created as admin from an admin-flagged admission row, then manually downgraded to `user`, stays `user` on the next login even though the admission row is still admin-flagged. — `apps/backend/tests/suites/services/services_users.rs`

#### Admission modes (open vs restricted) at login
- Restricted mode, first-time login, admission table holds only a different email: rejected 403 `EMAIL_NOT_ALLOWED` with detail "Access restricted. Please contact support if you believe this is an error." (asserted in two tests with different seeded "other" emails). — `apps/backend/tests/suites/auth/admission.rs`
- A user who already has a linked identity (google + sub) logs in successfully with no matching admission row for the email: the admission check applies only to first-time logins. — `apps/backend/tests/suites/auth/admission.rs`
- Open mode admits a first-time login for any email even when the admission table contains only an unrelated admin-flagged row (`admin@example.com`). — `apps/backend/tests/suites/auth/admission.rs`
- With `ALLOWED_EMAILS` unset and `ADMIN_EMAILS=admin@example.com`, seeding admin rows into the admission table does not turn open mode into restricted: an arbitrary first-time email still logs in (mode comes from configuration, not from table contents). — `apps/backend/tests/suites/auth/admission.rs`

#### Admission table seeding from environment
- Seeding from `ALLOWED_EMAILS` (comma-separated list, two emails) inserts the missing rows (table has at least 2 rows afterwards). — `apps/backend/tests/suites/auth/admission.rs`
- Seeding from `ALLOWED_EMAILS` is additive and idempotent: the first run reports at least 1 inserted row, an immediate second run reports 0. — `apps/backend/tests/suites/auth/admission.rs`
- A wildcard entry in `ADMIN_EMAILS` (`*@example.test`, also present in `ALLOWED_EMAILS`) is ignored for admin purposes: exactly 1 row exists for the pattern and it is not admin-flagged. — `apps/backend/tests/suites/auth/admission.rs`
- An exact email present in both `ALLOWED_EMAILS` and `ADMIN_EMAILS` ends up, after startup bootstrap, as exactly 1 admission row (stored lower-cased) flagged admin. — `apps/backend/tests/suites/auth/admission.rs`
- Running the admin seeding twice does not create duplicate rows (exactly 1 row for the email). — `apps/backend/tests/suites/auth/admission.rs`
- Seeding is case-insensitive: the email in `ALLOWED_EMAILS` and the same email upper-cased in `ADMIN_EMAILS` produce a single lower-cased row, flagged admin. — `apps/backend/tests/suites/auth/admission.rs`
- Admission entries are unique by email (inserting an existing email is a no-op). — `apps/backend/tests/suites/auth/admission.rs`

#### Pre-login allowlist check (`check-allowlist`, body `{email, sub?}`)
- Restricted mode, returning user: a sub that already has an identity is allowed (`200 {"allowed": true}`) even when the email sent differs from the stored one and matches no admission row (email changed at the provider). — `apps/backend/tests/suites/auth/check_allowlist.rs`
- Restricted mode, unknown sub and email not matching the admission table: 403 `EMAIL_NOT_ALLOWED` with detail "Access restricted. Please contact support if you believe this is an error.". — `apps/backend/tests/suites/auth/check_allowlist.rs`
- Restricted mode, unknown sub and email present in the admission table (stored lower-cased): `200 {"allowed": true}`. — `apps/backend/tests/suites/auth/check_allowlist.rs`
- Restricted mode, `sub` omitted: falls back to email; an email that already has an identity is allowed (`200 {"allowed": true}`) without an admission row. — `apps/backend/tests/suites/auth/check_allowlist.rs`
- Restricted mode, `sub` present but empty string: treated the same as omitted (email fallback, allowed for an email with an existing identity). — `apps/backend/tests/suites/auth/check_allowlist.rs`

#### Session resolution on authenticated requests
- A request with neither a session cookie nor a `?token=` query parameter is rejected 401 (unauthorized). — `apps/backend/tests/suites/auth/extractor_auth.rs`
- A well-formed session token (cookie `backend_session=<token>`) that is not in the session store is rejected 401 with the distinct "invalid token" variant (`UNAUTHORIZED_INVALID_TOKEN`), not the plain missing-credentials one. — `apps/backend/tests/suites/auth/extractor_auth.rs`
- A valid session cookie resolves to the current user: the handler sees the user id and the email held in the session data (user id, sub, email). — `apps/backend/tests/suites/auth/extractor_auth.rs`
- A valid short-lived realtime token passed as `?token=<token>` (no cookie) authenticates the request as the same user id and email. — `apps/backend/tests/suites/auth/extractor_auth.rs`
- Current-user resolution with a valid session whose user exists returns that user's id and the session email. — `apps/backend/tests/suites/routes/extractor_current_user_db.rs`
- A session that points at a user id not present in the database (999999999) is rejected 401 `UNAUTHORIZED` with detail "Authentication required" (not 404, not 500). — `apps/backend/tests/suites/routes/extractor_current_user_db.rs`
- A request with no session data at all to a route that needs the current user is rejected 401. — `apps/backend/tests/suites/routes/extractor_current_user_db.rs`

#### Roles, capabilities and admin endpoint access
- Role `admin` has every admin capability: `AccessAdmin`, `ManageUserRoles`, `ViewSystemStatus`. — `apps/backend/tests/suites/authz/capability_policy.rs`
- Role `user` has none of the three admin capabilities. — `apps/backend/tests/suites/authz/capability_policy.rs`
- Admin endpoints (user search) with an admin session: 200. — `apps/backend/tests/suites/routes/extractor_admin_principal.rs`
- Admin endpoints with a non-admin session: 403 `PERMISSION_DENIED`, detail "Admin access required". — `apps/backend/tests/suites/routes/extractor_admin_principal.rs`, `apps/backend/tests/suites/routes/handler_admin_users.rs`
- Admin endpoints with no session: 401 (authentication is checked before authorisation). — `apps/backend/tests/suites/routes/extractor_admin_principal.rs`
- "Who am I" (`user/me`) without a session: 401. — `apps/backend/tests/suites/routes/handler_user_me.rs`

#### Identity data rules
- Identities are unique on (provider, provider user id): linking an already-used Google sub to a second user fails with a conflict identified as `UniqueGoogleSub`. — `apps/backend/tests/suites/adapters/auth_identities_sea.rs`
- Identities are unique on (provider, email): linking an already-used email under a different sub to a second user fails with conflict `UniqueEmail`. — `apps/backend/tests/suites/adapters/auth_identities_sea.rs`
- Looking up an identity by (provider, provider user id) returns nothing for an unknown id, and returns the created identity (same id, user id, sub, email) after creation. — `apps/backend/tests/suites/adapters/auth_identities_sea.rs`


### From: Frontend components and app pages

- The admin area is gated: with no session, with a session but no resolvable current-user record, or with a current user whose role is not `admin` (e.g. `user`), the viewer is redirected to `/` and the admin content is not rendered; with a session and role `admin` the children render and no redirect happens. — `apps/frontend/test/app/admin/admin-layout.test.tsx`


## G. Errors


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- Through the service layer, a bid above the hand size (100 on a 13-card round) fails with error code InvalidBid. — `apps/backend/tests/suites/services/game_round_progression_props.rs`
- A bid by a seat that is not to act (seat 2 when seat 1 is first) fails with error code OutOfTurn. — `apps/backend/tests/suites/services/game_round_progression_props.rs`
- A bid while the game is still in Lobby (nothing dealt) fails with error code PhaseMismatch. — `apps/backend/tests/suites/services/game_round_progression_props.rs`
- Engine validation kinds asserted across the domain tests and needing stable codes: InvalidBid (out of range, second bid, dealer sum rule, fourth consecutive zero), OutOfTurn, PhaseMismatch, MustFollowSuit, CardNotInHand, ParseCard, InvalidTrumpConversion, InvalidPlayerCount, InvalidHandSize, invalid seed length. — `apps/backend/src/domain/tests_props_bidding.rs`, `apps/backend/src/domain/tests_props_tricks.rs`


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- Non-host AI seat management maps to HTTP 403 Forbidden (status only; no error code or body asserted). — `apps/backend/tests/suites/routes/handler_games_ai.rs`


### From: Game services and game routes

- Error responses are problem-details documents: content type `application/problem+json`, body keys `type` (URL ending in the code), `title`, `status`, `detail`, `code`, `trace_id`, plus a non-empty `X-Trace-Id` header; 401 carries `WWW-Authenticate: Bearer` and no `Retry-After`; 400/404/409 carry neither; 503 carries `Retry-After`. — `apps/backend/tests/common/mod.rs` (helper used by the files below)
- Game id in path: non-numeric ("abc" / "not-a-number") → 400 `INVALID_GAME_ID` ("Invalid game id: abc"); negative (-5) or zero → 400 `INVALID_GAME_ID` ("Game id must be positive, got: N"); well-formed but unknown (999999) → 404 `GAME_NOT_FOUND` ("Game 999999 not found"); existing id is accepted. — `apps/backend/tests/suites/routes/extractor_game_id.rs`, `apps/backend/tests/suites/services/games_snapshot.rs`
- Seat out of range (5) → 422 `INVALID_SEAT`, detail "Seat must be between 0 and 3" (checked before any lookup); valid seat with nobody seated → 404 `PLAYER_NOT_FOUND`, detail "Player not found at seat 0". — `apps/backend/tests/suites/routes/handler_players.rs`, `apps/backend/tests/suites/services/services_players.rs`
- Domain-to-transport mapping: game not found → 404 `GAME_NOT_FOUND`; generic validation → 422 `VALIDATION_ERROR`; database timeout → 504 `DB_TIMEOUT`; unclassified conflict → 409 `CONFLICT` (not a specific conflict code); the detail text passes through. — `apps/backend/tests/suites/services/domain_error_mapping.rs`
- Unique-constraint violation on user email → 409 `UNIQUE_EMAIL`, detail "Email already registered" (raw database message not leaked). — `apps/backend/tests/suites/services/domain_error_mapping.rs`
- Rule-violation codes asserted at service level: wrong phase → `PhaseMismatch`; acting out of turn → `OutOfTurn`; illegal dealer bid → `INVALID_BID`; replayed card → `CardNotInHand`/`OutOfTurn`; stale version → `OPTIMISTIC_LOCK` (409). — `apps/backend/tests/suites/services/game_flow_validations.rs`, `apps/backend/tests/suites/routes/handler_games_bid.rs`, `apps/backend/tests/suites/routes/handler_games_if_match.rs`


### From: Errors, HTTP cross-cutting, readiness

#### Error payload shape and trace id
- Every error response has Content-Type starting with `application/problem+json` and a JSON body containing all of `type`, `title`, `status`, `detail`, `code`, `trace_id`; `status` in the body equals the HTTP status; `type` starts with `https://nommie.app/errors/`. — `apps/backend/tests/common/mod.rs`
- Every error response carries a non-empty `X-Trace-Id` header and the body `trace_id` equals that header value exactly. — `apps/backend/tests/common/mod.rs`
- 401 responses carry `WWW-Authenticate: Bearer` and no `Retry-After`; 503 responses carry a non-empty `Retry-After` and no `WWW-Authenticate`; 400, 404 and 409 responses carry neither header. — `apps/backend/tests/common/mod.rs`
- Successful responses (200, body unchanged) also carry an `X-Trace-Id` header. — `apps/backend/tests/suites/routes/error_shape.rs`
- An error raised inside a request with no explicit trace id still gets the request's trace id from the ambient request context (body `trace_id` equals header). — `apps/backend/tests/suites/routes/error_shape.rs`
- Trace id lookup returns the literal `"unknown"` outside any request/trace context; inside a context it returns the id that was set; nested contexts return the inner id inside and restore the outer id afterwards; after leaving all contexts it is `"unknown"` again. — `apps/backend/src/trace_ctx.rs`, `apps/backend/tests/suites/routes/error_shape.rs`
- A log line emitted inside a request handler is inside a span named `request` whose `trace_id` field equals the `X-Trace-Id` response header (handler logs inherit the request trace id). — `apps/backend/tests/suites/routes/trace_span.rs`
- An error's display message differs from its source error's message (no duplicated text in the chain); an internal error built from a message with no real cause still has a source whose message differs from the outer one. — `apps/backend/src/error.rs`

#### Error code strings
- All error code strings are unique (checked across 36 listed codes). — `apps/backend/src/errors/tests_error_codes_unique.rs`
- Code strings are SCREAMING_SNAKE_CASE and exactly: UNAUTHORIZED, UNAUTHORIZED_INVALID_TOKEN, FORBIDDEN, FORBIDDEN_USER_NOT_FOUND, NOT_A_MEMBER, INSUFFICIENT_ROLE, INVALID_GAME_ID, INVALID_EMAIL, INVALID_GOOGLE_SUB, INVALID_ID_TOKEN, INVALID_SEAT, INVALID_BID, MUST_FOLLOW_SUIT, CARD_NOT_IN_HAND, OUT_OF_TURN, PHASE_MISMATCH, PARSE_CARD, INVALID_TRUMP_CONVERSION, VALIDATION_ERROR, BAD_REQUEST, INVALID_HEADER, PRECONDITION_REQUIRED, PAYLOAD_TOO_LARGE, GAME_NOT_FOUND, PLAYER_NOT_FOUND, NOT_FOUND, GOOGLE_SUB_MISMATCH, DB_ERROR, DB_UNAVAILABLE, REDIS_UNAVAILABLE, SERVICE_UNAVAILABLE, DB_POOL_EXHAUSTED, LOCK_TIMEOUT_ACQUIRE, LOCK_TIMEOUT_BODY, MIGRATION_CANCELLED, MIGRATION_FAILED, POSTCHECK_MISMATCH, UNIQUE_VIOLATION, FK_VIOLATION, CHECK_VIOLATION, RECORD_NOT_FOUND, INTERNAL, CONFIG_ERROR, NO_TRACE. — `apps/backend/src/errors/error_code.rs`
- The code's display/string formatting equals its wire string (checked for UNAUTHORIZED, INVALID_GAME_ID, UNIQUE_VIOLATION, FK_VIOLATION, CHECK_VIOLATION, RECORD_NOT_FOUND, DB_POOL_EXHAUSTED). — `apps/backend/src/errors/error_code.rs`
- Additional code strings asserted elsewhere: SEAT_TAKEN, UNIQUE_EMAIL, CONFLICT, USER_NOT_FOUND, DB_TIMEOUT, DATA_CORRUPTION, INTERNAL_ERROR, OPTIMISTIC_LOCK. — `apps/backend/src/errors/tests_error_mapping.rs`, `apps/backend/tests/suites/routes/error_shape.rs`

#### Code -> HTTP status (with asserted detail text)
- UNAUTHORIZED -> 401, detail "Authentication required", `WWW-Authenticate: Bearer`. — `apps/backend/tests/suites/routes/error_mappings.rs`, `apps/backend/tests/suites/routes/error_shape.rs`, `apps/backend/src/error.rs`
- UNAUTHORIZED_INVALID_TOKEN -> 401, detail "Session token not found". — `apps/backend/tests/suites/routes/error_mappings.rs`
- FORBIDDEN -> 403, detail "Access denied". — `apps/backend/tests/suites/routes/error_shape.rs`
- VALIDATION_ERROR raised as an invalid-input error -> 400, caller detail passed through ("Field validation failed"). — `apps/backend/tests/suites/routes/error_shape.rs`
- BAD_REQUEST -> 400, caller detail passed through. — `apps/backend/tests/suites/routes/error_shape.rs`
- CHECK_VIOLATION raised as bad request -> 400, caller detail passed through. — `apps/backend/tests/suites/routes/error_mappings.rs`
- NO_TRACE (arbitrary code on an invalid-input error) -> 400. — `apps/backend/tests/suites/routes/error_shape.rs`
- NOT_FOUND -> 404; RECORD_NOT_FOUND -> 404; caller detail passed through. — `apps/backend/tests/suites/routes/error_shape.rs`, `apps/backend/tests/suites/routes/error_mappings.rs`
- UNIQUE_VIOLATION -> 409; FK_VIOLATION (when raised explicitly as a conflict) -> 409; caller detail passed through. — `apps/backend/tests/suites/routes/error_mappings.rs`
- OPTIMISTIC_LOCK -> 409 with `extensions {expected, actual}`. — `apps/backend/tests/suites/routes/error_shape.rs`
- INTERNAL_ERROR -> 500; the public detail is the caller-supplied summary ("database connection failed"), never the underlying cause text. — `apps/backend/tests/suites/routes/error_shape.rs`
- DB_ERROR -> 500; public detail is the caller summary, not the cause text. — `apps/backend/tests/suites/routes/error_shape.rs`, `apps/backend/tests/suites/routes/error_mappings.rs`
- CONFIG_ERROR -> 500, detail is the caller summary ("environment variable missing"). — `apps/backend/tests/suites/routes/error_mappings.rs`
- Database-unavailable errors are collapsed on the wire: HTTP 503, public code `SERVICE_UNAVAILABLE` (not DB_UNAVAILABLE), detail exactly "Service temporarily unavailable", with `Retry-After`. Internally the error's code remains DB_UNAVAILABLE. — `apps/backend/tests/suites/routes/error_mappings.rs`, `apps/backend/tests/suites/routes/error_shape.rs`
- 503 `Retry-After` value: the supplied seconds when given (5 for a database-unavailable error, 3 for a session-store-unavailable error), and "1" when none is given. — `apps/backend/src/error.rs`
- Session-store-unavailable error: status 503, internal code REDIS_UNAVAILABLE, classified as transient. — `apps/backend/src/error.rs`
- DB_TIMEOUT -> 504 with NO `Retry-After` header. — `apps/backend/src/error.rs`
- A request needing the database when none is configured fails with internal code DB_UNAVAILABLE and on the wire 503 / SERVICE_UNAVAILABLE / "Service temporarily unavailable"; with a database configured the same endpoint returns 200 and still has `X-Trace-Id`. — `apps/backend/tests/suites/routes/error_shape.rs`
- A request passing through the readiness gate while the service is not ready (startup mode) gets 503 / SERVICE_UNAVAILABLE / "Service temporarily unavailable" in the standard error shape with `Retry-After`. — `apps/backend/tests/suites/routes/error_shape.rs`

#### Domain error -> code/status
- Domain validation error (generic kind) -> VALIDATION_ERROR, 422. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain conflict "seat taken" -> SEAT_TAKEN, 409. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain conflict "unique email" -> UNIQUE_EMAIL, 409. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain conflict of any other kind -> CONFLICT, 409. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain not-found (user) -> USER_NOT_FOUND, 404. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain infra timeout -> DB_TIMEOUT, 504 (a timeout-class error, not a validation error). — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain infra database-unavailable -> DB_UNAVAILABLE (internal code), 503. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain infra data-corruption -> DATA_CORRUPTION, 500. — `apps/backend/src/errors/tests_error_mapping.rs`
- Domain infra other/unknown -> INTERNAL_ERROR, 500. — `apps/backend/src/errors/tests_error_mapping.rs`

#### Database error -> code/status (sanitised details)
- Database "record not found" -> NOT_FOUND (404 class). — `apps/backend/tests/suites/routes/error_mappings.rs`
- Unique violation (SQLSTATE 23505) on the users email constraint -> conflict with code UNIQUE_EMAIL and detail exactly "Email already registered". — `apps/backend/tests/suites/routes/error_mappings.rs`
- Unique violation (23505) on an unrecognised constraint -> 409, code CONFLICT, detail exactly "Unique constraint violation" (raw DB text not leaked). — `apps/backend/tests/suites/routes/error_mappings.rs`
- Foreign-key violation (23503) -> 422, code VALIDATION_ERROR, detail exactly "Foreign key constraint violation". — `apps/backend/tests/suites/routes/error_mappings.rs`
- Check-constraint violation (23514) -> 422, code VALIDATION_ERROR. — `apps/backend/tests/suites/routes/error_mappings.rs`
- Database error whose message indicates a connection timeout -> DB_TIMEOUT. — `apps/backend/tests/suites/routes/error_mappings.rs`
- Any other database error -> INTERNAL_ERROR with detail exactly "Database operation failed". — `apps/backend/tests/suites/routes/error_mappings.rs`
- Missing environment variable error -> CONFIG_ERROR. — `apps/backend/tests/suites/routes/error_mappings.rs`
- Transient database error classification: Postgres codes 55P03 (lock not available), 40001 (serialization failure), 40P01 (deadlock), 53300 (too many connections), 08006 (connection failure) are transient with suggested retry-after 1 second; an unknown code (99999) is not transient. — `apps/backend/src/error.rs`

#### Request body (JSON) errors
- Malformed JSON body (trailing comma) on login -> 400, BAD_REQUEST, detail exactly "Invalid JSON at line 1" (syntax errors report "Invalid JSON" plus a line/position). — `apps/backend/tests/suites/routes/validated_json.rs`, `apps/backend/src/extractors/validated_json.rs`
- Wrong field type (number for `id_token`) -> 400, BAD_REQUEST, detail exactly "Invalid JSON: wrong types for one or more fields". — `apps/backend/tests/suites/routes/validated_json.rs`, `apps/backend/src/extractors/validated_json.rs`
- Missing required field (`{}`) -> 400, BAD_REQUEST, same detail "Invalid JSON: wrong types for one or more fields". — `apps/backend/tests/suites/routes/validated_json.rs`
- Empty or truncated body -> 400, BAD_REQUEST, detail exactly "Invalid JSON: unexpected end of input". — `apps/backend/tests/suites/routes/validated_json.rs`, `apps/backend/src/extractors/validated_json.rs`
- All four request-body errors use the standard error shape (problem+json, trace id header/body agreement). — `apps/backend/tests/suites/routes/validated_json.rs`

#### Log redaction (PII)
- Email addresses in log text are masked to first character of the local part + `***` + full domain: `user@example.com` -> `u***@example.com`; `a@test.org` -> `a***@test.org`; `x@y.z` -> `x***@y.z`; `test@sub.example.com` -> `t***@sub.example.com`; several emails in one string are each masked; `@example.com` (no local part) is unchanged. — `apps/backend/src/logging/pii.rs`
- Token-like runs (base64-like or hex, 16+ characters, e.g. a 36-char JWT header segment or a 32-char hex string) are replaced by `[REDACTED_TOKEN]`; shorter strings (`short123`, `abc123def456`) are unchanged; several tokens in one string are each replaced; a 1000-character run of `a` is redacted. — `apps/backend/src/logging/pii.rs`
- Mixed text has emails masked and tokens redacted together (e.g. "User u***@example.com has token [REDACTED_TOKEN]"). — `apps/backend/src/logging/pii.rs`
- Text with nothing sensitive is unchanged: "Hello world", "12345", "", "!@#$%", and a long string of ordinary space-separated words. — `apps/backend/src/logging/pii.rs`
- The redacting wrapper type masks its content in both display and debug formatting. — `apps/backend/src/logging/pii.rs`


### From: Auth, admission, users, admin

- Error responses for auth failures carry: a non-empty `X-Trace-Id` header, content type `application/problem+json`, and body fields `type`, `title`, `status`, `detail`, `code`, `trace_id`, with `code`, `detail` and `status` equal to the expected values (shape checked on every code listed below). — `apps/backend/tests/common/mod.rs`
- 401 responses carry `WWW-Authenticate: Bearer` and no `Retry-After`; 400/404/409 responses carry neither header. — `apps/backend/tests/common/mod.rs`
- Code/status pairs asserted in this area: `BAD_REQUEST` 400 (malformed login body), `INVALID_ID_TOKEN` 400 (empty token), `EMAIL_NOT_ALLOWED` 403, `UNAUTHORIZED` 401, `UNAUTHORIZED_INVALID_TOKEN` 401, `PERMISSION_DENIED` 403, `TARGET_USER_NOT_FOUND` 404, `CANNOT_REVOKE_OWN_ADMIN` 409, `GOOGLE_SUB_MISMATCH` 409, `INVALID_EMAIL` 422, `UNIQUE_EMAIL` (conflict, seen by the loser of the first-login race). — `apps/backend/tests/suites/auth/login.rs`, `apps/backend/tests/suites/auth/admission.rs`, `apps/backend/tests/suites/routes/handler_admin_users.rs`, `apps/backend/tests/suites/services/services_users.rs`
- Domain-level error kinds asserted without an HTTP status: `LastAdminProtection` (conflict), `InvalidSearchQuery` and `InvalidCursor` (validation). — `apps/backend/tests/suites/services/admin_service.rs`, `apps/backend/tests/suites/services/admin_search.rs`


### From: Realtime, persistence adapters, transactions

- Any database operation when no database is configured fails with HTTP 503, code `SERVICE_UNAVAILABLE`, detail "Service temporarily unavailable", in the standard problem-details shape. — `apps/backend/src/db/mod.rs`
- Requiring a game by id that does not exist (999999999) yields NotFound of kind Game; plain lookup of the same id yields "none" without error. — `apps/backend/tests/suites/adapters/games_sea.rs`


### From: Frontend hooks, providers, lib

#### Error payload parsing (client)
- A problem-details body (`type,title,status,detail,code,trace_id`) yields message = `detail`, code = `code`, trace id = body `trace_id`; body trace id takes precedence over an `x-trace-id` header. — `apps/frontend/lib/api/error-parsing.test.ts`
- When `detail` is empty, message falls back to `title`. — `apps/frontend/lib/api/error-parsing.test.ts`
- Problem-details are parsed for both `application/problem+json` and plain `application/json` content types. — `apps/frontend/lib/api/error-parsing.test.ts`
- Unparseable JSON body, empty body, non-JSON content type (`text/plain`), or missing content-type header: message falls back to the HTTP status text, code undefined, trace id undefined. — `apps/frontend/lib/api/error-parsing.test.ts`
- Trace id is taken from the `x-trace-id` response header when the body has none. — `apps/frontend/lib/api/error-parsing.test.ts`
- A 401 with no parseable body gets the synthesized code `UNAUTHORIZED` (message = status text); a 401 with a problem-details body keeps the body's own code (e.g. `TOKEN_EXPIRED`), detail and trace id. — `apps/frontend/lib/api/error-parsing.test.ts`

#### Error normalisation into a result object
- A typed backend API error (message, status, code, trace id) converts to `{kind:'error', message, status, code, traceId}` unchanged; absent code/trace id stay undefined (not defaulted). — `apps/frontend/lib/api/action-helpers.test.ts`
- A generic Error converts to status 500 (or a caller-supplied default status, e.g. 400), code `UNKNOWN_ERROR`, keeping its own message, trace id undefined. — `apps/frontend/lib/api/action-helpers.test.ts`
- A network/connection Error (message `fetch failed`) converts to code `NETWORK_ERROR`, status 500, message preserved. — `apps/frontend/lib/api/action-helpers.test.ts`
- A non-Error thrown value (plain object, null, undefined) converts to the caller-supplied fallback message, status 500, code `UNKNOWN_ERROR`. — `apps/frontend/lib/api/action-helpers.test.ts`

#### Error surfacing in the game room
- A failed ready/bid/trump/play/leave action shows an error toast (message containing the failure text, level `error`, plus an error-details object carrying the error). — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Submitting a bid when no game state/version is cached sends nothing and shows an error toast mentioning "version". — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`


## H. Realtime


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- Lifecycle transitions derived from before/after views: Lobby -> Bidding yields "game started"; any non-completed state -> Completed yields "game ended"; Lobby -> Abandoned yields "game abandoned" and NOT "game started"; a turn change from seat 0 to seat 1 yields "turn became seat 1". — `apps/backend/src/domain/game_transition.rs`
- Turn notification is edge-triggered on the new holder only: no event when the turn is unchanged (none -> none, seat 2 -> seat 2); "turn became X" on none -> X and on X -> different Y; no event when the turn is cleared (seat -> none). (Source file is orphaned: not declared in the module tree and written against an older function signature, so it is not compiled; the current implementation still has these semantics.) — `apps/backend/src/domain/tests_game_transition.rs`


### From: Realtime, persistence adapters, transactions

#### Handshake and subscribe sequence
- After connecting with a valid short-lived realtime token (query parameter `token`), sending `hello` with protocol 1 yields `hello_ack` with `protocol` = 1 and a `user_id` field. — `apps/backend/tests/suites/websocket/connection_tests.rs`
- Subscribing to a game (topic kind `game`, id = game id) as a seated member yields, in this order, an `ack` (command `subscribe`, topic kind `game`, topic id = game id) and then a `game_state` message with the same topic, a `version`, a `game` object and a `viewer` object (full snapshot delivered immediately on subscribe, no separate fetch). — `apps/backend/tests/suites/websocket/connection_tests.rs`
- Unsubscribing from a subscribed game yields an `ack` with command `unsubscribe` and the same topic kind/id. — `apps/backend/tests/suites/websocket/connection_tests.rs`
#### Fan-out and isolation
- When a game-changed notification (game id, version) is published, every connection subscribed to that game (two different seated users) receives a `game_state` message carrying `topic`, `version`, `game` and `viewer` (each connection gets a snapshot built for its own viewer). — `apps/backend/tests/suites/websocket/broadcast_tests.rs`
- A game-changed notification for game 1 is delivered only to subscribers of game 1; a connection subscribed only to game 2 receives nothing within 200 ms. — `apps/backend/tests/suites/websocket/broadcast_tests.rs`
#### Your-turn notification
- A `your_turn` notification addressed to a user is delivered to that user's connection without any game subscription, carrying `type` = `your_turn`, `game_id` and `version` (e.g. 123). — `apps/backend/tests/suites/websocket/yourturn_tests.rs`
- A `your_turn` addressed to user A is not delivered to user B's connection (nothing of type `your_turn` within 150 ms). — `apps/backend/tests/suites/websocket/yourturn_tests.rs`
- With two connections of the same user, one subscribed to the game and one not, a `your_turn` for that game sent in "exclude sessions already viewing the game" mode reaches only the non-subscribed connection (with `game_id` and `version` = 456); the subscribed connection gets no `your_turn` within 250 ms. — `apps/backend/tests/suites/websocket/yourturn_tests.rs`
#### Reconnect
- After closing a connection, a new connection with the same token that repeats hello + subscribe again receives `ack` then a full `game_state` (with `game` and `viewer`); no state from the old connection is needed. — `apps/backend/tests/suites/websocket/reconnect_tests.rs`
- Three consecutive connect/hello/subscribe/close cycles each receive a `game_state`, the server's active-connection count returns to 0 after each close, and a fourth connection still gets `hello_ack`, subscribe `ack` (topic id = game id) and `game_state`. — `apps/backend/tests/suites/websocket/reconnect_tests.rs`
#### Errors and close behaviour
- `hello` with an unsupported protocol version (999) yields an `error` message with code `bad_protocol` and a `message`, then the server closes the connection and the connection is deregistered. — `apps/backend/tests/suites/websocket/error_handling_tests.rs`
- A malformed frame (the text `{`) yields `error` with code `bad_request` and a `message`, then the server closes the connection. — `apps/backend/tests/suites/websocket/error_handling_tests.rs`
- `subscribe` sent before `hello` yields `error` with code `bad_request` and a `message`, then the server closes the connection. — `apps/backend/tests/suites/websocket/error_handling_tests.rs`
- Subscribing to a game the user is not a member of yields `error` with code `forbidden` and message "Not a member of this game"; the connection stays open (no close, no further message within 250 ms) and no snapshot is sent. — `apps/backend/tests/suites/websocket/error_handling_tests.rs`
#### Shutdown / registry
- Closing all connections on shutdown with zero connections returns zero close requests; deregistering an unknown connection id is a no-op (count stays 0); the active-connection count can be read concurrently from 10 threads x 100 reads without error. — `apps/backend/tests/suites/websocket/shutdown_tests.rs`


## I. Waiting games (longest waiting)


### From: Game services and game routes

- User with no game memberships → empty list. — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- Games in Completed or Abandoned state are never returned even if the user is seated in them. — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- A game is returned only when it is that user's turn to act: the first bidder (dealer+1) gets `[game_id]`; another seated player in the same game gets an empty list. — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- Ordering within a category is by waiting-since timestamp, oldest first (waiting 60 s before waiting 30 s). — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- Games that contain at least one other human player come before games where the user is the only human (rest AI), even when the AI-only game has waited longer (human game waiting 60 s listed before AI-only game waiting 120 s). — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- Equal waiting-since timestamps are tie-broken by ascending game id. — `apps/backend/tests/suites/services/game_waiting_longest.rs`
- With five qualifying games the result has exactly 5 ids in oldest-waiting-first order (waiting 100, 90, 80, 70, 60 s); the documented cap is 5. — `apps/backend/tests/suites/services/game_waiting_longest.rs`


### From: Frontend hooks, providers, lib

Terms: pool = ordered list of up to 5 game ids where the user can act; `isCompleteFromServer` = server returned fewer than 5; snapshot = `{gameId, pool, isCompleteFromServer}` saved from a refetch and tied to one game.

#### Cache primitives
- Overlapping refetch requests coalesce: a second request while one is in flight only marks dirty; when the first resolves exactly one follow-up fetch runs (2 fetches total) and the last response wins (pool ends `[9]`, not `[1,2,3]`). — `apps/frontend/test/lib/lw-cache.test.ts`
- "Long wait invalidated" event: clears any snapshot and refetches; pool becomes the server result. — `apps/frontend/test/lib/lw-cache.test.ts`
- Optimistic send of an action in game G removes G from the pool (`[10,99,11]` -> `[10,11]`). — `apps/frontend/test/lib/lw-cache.test.ts`
- Optimistic send in game G clears the snapshot if the snapshot belongs to a different game; leaves the snapshot untouched if it belongs to G. — `apps/frontend/test/lib/lw-cache.test.ts`
- Optimistic send triggers one refetch when the resulting pool has fewer than 2 entries and `isCompleteFromServer` is false (possible truncation); pool becomes the server result. — `apps/frontend/test/lib/lw-cache.test.ts`
- "Your turn" for game G with a populated snapshot for G: pool is restored from the snapshot (`[501,502]`), snapshot kept, no refetch. — `apps/frontend/test/lib/lw-cache.test.ts`
- "Your turn" for game G when pool has fewer than 2 entries: G is appended locally (`[10]` -> `[10,42]`), no refetch; a snapshot for a different game is cleared. — `apps/frontend/test/lib/lw-cache.test.ts`
- "Your turn" for game G when pool has 2 or more entries and no matching snapshot: one refetch; pool becomes the server result and a new snapshot `{gameId: G, pool: <result>, isCompleteFromServer: true (result < 5)}` is created. — `apps/frontend/test/lib/lw-cache.test.ts`

#### Realtime scenarios through the sync hook (table A, 7 rows; viewing game 42)
- Row 1: game state for the current game with newer version (cache v1, msg v2): game state becomes v2; 0 waiting-list refetches. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 2: game state for another game (99, v2): current game stays v1; 0 refetches. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 3: game state for the current game with equal version (cache v5, msg v5): ignored, stays v5; 0 refetches. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 4: your-turn for game 42 with empty pool (incomplete): pool becomes `[42]`, no snapshot, 0 refetches, game state version unchanged (v1). — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 5: long-wait-invalidated: exactly 1 refetch, pool becomes server result `[101,202,303]`, snapshot absent, game state unchanged. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 6: your-turn for game 99 with pool `[10,11]` and no snapshot: exactly 1 refetch, pool becomes `[401,402,403]`, snapshot created with gameId 99, game state unchanged. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`
- Row 7: your-turn for game 99 with pool `[10,11]` and snapshot `{gameId 99, pool [501,502]}`: 0 refetches, pool restored to `[501,502]`, snapshot still for 99, game state unchanged. — `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`

#### Realtime scenarios through the sync hook (table B, 5 rows; viewing game 42)
- Rows 1-3: identical to table A rows 1-3 (newer version applies -> v2; other game's state ignored -> v1; equal version v5 ignored -> v5), each with 0 waiting-list refetches. — `apps/frontend/test/hooks/useGameSync.waitingLongest.scenarios.test.tsx`
- Row 4: your-turn (game 42, v2) with a small pool causes 0 refetches and does NOT change the game state version (your-turn carries a version but is not a state update). — `apps/frontend/test/hooks/useGameSync.waitingLongest.scenarios.test.tsx`
- Row 5: long-wait-invalidated causes exactly 1 refetch and leaves game state at v1. — `apps/frontend/test/hooks/useGameSync.waitingLongest.scenarios.test.tsx`

#### Other triggers
- A waiting-list refetch is performed on every successful realtime (re)connect handshake (tests clear this call before asserting scenario counts). — `apps/frontend/test/setup/waitingLongest-cache-scenarios.ts`
- Receiving long-wait-invalidated on the realtime channel triggers exactly 1 waiting-list fetch. — `apps/frontend/test/hooks/useGameSync.test.tsx`


## J. User options/settings and admin functions


### From: Auth, admission, users, admin

#### Current user
- `user/me` for an authenticated ordinary user returns 200 with `id`, `username` (equal to the stored username) and `role: "user"`. — `apps/backend/tests/suites/routes/handler_user_me.rs`
- `user/me` for an admin returns `role: "admin"`. — `apps/backend/tests/suites/routes/handler_user_me.rs`

#### Grant / revoke admin
- Granting admin to an ordinary user returns the target user with role `admin` and `changed = true`; over HTTP (POST `admin/users/{id}/grant-admin`, body `{}`) the 200 body is `{user: {id, role: "admin"}, changed: true}`. — `apps/backend/tests/suites/services/admin_service.rs`, `apps/backend/tests/suites/routes/handler_admin_users.rs`
- Granting admin to a user who is already admin succeeds with role `admin` and `changed = false` (idempotent). — `apps/backend/tests/suites/services/admin_service.rs`
- Granting admin to a non-existent user id (999999999) fails with "Target user not found"; over HTTP 404 `TARGET_USER_NOT_FOUND`, detail "Target user not found". — `apps/backend/tests/suites/services/admin_service.rs`, `apps/backend/tests/suites/routes/handler_admin_users.rs`
- Revoking admin from another admin returns the target with role `user` and `changed = true`. — `apps/backend/tests/suites/services/admin_service.rs`
- Revoking admin from a user who is not admin succeeds with role `user` and `changed = false` (idempotent). — `apps/backend/tests/suites/services/admin_service.rs`
- An admin revoking their own admin role is rejected with conflict `CannotRevokeOwnAdmin`; over HTTP (POST `admin/users/{own id}/revoke-admin`) 409 `CANNOT_REVOKE_OWN_ADMIN`, detail "Cannot revoke admin from yourself". — `apps/backend/tests/suites/services/admin_service.rs`, `apps/backend/tests/suites/routes/handler_admin_users.rs`
- Revoking admin from the target when that would leave no admin is rejected with conflict `LastAdminProtection` (set up with an actor whose stored role is `user` but who acts with an admin principal, and a target who is admin; noted in v2 as unreachable through the HTTP API because the acting admin always counts). — `apps/backend/tests/suites/services/admin_service.rs`
- Revoking admin from a non-existent user id fails with not-found kind `TargetUser`. — `apps/backend/tests/suites/services/admin_service.rs`

#### Audit log
- A successful grant writes exactly 1 audit record with action `grant_admin`, target id = target user, actor id = acting admin, result `success`, and the supplied free-text reason ("test reason"). — `apps/backend/tests/suites/services/admin_audit.rs`
- A grant that changes nothing (target already admin) writes exactly 1 audit record with action `grant_admin` and result `noop`. — `apps/backend/tests/suites/services/admin_audit.rs`
- A successful revoke writes exactly 1 audit record with action `revoke_admin` and result `success`. — `apps/backend/tests/suites/services/admin_audit.rs`
- A rejected self-revoke still writes exactly 1 audit record with action `revoke_admin`, target = the actor, result `rejected`. — `apps/backend/tests/suites/services/admin_audit.rs`
- A revoke rejected by last-admin protection still writes exactly 1 audit record with action `revoke_admin` and result `rejected`. — `apps/backend/tests/suites/services/admin_audit.rs`

#### Admin user search
- The search response body has `items` and `next_cursor` keys (the `next_cursor` key is present even when there is no further page). — `apps/backend/tests/suites/routes/handler_admin_users.rs`, `apps/backend/tests/suites/routes/extractor_admin_principal.rs`
- The search term `q` is required: missing `q` fails with validation kind `InvalidSearchQuery`; a whitespace-only `q` (`"  "`) is also rejected. — `apps/backend/tests/suites/services/admin_search.rs`
- Page size `limit`: 0 rejected, 51 rejected, 1 accepted, 50 accepted, default 20 when omitted. — `apps/backend/tests/suites/services/admin_search.rs`
- A cursor that is not valid base64 (`not-valid-base64!!!`) fails with validation kind `InvalidCursor`. — `apps/backend/tests/suites/services/admin_search.rs`
- A cursor that is valid base64 JSON but has a non-RFC 3339 timestamp (`{"created_at":"not-a-date","id":1}`) fails with `InvalidCursor` (cursor encodes created-at + id). — `apps/backend/tests/suites/services/admin_search.rs`
- `q` matches as a substring of the username: a user whose username contains the term is in the results. — `apps/backend/tests/suites/services/admin_search.rs`
- `q` matches as a substring of the email held on the user's identity, and the result item carries that (lower-cased) email. — `apps/backend/tests/suites/services/admin_search.rs`
- Results are ordered by creation time descending, then id descending: three matching users created 3 s, 2 s and 1 s ago come back newest first. — `apps/backend/tests/suites/services/admin_search.rs`
- With 4 matches and limit 2, the first page has 2 items and a non-null `next_cursor`. — `apps/backend/tests/suites/services/admin_search.rs`
- With 5 matches and limit 2, following cursors yields pages of 2, 2 and 1 items; the last page has no `next_cursor`; the 5 ids across pages are all distinct (nothing skipped or duplicated). — `apps/backend/tests/suites/services/admin_search.rs`
- AI users are excluded from admin search even when username and identity email match the term. — `apps/backend/tests/suites/services/admin_search.rs`
- The result item's `display_name` is the username when the user has both a username and an email. — `apps/backend/tests/suites/services/admin_search.rs`


## K. Frontend behaviours


### From: Auth, admission, users, admin

- The sign-in step requires a Google `id_token` on the provider account: when it is missing, sign-in fails fast with "Google sign-in failed: missing id_token" and the error is logged as "Google id_token missing at sign-in" with context `{action: 'initialLogin'}`; there is no fallback to profile data. — `apps/frontend/auth.jwt.test.ts`
- An empty-string `id_token` is treated as missing (same error, error logged). — `apps/frontend/auth.jwt.test.ts`
- A non-empty `id_token` is returned unchanged and nothing is logged. — `apps/frontend/auth.jwt.test.ts`


### From: Frontend components and app pages

#### Lobby / init
- A game room given an initial Init-phase state (game 42, viewer seat 0, version 1) renders immediately from that state, showing the Init/setup phase label, without waiting for any fetch or stream message. — `apps/frontend/test/components/game-room-client.initialization.test.tsx`
- Clicking "Mark yourself as ready" in the lobby sends a ready request for the current game with ready=true (game 42, `true`); no manual state refresh follows, the update is expected to arrive over the realtime channel. — `apps/frontend/test/components/game-room-client.ready-action.test.tsx`
- Three rapid clicks on the ready button while the first request is still pending send exactly one ready request; after it completes the button's accessible name changes to the "Mark yourself as not ready" / "Unmarking as ready" form (the viewer is shown as ready). — `apps/frontend/test/components/game-room-client.ready-action.test.tsx`
- A failed ready request (error result with message "Already ready", status 400) surfaces as an error toast whose text contains the server message (severity `error`), not as inline page text. — `apps/frontend/test/components/game-room-client.ready-action.test.tsx`
- After marking ready, a pushed snapshot that moves the game to Bidding (version 2) switches the view to the bidding phase (the local "has marked ready" state is tied to the lobby phase and does not block the transition). — `apps/frontend/test/components/game-room-client.ready-action.test.tsx`
- While a ready request is in flight, a second click on the ready button is ignored (exactly one request), but the manual "Refresh game state" button still works independently and triggers a state fetch during the pending action. — `apps/frontend/test/components/game-room-client.action-coordination.test.tsx`
- In the Init phase a non-host viewer (seat 2, host seat 0) sees the guidance text "The host is configuring AI players for this game. Seating updates will appear once the match begins." instead of AI controls. — `apps/frontend/test/components/game-room-view.test.tsx`

#### AI seat management (host, pre-game)
- When the viewer is the host (viewer seat = host seat 0) and the game is in Init, the AI registry (list of AI profiles with name + version and a default name) is fetched on entering the room. — `apps/frontend/test/components/game-room-client.ai-seat-management.test.tsx`
- When the viewer is not the host (seat 1), the AI registry is not fetched (test tolerates at most one call; intent is zero). — `apps/frontend/test/components/game-room-client.ai-seat-management.test.tsx`
- Leaving the room (unmount) while the AI registry fetch is still in flight causes no error or state update when the fetch later resolves. — `apps/frontend/test/components/game-room-client.ai-seat-management.test.tsx`
- Host's AI panel in Init: titled "AI Seats"; summary reads "2 bots · 3/4 seats filled" for 4 total seats, 1 available, 2 AI; "Add AI player" adds a seat using the registry's default profile name (`Tactician`) with no version; each AI seat has a profile selector labelled by 1-based seat number ("Select AI profile for seat 2" for seat index 1) whose option values identify name+version, and choosing `RandomPlayer` 1.0.0 issues an update for seat index 1 with `{name: RandomPlayer, version: 1.0.0}`; "Remove AI from seat 2" issues a remove for seat index 1. — `apps/frontend/test/components/game-room-view.test.tsx`
- Once the game has left Init (Bidding), neither the "AI Seats" panel nor the non-host guidance text is shown, even if AI-seat state is supplied and the viewer is host. — `apps/frontend/test/components/game-room-view.test.tsx`

#### Bidding
- Bidding panel shows a "Bidding" title and a "Your bid" prompt; a "Your turn" badge when `to_act` equals the viewer seat; otherwise a "Waiting" badge naming the seat to act (e.g. Bailey for seat 1). — `apps/frontend/test/components/bidding-panel.test.tsx`
- The bid input (label "Bid value") starts empty and accepts typed digits; the submit button's accessible name reflects the entered value ("Submit bid of 4") and is enabled; submitting calls the bid handler with the numeric value (4, 5). — `apps/frontend/test/components/bidding-panel.test.tsx`, `apps/frontend/test/components/game-room-view.test.tsx`
- Out-of-range bids are clamped on submit rather than rejected: with `min_bid` 2 typing 1 submits 2; with `max_bid` 8 typing 10 submits 8 (the raw text stays in the input and submit stays enabled until clicked). — `apps/frontend/test/components/bidding-panel.test.tsx`
- On blur the bid input is constrained to the valid range: with range 0..8, typing 15 then tabbing away changes the field to 8. — `apps/frontend/test/components/bidding-panel.test.tsx`
- Zero-bid limit: when the viewer's zero bid is locked (the flag saying the player has already bid 0 the maximum allowed consecutive times), submitting 0 shows an alert (role `alert`) containing "maximum number of times" (submission is blocked client-side). — `apps/frontend/test/components/bidding-panel.test.tsx`
- Dealer/last-bidder restriction: when exactly one bid is still outstanding (bids `[2, null, 3, 2]`, hand size 8, viewer seat 1 to act), entering the value that would make the sum of all four bids equal the hand size (1, since 2+1+3+2 = 8) shows an alert containing "Total bids cannot equal" and the bid handler is NOT called; the check applies only to the final bid of the round. — `apps/frontend/test/components/bidding-panel.test.tsx`
- While a bid submission is pending the submit button reads "Submitting" and is disabled. — `apps/frontend/test/components/bidding-panel.test.tsx`
- Once the viewer's own bid is recorded (bids `[5, null, null, null]`, viewer seat 0) the bid input form is no longer rendered. — `apps/frontend/test/components/bidding-panel.test.tsx`
- The bids table lists all four seats, with the viewer's row labelled "You" and the others by name, each placed bid as its number and unplaced bids as "—" (e.g. `[2, 3, null, 1]`); the row of the seat to act is visually highlighted. — `apps/frontend/test/components/bidding-panel.test.tsx`
- End to end in the room: in Bidding with all bids null, viewer seat 0 to act and state version 1, typing 3 and pressing "Submit bid" sends a bid request carrying game id 42, bid 3 and the current version 1 (optimistic-lock version taken from the latest known state). — `apps/frontend/test/components/game-room-client.bid-action.test.tsx`
- The Bidding view shows the phase title "Bidding Round", seat names, and each seat's previous-round result as "Bid N" / "Won N" (previous round bids `[2,3,1,1]`, tricks won `[2,1,0,1]`) together with the caption "Last round's final position" (the previous round's last trick stays on the table during bidding). — `apps/frontend/test/components/game-room-view.test.tsx`

#### Trump selection
- In trump-selection mode the panel shows "Select trump"; one button per entry in the server-provided `allowed_trumps` (e.g. Hearts, Spades, No Trumps, each with an accessible name). — `apps/frontend/test/components/bidding-panel.test.tsx`
- The confirm button is disabled until a trump is chosen; choosing Hearts (♥) then pressing "Confirm" calls the select handler with `HEARTS`. — `apps/frontend/test/components/bidding-panel.test.tsx`
- When the viewer is not the trump selector (cannot select, `to_act` is another seat) the selection form is not rendered at all; only a waiting message for the selecting player is shown. — `apps/frontend/test/components/bidding-panel.test.tsx`

#### Trick play / hand
- With an empty hand the hand area shows "Hand will appear once available."; otherwise each card in the hand is rendered as a button whose accessible name starts with the card code (2H, 3H, 5S, 7C). — `apps/frontend/test/components/player-hand.test.tsx`
- Playable-card gating: only cards in the server-provided `playable` list are enabled; a card held but not in the list (AS, with playable `[2H, KD, QC]`) is a disabled button labelled "not playable"; a "Legal cards:" hint shows the lead suit letter (S) when the viewer holds a card of the lead suit. — `apps/frontend/test/components/game-room-view.test.tsx`
- With card confirmation required (default), clicking a playable card selects it (selection callback receives the card code) and a separate "Play selected card" button submits it (play handler receives `2H`). — `apps/frontend/test/components/game-room-view.test.tsx`, `apps/frontend/test/components/player-hand.test.tsx`
- With card confirmation disabled (user option), there is no "Play selected card" button and clicking a playable card plays it immediately. — `apps/frontend/test/components/game-room-view.test.tsx`
- When it is not the viewer's turn: with confirmation disabled the hand header shows "Waiting for <name>" (Bailey); with confirmation required the play button itself is disabled and reads "Waiting for Bailey". — `apps/frontend/test/components/player-hand.test.tsx`
- When it is the viewer's turn but the table is in the post-trick pause (completed trick still displayed) and the viewer is not the next leader: "Pausing..." is shown in the header (immediate-play mode) or as the disabled play button's text (confirm mode). — `apps/frontend/test/components/player-hand.test.tsx`
- Bids remain visible for every seat during the Trick phase ("Bid 5", "Bid 3" for bids `[2,4,5,3]`). — `apps/frontend/test/components/game-room-view.test.tsx`
- Trick area with no cards played in a Trick phase shows a "Waiting for …" message and "Trick N of M". — `apps/frontend/test/components/trick-area.test.tsx`
- Trick area always renders as a labelled region (role `region` with an aria-label) for: partial trick (2 cards), complete trick (4 cards), Bidding phase with a last trick supplied (last trick shown between rounds), Trick phase with last trick and "show previous round position" on, last trick supplied but hidden because current cards exist and the flag is off, round present (header with trump and total bids), round null in Init (no header), card scale 0.8, and an out-of-range card scale of -1 (clamped, no crash). — `apps/frontend/test/components/trick-area.test.tsx`

#### Scoring / sidebar / score history
- Sidebar shows the game id ("Game 42"), a level-2 heading naming the current phase, a "Turn" label with the active player's name, and all four player names with their total scores (10, 8, 12, 6). — `apps/frontend/test/components/score-sidebar.test.tsx`
- When a round exists the sidebar shows Round, Dealer, Hand size and Trump stats; trump shows the suit name ("Hearts") or "Undeclared" when trump is null. — `apps/frontend/test/components/score-sidebar.test.tsx`
- In the Trick phase the sidebar shows the trick counter as "<trick_no> / <hand_size>" (e.g. "3 / 8"); in non-trick phases (Init, round null) no "N / M" counter is shown. — `apps/frontend/test/components/score-sidebar.test.tsx`
- A sync error passed to the sidebar/view is displayed as its message, with the trace id shown ("traceId: abc123") when present, no trace text when the trace id is absent, and nothing when the error is null. — `apps/frontend/test/components/score-sidebar.test.tsx`, `apps/frontend/test/components/game-room-view.test.tsx`
- The "Show score history" button appears only when a history handler is supplied; clicking calls it once; while history is loading the button is disabled and shows "Opening…" text. — `apps/frontend/test/components/score-sidebar.test.tsx`
- Score history is fetched once when the room view mounts (for the game id), not when the dialog is opened; opening the dialog triggers no refetch and shows a "Score sheet" with one row per completed round ("Round 1"), each seat's bid ("Bid 3") and cumulative scores (17). History round fields: round number, hand size, dealer seat, trump selector seat, trump, four bids, four cumulative scores. — `apps/frontend/test/components/game-room-view.test.tsx`
- Stale history is refreshed on return: if cached history ends at round 4 and the view remounts in Bidding of round 6 (i.e. round 5 completed while away), history is refetched and the cache then contains round 5. — `apps/frontend/test/components/game-room-view.test.tsx`

#### Game over
- If cached history ends at round 7 and the view remounts in GameOver for a game at round 8, history is refetched so the final round (8) is present in the score sheet data. — `apps/frontend/test/components/game-room-view.test.tsx`

#### Manual refresh, realtime updates and error handling in the room
- Manual refresh requests the current game state conditionally, sending the game id and the last known state tag/version (`initial-etag`); on a fresh state the view updates. — `apps/frontend/test/components/game-room-client.manual-refresh.test.tsx`
- A "not modified" refresh result leaves the displayed state unchanged (no cache write, no crash). — `apps/frontend/test/components/game-room-client.manual-refresh.test.tsx`
- A refresh that returns an error result (message, status 500, trace id) displays the error message in the room; a refresh that throws (network failure) does not crash the click handler and displays the thrown message ("Network error"). — `apps/frontend/test/components/game-room-client.manual-refresh.test.tsx`, `apps/frontend/test/components/game-room-client.error-handling.test.tsx`
- A second refresh click while the first refresh is still in flight does not issue a second request (exactly one call before and after the first resolves). — `apps/frontend/test/components/game-room-client.manual-refresh.test.tsx`
- A pushed game-state message with a newer version (Init v1 -> Bidding v2) updates the rendered phase without any manual refresh, including after the viewer's own action (ready) completes. — `apps/frontend/test/components/game-room-client.websocket.test.tsx`
- When the realtime channel delivers an error message (`{type: error, code: INTERNAL_ERROR, message: "Failed to build snapshot"}`), the client automatically falls back to a one-shot state fetch and does not display the stream error; if that fetch succeeds no error is shown; only if the fallback fetch also fails is an error shown, and it is the fetch's message ("HTTP refresh also failed"), not the stream's. — `apps/frontend/test/components/game-room-client.websocket.test.tsx`

#### Degraded / backend-not-ready banner
- When the backend-readiness state is ready the wrapped page content renders and no banner text is shown; when not ready the content is replaced entirely by a banner with "getting things ready" and "starting up" text. — `apps/frontend/test/components/degraded-mode-banner.test.tsx`

#### Hand layout engine (`computeLayout(cards, viewportWidth)` -> top row, bottom row)
- When all cards fit in one row (wide viewport, 2000px) the hand is a single row with suits in canonical order Spades, Hearts, Clubs, Diamonds regardless of input order (`2C 2H 2S 2D` -> `2S 2H 2C 2D`), bottom row empty. — `apps/frontend/test/components/layout-engine.test.ts`
- With one suit void, single-row suit order is rearranged so colours alternate: void hearts `2D 2C 2S` -> `2S 2D 2C`; void clubs `2D 2H 2S` -> `2H 2S 2D`. — `apps/frontend/test/components/layout-engine.test.ts`
- When two rows are needed (narrow viewport, 150px) and S+H vs C+D are balanced (2 cards per suit), top row is spades+hearts only and bottom row is clubs+diamonds. — `apps/frontend/test/components/layout-engine.test.ts`
- If S+H / C+D is unbalanced but S+D / C+H is balanced (S=4, H=4, C=1, D=1 -> 5 vs 5), top row is spades+diamonds, bottom row clubs+hearts. — `apps/frontend/test/components/layout-engine.test.ts`
- If no red/black pairing balances but one suit alone balances the other three (S=6, H=2, C=2, D=2), that suit gets its own row first (`2S 3S 4S 5S 6S 7S`) and the other row puts the odd-colour suit in the middle (`2H 3H 2C 3C 2D 3D`); cards within a suit are in ascending rank. — `apps/frontend/test/components/layout-engine.test.ts`
- If no whole-suit grouping balances (10 spades + 2 hearts), the long suit is split across rows: top row has at least 4 spades, bottom row has at least 2 spades plus the hearts. — `apps/frontend/test/components/layout-engine.test.ts`
- In a split layout (S=9, H=1, C=1, D=3; 14 cards) one row orders suits so colours alternate (spades, hearts, clubs in sequence in either direction). Balance criterion documented in the tests: row sizes differing by at most 2. — `apps/frontend/test/components/layout-engine.test.ts`

#### Admin UI (user search and role management)
- Admin users page renders a search box labelled and placeholdered "Search by email or username"; typing a query (e.g. "alice") issues a user search with that query string and lists each result's display name and email. — `apps/frontend/test/app/admin/users/AdminUsersClient.test.tsx`
- For a result row that is the current user and an admin (id 42 = current user id 42), the "Revoke admin" button is disabled (self-revoke prevented in the UI). — `apps/frontend/test/app/admin/users/AdminUsersClient.test.tsx`
- Revoking admin asks for confirmation; if the server rejects with code `LAST_ADMIN_PROTECTION` (409) an error toast "Cannot revoke the last admin." is shown; with code `CANNOT_REVOKE_OWN_ADMIN` (409) the toast is "You cannot revoke your own admin role." (message chosen by error code, not by the server's message text). — `apps/frontend/test/app/admin/users/AdminUsersClient.test.tsx`

#### Error boundary
- The error boundary renders its children unchanged when nothing throws. — `apps/frontend/components/ErrorBoundary.test.tsx`
- When a child throws during render, the default fallback shows "Something went wrong", the error's message, and "Try again" and "Reload page" buttons; an error with an empty message shows "An unexpected error occurred". — `apps/frontend/components/ErrorBoundary.test.tsx`
- A custom fallback render function, when supplied, receives the error and a reset function and replaces the default fallback. — `apps/frontend/components/ErrorBoundary.test.tsx`
- An `onError` callback is invoked exactly once with the thrown error and info containing a component stack string; the error is also written to the console via the central error logger. — `apps/frontend/components/ErrorBoundary.test.tsx`
- "Try again" clears the boundary's error state so that non-throwing children render again (verified with a remount). — `apps/frontend/components/ErrorBoundary.test.tsx`
- A collapsible "Error details (dev only)" section with the stack trace is shown in development builds and absent in production builds. — `apps/frontend/components/ErrorBoundary.test.tsx`


### From: Frontend hooks, providers, lib

#### Realtime connection lifecycle (provider)
- When authenticated, a connection is opened on mount; state is `connecting` until the client's hello is acknowledged by the server (`hello_ack` with protocol 1 and user id), then `connected`. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- When not authenticated, no connection is created and state stays `disconnected`. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- Incoming messages (any object with a string `type`) are fanned out to registered handlers; a handler registered after the handshake does not see earlier messages; after unregistering it receives nothing further. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- Abnormal close (code 1006) moves state to `reconnecting`; after the scheduled backoff timer fires a new connection is created, hello is re-sent, and on ack state returns to `connected`. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- Explicit `disconnect()` closes the connection and sets state `disconnected`. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- If the realtime-token fetch does not complete before its timeout, it is aborted and a sync error whose message contains "timed out" is exposed. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- If the realtime-token fetch fails with a non-401 status (500), a sync error containing the status code ("500") is exposed. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- If the connection drops while the page is hidden, state still becomes `reconnecting`; the actual reconnect is deferred until the page becomes visible (visibilitychange), then a new connection is made and reaches `connected`. — `apps/frontend/test/providers/web-socket-provider.test.tsx`
- A transport error event on an established connection exposes a sync error containing "Websocket connection error". — `apps/frontend/test/providers/web-socket-provider.test.tsx`

#### Subscription (sync hook)
- After the handshake the hook subscribes to topic `{kind:'game', id:<gameId>}` and reports `connected`. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- Changing the viewed game id does not open a new connection (one connection per visit): a new subscribe is sent for the new game id on the same connection, and the version gate is reset so that a lower version for the new game (v2 after v100 on the old game) is accepted. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- Re-rendering with a new initial state but the same game id sends no additional subscribe and opens no new connection. — `apps/frontend/test/hooks/useGameSync.test.tsx`

#### Version gating of realtime state
- A realtime game-state message with version greater than the cached version replaces the cached state (version, snapshot e.g. `round_no`, viewer hand) and marks its source as realtime. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- A realtime message with version lower than cached (v3 after v5) is ignored entirely (cache deep-equal to before); a later higher one (v6) applies. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- A realtime message with version equal to cached is rejected: duplicate v10 with different content leaves the first v10 content in place. — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- If the cache holds an optimistic state at version 6 and a realtime message arrives also at version 6 with different data, the realtime message is rejected: source stays `optimistic` and the optimistic values are preserved. — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- Missing versions never block: cached version undefined + incoming v5 applies; cached v5 + incoming undefined version applies; both undefined applies. — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- Boundaries: cached 0 -> incoming 1 applies; cached 999999 -> incoming 1000000 applies; cached -1 -> incoming 0 applies. — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- Rapid in-order versions 2,3,4,5 end at v5 with v5 content; after v10, the sequence v5, v7, v12 applies only v12. — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- A game-state message for a different game id than the one being viewed does not change the viewed game's cached state. — `apps/frontend/test/hooks/useGameSync.waitingLongest.scenarios.test.tsx`

#### State refresh over request/response (resync)
- A stream-level `error` message (e.g. code `bad_request`) triggers a full state refetch over request/response. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- A state refetch is also issued on (re)connect; a "not modified" answer leaves the cache alone (relied on by the negative-version test). — `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`
- Manual refresh sends the game id plus the validator (ETag) from the last request/response-sourced state and, on a newer result (v2 over v1), updates the cache. — `apps/frontend/test/hooks/useGameSync.test.tsx`
- Manual refresh answered "not modified" leaves the cached object identical by reference (no re-render churn). — `apps/frontend/test/hooks/useGameSync.test.tsx`
- The conditional-fetch validator is never synthesised from realtime versions: after a realtime v5 the next refresh still sends the validator from the initial fetched state (`"game-1-v1"`). — `apps/frontend/test/hooks/useGameSync.test.tsx`
- A refresh that throws (network error) is exposed as a sync error containing the underlying message. — `apps/frontend/test/hooks/useGameSync.test.tsx`

#### Optimistic updates and reconciliation
- Submitting a bid (seat 1, bid 5, version 1) immediately writes an optimistic state (source `optimistic`) with `bids[1] = 5`; the following realtime state v2 replaces it (source realtime, version 2, `to_act` advanced to 2). — `apps/frontend/test/hooks/useGameRoomMutations.integration.test.tsx`
- If the authoritative state differs from the optimistic guess (server says bid 6, client guessed 5), the authoritative value wins. — `apps/frontend/test/hooks/useGameRoomMutations.integration.test.tsx`
- Selecting trump optimistically sets `round.trump` (e.g. `HEARTS`) with source `optimistic`; realtime v2 then replaces it. — `apps/frontend/test/hooks/useGameRoomMutations.integration.test.tsx`
- Playing a card optimistically appends `[viewerSeat, card]` to the current trick (2 -> 3 entries, `[0,'2H']` last) and removes the card from the viewer's hand (`['2H','KD','QC']` -> `['KD','QC']`); realtime v2 then replaces it. — `apps/frontend/test/hooks/useGameRoomMutations.integration.test.tsx`

#### Rollback on failure
- Bid rejected with a thrown conflict error (409 `CONFLICT`): cache is restored deep-equal to the pre-mutation state and its source is no longer `optimistic`. — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`
- Bid rejected with an error result (400 `VALIDATION_ERROR`): the mutation rejects and the cache is restored to the pre-mutation state. — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`
- Trump selection rejected (403 `FORBIDDEN`, "Not your turn"): trump returns to its previous value (null) and the whole state is restored. — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`
- Card play rejected (400 `INVALID_CARD`) or failing with a network error: current trick and the viewer's hand (`['2H','KD','QC']`) are restored; state deep-equal to before. — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`
- The mutation reports pending while in flight and not pending after it fails. — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`
- A failing mutation when there is no cached state (never present, or removed mid-flight) does not crash and leaves the cache empty (rollback does not resurrect state). — `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`

#### Action dispatch (game room)
- Ready, bid, trump, play and leave requests each carry the game id and the currently cached state version as the expected version (e.g. `{gameId:42, bid:5, version:1}`; ready sends `isReady:true`). — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Mark-ready does nothing when ready-marking is not allowed (not in the pre-game phase). — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Successful bid, trump selection, card play and leave each show a success toast. — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Leaving a game not yet started: realtime connection is disconnected first, the leave request is sent, then navigation to the lobby. — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Leaving an active game (e.g. Bidding) asks for confirmation first; if declined, nothing is disconnected or sent. — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- If the leave request fails, the realtime connection is re-established, no navigation happens, and an error toast is shown. — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`
- Per-action pending flags (e.g. bid pending) are exposed from the underlying mutations. — `apps/frontend/test/hooks/useGameRoomActions.test.tsx`

#### Phase controls derivation
- Bidding controls exist only in Bidding phase, only for a seated viewer, and only while that viewer's bid is still null; they carry the viewer seat, pending flag and `zeroBidLocked` from the server-provided bid constraints. — `apps/frontend/test/hooks/useGameRoomControls.test.tsx`
- Trump controls exist only in TrumpSelect phase for a seated viewer; they carry viewer seat, `toAct`, the allowed trumps list and pending flag; `canSelect` is true only when `to_act` equals the viewer seat, otherwise false with no select handler. — `apps/frontend/test/hooks/useGameRoomControls.test.tsx`
- Play controls exist only in Trick phase for a seated viewer; they carry viewer seat, the server-provided playable cards and pending flag. — `apps/frontend/test/hooks/useGameRoomControls.test.tsx`
- A spectator (no seat) gets no bidding, trump or play controls in any phase. — `apps/frontend/test/hooks/useGameRoomControls.test.tsx`

#### Ready state
- The local "marked ready" flag initialises from the viewer seat's `is_ready` in the snapshot while in the pre-game (Init) phase, and follows later snapshot changes (false -> true). — `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`
- Ready can be marked only by a seated viewer in the Init phase; spectators and any other phase cannot, and the flag is false there even if the snapshot says ready. — `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`
- The flag resets to false when the phase leaves Init; it does not reset while the phase stays Init. — `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`
- A locally set (optimistic) ready flag is not overwritten by a re-render with the same, unchanged snapshot object. — `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`
- The flag can be set true and back to false manually. — `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`


## L. Performance and limits


### From: Errors, HTTP cross-cutting, readiness

#### Health and readiness endpoints
- Liveness probe (`/api/livez`) returns success with `{"status": "alive"}` even when no dependencies are configured. — `apps/backend/tests/suites/routes/healthcheck.rs`
- Public readiness probe (`/api/readyz`) on a service with no dependencies resolved returns 503 with `status: "not_ready"` and `ready: false`; once ready the public body is `status: "ready"`, `ready: true`. — `apps/backend/tests/suites/routes/healthcheck.rs`, `apps/backend/src/readiness/manager.rs`
- Internal readiness diagnostics (`/api/internal/readyz`) when not ready returns 503 with `service: "backend"`, numeric `uptime_seconds`, `state.mode: "startup"`, `state.ready: false`, a `dependencies` array and a `migration` object; when healthy `state.mode: "healthy"`, `state.ready: true`, `migration.completed: true`. — `apps/backend/tests/suites/routes/healthcheck.rs`, `apps/backend/src/readiness/manager.rs`
- A dependency never checked is reported with `status.state: "unknown"`; a disabled one with `status.state: "disabled"` and `status.reason` set to the given reason. Dependency names are `postgres` and `redis`. — `apps/backend/src/readiness/manager.rs`

#### Readiness state machine (modes: startup, healthy, recovering, failed; thresholds: 2 consecutive failures, 2 consecutive successes)
- Initial mode is startup and not ready. — `apps/backend/src/readiness/manager.rs`
- With migrations ok, startup -> healthy (ready) once every dependency has 2 consecutive successful checks. — `apps/backend/src/readiness/manager.rs`
- With migrations ok and only 1 success per dependency the mode stays startup; an explicit "initial resolution succeeded" signal then moves startup -> healthy immediately. — `apps/backend/src/readiness/manager.rs`
- Migration failure -> failed, not ready, permanently: later successful dependency checks do not leave failed. — `apps/backend/src/readiness/manager.rs`
- From healthy, a single dependency failure keeps the mode healthy; the update reports "no transition". — `apps/backend/src/readiness/manager.rs`
- From healthy, the 2nd consecutive failure of one dependency moves to recovering (not ready); that update reports "transitioned". — `apps/backend/src/readiness/manager.rs`
- From recovering, 1 success is not enough (stays recovering); the 2nd consecutive success returns to healthy and ready. — `apps/backend/src/readiness/manager.rs`
- An authoritative-OK signal for a dependency (e.g. a real operation succeeded) bypasses the success threshold: from recovering it returns to healthy immediately and reports a transition. — `apps/backend/src/readiness/manager.rs`
- During startup an authoritative-OK marks that dependency fully healthy, but the mode stays startup while another dependency has only 1 success, until initial resolution is signalled (then healthy). — `apps/backend/src/readiness/manager.rs`
- A disabled optional dependency (the session store/cache) counts as healthy: with it disabled, 2 database successes alone reach healthy. — `apps/backend/src/readiness/manager.rs`
- Disabling a failing optional dependency while recovering returns to healthy immediately and reports a transition. — `apps/backend/src/readiness/manager.rs`
- Disabling the database dependency is ignored: no transition, mode unchanged. — `apps/backend/src/readiness/manager.rs`
- A wake signal sent to the readiness monitor before anything is waiting is buffered: a subsequent wait resolves (within 50 ms). — `apps/backend/src/readiness/manager.rs`

#### Rate limiting
- With a limit of N requests per window (tested N=2 per 1 s, keyed by path), the first N requests return 200 and request N+1 returns 429. — `apps/backend/tests/suites/routes/rate_limiting.rs`
- The limit resets after the window: limit 1 per 10 ms gives 200, then 429 immediately, then 200 again after waiting 25 ms. — `apps/backend/tests/suites/routes/rate_limiting.rs`
- Rate-limited routes include `x-ratelimit-remaining` and `x-ratelimit-limit` headers on successful responses. — `apps/backend/tests/suites/routes/rate_limiting.rs`

#### Security headers
- Every response (API route, health route, root route) carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Strict-Transport-Security: max-age=31536000; includeSubDomains`, `Referrer-Policy: strict-origin-when-cross-origin` (exact values asserted on the API route, presence on the others). — `apps/backend/tests/suites/routes/security_headers.rs`
- `Cache-Control: no-store` is set on `/api/*` responses including the health probe `/api/livez`, and is NOT set on the root path `/`. — `apps/backend/tests/suites/routes/security_headers.rs`


### From: Realtime, persistence adapters, transactions

- Running migrations twice in a row is idempotent: the applied-migration count is unchanged by the second bootstrap, and the resulting pool answers `SELECT 1`. — `apps/backend/tests/suites/adapters/infra_bootstrap.rs`
- (Ignored test) The runtime application database role cannot create tables (owner/app role split): `CREATE TABLE` as the app role fails. — `apps/backend/tests/suites/adapters/infra_bootstrap.rs`
- Test-environment safety guard: a test database name must end in `_test` (`nommie_test`, `my_app_test` accepted; `nommie_prod` rejected with a config error mentioning `_test`). — `packages/db-infra/src/config/db.rs`
- Application state can be built with no database (database handle absent) and with the test database (a transaction can run `SELECT 1`). — `apps/backend/tests/suites/adapters/infra_state.rs`
- Readiness: with migrations reported successful and the database dependency reported OK twice in a row the service is ready; a required dependency reported down twice keeps it not ready; a dependency that fails to connect at startup does not fail startup but is reported `down` with consecutive failures >= 1; a dependency intentionally unconfigured in the test environment is reported `disabled` with a reason and does not block readiness. — `apps/backend/tests/suites/adapters/infra_state.rs`
- Starting in a non-test (production) environment with a required dependency URL missing fails fast with error code `ConfigError`. — `apps/backend/tests/suites/adapters/infra_state.rs`


### From: Frontend hooks, providers, lib

#### Backend readiness / degraded mode (client)
- Starts in the ready state and issues no readiness probe on mount. — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- A reported dependency outage moves ready -> suspect (shown as not ready); a subsequent successful ordinary operation clears suspect back to ready. — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Once in recovery/degraded mode, successful ordinary operations do NOT restore ready (3 reports ignored); only readiness probes do. — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Leaving degraded mode needs 2 consecutive successful readiness probes (GET on the readiness endpoint): after 1 success still not ready, after the 2nd ready. — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Probe sequence fail, fail, ok, ok: not ready after each of the first three, ready after the fourth; exactly 4 probes sent. — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Polling stops on unmount (no further probes after the 1 already sent). — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Probe interval is tiered by time spent degraded; when the first probe success arrives late (400 000 ms in, i.e. in the slowest tier) the backoff clock resets so the confirming probe is scheduled at the fast interval (<= 1 000 ms), not the slow one (30 000 ms). — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`
- Any mutation failing with status 503 / code `SERVICE_UNAVAILABLE` is observed globally and reported as a dependency outage (state becomes not ready). — `apps/frontend/test/providers/backend-readiness-provider.test.tsx`

#### Server-side readiness probe helper
- With no backend URL configured and no (or empty-string) same-origin fallback, the probe resolves `{ready:false, error:'Backend URL not configured'}` without throwing and without any network call. — `apps/frontend/test/lib/server/backend-health.test.ts`
- With only a same-origin fallback, the probe issues GET `<origin>/api/readyz` with an abort signal (timeout) and resolves `{ready:true}` on an ok response. — `apps/frontend/test/lib/server/backend-health.test.ts`


## Intentionally dropped (v2-machinery-only tests)


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- `apps/backend/src/domain/tests_props_consistency.rs` (`prop_rotation_consistency`, `prop_no_duplicate_cards_in_hands`, `prop_no_duplicate_cards_in_trick`): assert only properties of the test generators themselves (plays are in seats leader+i mod 4; four generated hands are disjoint; four trick cards are distinct); no production code exercised. Worth re-expressing against the engine (see GAPS) but nothing to port as-is.
- `apps/backend/src/domain/test_prelude.rs`, `test_gens.rs`, `domain_prop_helpers.rs`, `test_state_helpers.rs`, `mod.rs`: support code only, no tests (generator shapes and case counts recorded at the top of this part).
- `apps/backend/tests/suites/services/domain_prop_tests.proptest-regressions`: orphaned file. Its owner `domain_prop_tests.rs` was split into `domain_prop_tests_{consistency,legality,trick_winner}.rs` and those were later deleted (properties now live in `src/domain/tests_props_*.rs`); persistence is disabled in the proptest config so the seed is never replayed. The edge case it encodes is kept in section A.
- `apps/backend/tests/suites/services/game_round_progression_props.rs` (`test_deterministic_first_trick`): despite its name only re-asserts "four bids -> TrumpSelection" (merged into A); no trick is played.


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- `apps/backend/tests/suites/services/ai_memory.rs`: raw ORM inserts of games/rounds/tricks/plays and shared-transaction open/rollback used as fixtures; card JSON storage format `{"suit":"HEARTS","rank":"ACE"}` and `play_order` column are v2 persistence details.
- `apps/backend/src/ai/registry.rs`: the "constructs with seed" test only checks trait-object typing (Rust Send + Sync coercion); kept as a one-line behavioural item, the typing itself is machinery.
- `apps/backend/src/ai/config.rs`: `test_with_seed` duplicates the seed-only parsing case.


### From: Game services and game routes

- `apps/backend/tests/performance_tests.rs`: test-binary entry point only (module declarations); contains no tests.
- `apps/backend/tests/suites/performance/mod.rs`: a single comment line ("Performance tests (Postgres only)"); contains no tests. The performance suite is empty.
- `apps/backend/tests/suites/services/game.rs`: ORM insert/fetch round-trip of a games row (id > 0, enum columns round-trip); only the default lock version/lobby state rule is kept (section D).
- `apps/backend/tests/suites/routes/snapshot_cache.rs`: cache hit/miss returning the same shared pointer, remove and clear mechanics; in-process cache plumbing. The keying rule is kept (section E).
- `apps/backend/tests/suites/routes/extractor_game_membership.rs` (composition test): repeats the member success case to show three Actix extractors compose; framework plumbing, behaviour already covered in F.
- `apps/backend/tests/suites/routes/extractor_game_id.rs` (happy path echo): extractor echoing the id back; plumbing, validity rules kept in G.


### From: Errors, HTTP cross-cutting, readiness

- `apps/backend/src/extractors/validated_json.rs`: 3 tests of the JSON extractor wrapper's deref, mutable deref and into-inner; framework wrapper ergonomics only.
- `apps/backend/src/errors/tests_error_mapping.rs`: `domain_purity_check` and `constructor_helpers` only check that domain error constructors build the expected enum variants and convert; type plumbing.
- `apps/backend/tests/suites/routes/error_shape.rs`: "malformed error response handling" is a duplicate of the INTERNAL_ERROR 500 shape case.
- `apps/backend/tests/adapters_tests.rs`: harness only, no tests; wires `suites/adapters`.
- `apps/backend/tests/auth_tests.rs`: harness only, no tests; wires `suites/auth` and `suites/authz`.
- `apps/backend/tests/db_txn_tests.rs`: harness only, no tests; wires `suites/db_txn`.
- `apps/backend/tests/routes_tests.rs`: harness only, no tests; wires `suites/routes` (all modules except `trace_span`).
- `apps/backend/tests/services_tests.rs`: harness only, no tests; wires `suites/services`.
- `apps/backend/tests/websocket_tests.rs`: harness only, no tests; wires `suites/websocket`.
- `apps/backend/tests/performance_tests.rs`: harness only, no tests; wires `suites/performance`.
- `apps/backend/tests/trace_span_tests.rs`: harness only, no tests; separate binary for `suites/routes/trace_span.rs` because that test installs its own global log subscriber.
- `apps/backend/tests/commit_policy_tests.rs`: harness only, no tests; separate binary without the shared rollback-on-success test transaction policy, wiring `suites/db_txn/txn_policy_default.rs` and `suites/services/ensure_user_unique_retry_commit.rs` (those need real commits).
- `apps/backend/tests/common/mod.rs`: no tests; installs test logging and the rollback-on-success test transaction policy (switchable by env var), plus the error-shape assertion helpers recorded in section G.
- `apps/backend/src/lib.rs`: no tests; module list and test logging initialisation.
- `apps/backend/src/errors/mod.rs`: no tests; module wiring.


### From: Auth, admission, users, admin

- `apps/backend/tests/suites/adapters/users_sea.rs`: create-user / find-by-id round trip (positive id, username stored, not AI) and find-by-id returning nothing for id 999999999 (two near-identical tests); repository plumbing only.
- `apps/backend/tests/suites/adapters/auth_identities_sea.rs`: updating an identity with unchanged values returns the same id, email and sub; ORM update plumbing with no rule behind it.
- `apps/backend/tests/suites/authz/capability_policy.rs`: third test loops over the same three capabilities for admin and user; duplicate of the two rules kept in F.
- `apps/backend/tests/suites/auth/extractor_auth.rs`: exact Rust `Display` strings of the extractor errors ("Unauthorized", "UnauthorizedInvalidToken"); the 401 outcomes are kept in F.
- `apps/backend/tests/suites/services/ensure_user_unique_retry_commit.rs`: precondition that the test transaction policy is commit-on-success; v2 shared-transaction machinery.
- No `#[cfg(test)]` modules exist under `apps/backend/src/auth/`, `src/authz`, `src/middleware`, `src/extractors`, `src/repos`, `src/services`, `src/state` or `src/routes` (only a test-logging initialiser in `src/lib.rs`).


### From: Realtime, persistence adapters, transactions

- `apps/backend/tests/suites/db_txn/shared_txn.rs`: request extractors (current user, game id) reading through an injected shared test transaction; test-harness transaction sharing only.
- `apps/backend/tests/suites/db_txn/shared_txn_from_req.rs`: shared transaction present/absent in Actix request extensions (same Arc returned); v2 test plumbing.
- `apps/backend/tests/suites/db_txn/with_txn.rs`: test-only "rollback on success" transaction policy (rows never persist under the test policy); harness machinery. The rollback-on-error guarantee is kept in E via `txn_policy_default.rs`.
- `apps/backend/tests/suites/db_txn/with_txn_shared_txn.rs`: writes inside a shared transaction bypass the commit policy and vanish on outer rollback; harness machinery.
- `apps/backend/tests/suites/db_txn/with_txn_active_txns_cancellation.rs`: in-flight transaction counter increments by 1 during a transaction and returns to its prior value when the task is aborted; v2-specific metric counter (could be reconsidered if the rewrite exposes an active-transaction gauge).
- `apps/backend/tests/suites/db_txn/txn_policy_default.rs` (policy part): the transaction policy defaults to commit-on-success and can only be set once (later set is ignored); process-global policy switch is v2 machinery.
- `apps/backend/src/db/shared_pool_cache.rs`: pool cache key equality by (environment, URL) and per-key init mutex serialising two tasks (t1 acquire -> t1 release -> t2 acquire); SeaORM pool cache plumbing.
- `apps/backend/tests/suites/adapters/migration_lock_tests.rs` (`acquire_timeout_distinct`, `release_idempotence`): env-var acquire timeout plumbing and a release test that in fact only releases two distinct guards once each; the behavioural guarantees are captured in E.
- `apps/backend/tests/suites/adapters/infra_state.rs` (Redis specifics): the dependency in the readiness tests is Redis (URL absent/invalid/configured); Redis itself is gone in the rewrite, generic readiness semantics kept in L.
- `apps/backend/tests/suites/adapters/games_sea.rs`, `rounds_sea.rs`, `tricks_sea.rs`, `plays_sea.rs`, `hands_sea.rs`, `scores_sea.rs`, `bids_sea.rs`: "created id > 0 / find-by-id returns same id" round-trip assertions are SeaORM plumbing; their data rules are listed in A and E.
- `apps/backend/tests/suites/websocket/shutdown_tests.rs`: operates on an empty in-process WebSocket registry only; kept as one H line, but it is registry plumbing with no stream-level meaning.


### From: Frontend components and app pages

- `apps/frontend/test/setup/game-room-actions-mock.test.ts`: guard that the Next server-action module is globally mocked by the test setup; mocking mechanics only.
- `apps/frontend/test/components/game-room-client.ai-seat-management.test.tsx` ("adds AI seat"): body only re-asserts that the registry is fetched for the host; no add behaviour is exercised (covered by the registry-fetch item).
- `apps/frontend/test/components/game-room-client.initialization.test.tsx` ("starts in idle state"): identical assertion to "renders with initial data"; merged.
- `apps/frontend/test/app/admin/admin-layout.test.tsx`: the mechanism (Next server layout calling `redirect('/')`, next-auth `auth()` mock) is machinery; the access rule itself is kept in F.


### From: Frontend hooks, providers, lib

- `apps/frontend/lib/http/drain-response.test.ts`: draining a fetch response body (read once if present, no-op if used/absent, swallow read failure and cancel the stream); Node/Next fetch connection-reuse plumbing.
- `apps/frontend/test/setup/game-room-actions-mock.test.ts`: guard that the Next server-actions module is globally mocked by test setup; test-harness machinery only.
- `apps/frontend/test/hooks/useGameSync.test.tsx` (wire detail only): literal WebSocket frame names (`hello`/`hello_ack`/`subscribe`/`ack`) and the separate ws-token HTTP fetch; behaviours kept above in transport-neutral form.


## Gaps: cross-cutting summary (behaviours the rewrite should test that v2 never did)

Engine
- No whole-round or whole-game property: random legal play to completion with invariants (cards conserved, each card played once, tricks won sum to hand size, turn order, score formula, 26 rounds, dealer rotation with wrap-around, hand-size schedule followed).
- Game end is untested: round 26 completing, final totals, winner determination and ties.
- Dealer restriction and zero-bid limit are covered by single examples / a standalone validator; nothing checks that the legal-bid list offered to a seat excludes forbidden values, nor the interaction of the two rules.
- Follow-suit properties run against a test-side copy of the rule, not the production legal-move function.
- No golden vectors for seed derivation or dealing, so shuffle compatibility is not pinned (decide whether compatibility matters; if not, pin the new engine's own vectors).
- Property tests default to 8 cases; the saved regression seed (equal-rank off-suit cards, lead suit == trump suit, neither beats the other) is never replayed.

Player view and privacy
- No test asserts that one seat's hand is absent from another seat's (or a spectator's) view, over request/response or over the stream. Per-phase view contents are shape-checked for Bidding only.

AI
- Conformance is three fixed positions per AI with one seed each: no randomised/full-game legality, no leading or void-in-suit play, no non-dealer bids, no zero-bid-limit history, no unseeded behaviour, no "never panics / structured error" check.
- Memory degradation formula and recency bias are unasserted; the only full AI-vs-AI game test is ignored. Per-move transaction boundaries for AI turns (new design) have no precedent to port.

Lobby and seat lifecycle
- Create, join (incl. full game, already seated, started game), leave (host vs non-host, mid-game), rejoin, spectate, explicit start, list joinable/in-progress/overview, history: no tests at all.
- Ready: un-ready, stale version, non-member, non-lobby game untested. Delete: non-host, started game, cascade untested. AI seats: full/started game, unknown AI name, non-host update/remove, human/empty seat targets untested.

Concurrency and versioning
- Optimistic locking is tested sequentially only: no two-transaction race, no duplicate-submission (same bid/card twice) race, no idempotence test. Missing version returns 400 with no asserted code; malformed version untested. No If-Match header is ever sent despite the file name.

Auth and admission
- Real Google token verification (signature, audience, issuer, expiry, unverified email, missing claims, key rotation) is untested: all tests use a mock verifier.
- Session lifetime, sliding renewal, logout invalidation and the short-lived realtime token are untested. Allowlist pattern matching rules beyond exact email and `*@domain` are untested. Many auth tests skip silently without the session store.
- Spectator role / insufficient-role path is never exercised.

Errors
- Game-rule error codes have asserted strings but no asserted transport status; no test covers the complete code set; client-side code-to-localised-message mapping is untested.

Realtime
- No test drives a real mutation and observes the resulting update; broadcasts and your-turn notifications are injected by hand. Your-turn rules (which seat, not AI, on each turn change) and waiting-game invalidation are untested on the server.
- No disconnect/reconnect/resync sequence test with real state changes in between; no bad/expired token, unknown game or spectator subscribe; no unsubscribe-stops-delivery, heartbeat/timeout, or shutdown with live connections. Most realtime tests pass vacuously without Redis.
- Client: reconnect backoff schedule, give-up after max attempts, resubscribe after reconnect, unmount cleanup, older/equal fetched state versus newer stream state, rollback racing a stream update: all untested.

Waiting games
- Cap of 5 never exercised with more than 5 games; trump-selection and trick-play turns, lobby games awaiting ready, de-duplication untested.

User options and admin
- User options have no tests anywhere. Admin: grant flow in UI, pagination, HTTP-level validation statuses, revoke by non-admin, last-admin protection with two real admins untested.

Frontend
- No room-level tests for trump selection, card play, leave, start, join; no Scoring or GameOver rendering tests; trick area asserts almost nothing. No browser/e2e tests.

Performance and limits
- The performance suite is empty. Production rate limits (auth 5 per 60 s per IP; API 100 per 60 s per IP), body size limit and its error, readiness polling tiers are configured in code but unasserted.

End to end
- No end-to-end flow (sign in, create, join, ready, play a round, score, next round, game over) at any layer above the engine; the engine has one 3-card round example.


## Gaps reported per source group (behaviours with no v2 test)


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- Property tests run only 8 cases each by default, and none of them is a whole-game or whole-round simulation: there is no property over random legal play (e.g. cards conserved, tricks won sum to hand size, sum of scores, turn order) in these files.
- The follow-suit legality properties in `tests_props_legality.rs` run against a test-side copy of the rule, not the production legal-move function; production legal moves are covered only by one void property and four examples.
- Dealer restriction is covered by a single rejection example (hand size 2); no property over hand sizes/bids, and no test that the dealer's legal-bid list (or the bidding snapshot's min/max) excludes the forbidden value. The "legal bids" property only checks the first bidder.
- Zero-bid limit is tested only on the standalone validator against a history; no test in these files that the bid action or legal-bid list enforces it, nor its interaction with the dealer restriction (e.g. dealer whose only remaining legal bid would be 0).
- No test of game end: round 26 completing -> GameOver, winner determination, tie handling, or what happens after the Complete phase (next-round deal) at engine level. GameOver is reached only by assigning the phase directly.
- Dealer rotation is verified only for rounds 1 and 2 (seats 0 and 1); no wrap-around or full 26-round check. No test ties the hand-size schedule to actual round advancement beyond round 2 (12 cards).
- Choosing trump: wrong-phase attempt and the error kind for a non-winner are not asserted (only "is an error"); no test that trump cannot be set twice.
- Playing: no direct assertion that a played card leaves the hand, that the same card cannot be replayed, or that hands are empty at Scoring. `test_complete_trick_advances_phase` uses the same card (2H, 2C) in all four hands, so who wins an all-equal trick is undefined/unasserted.
- "Next leader is the trick winner" has no real property (the property of that name only checks the seat range).
- Scoring: example-based only; no property for the formula; negative/overflow limits of totals not tested.
- Snapshot tests here are for the engine-level snapshot, which exposes the acting seat's playable cards; nothing in these files tests per-viewer hiding of other seats' hands.
- Seed derivation has no golden vectors (only determinism/inequality), and dealing has no golden deal for a fixed seed, so byte-compatibility of shuffles with v2 is not pinned by tests.
- Persistence-level "deterministic dealing" test compares only hand size, dealer and round number, not the dealt cards; the timestamp test allows updated-at to stay equal.
- `tests_game_transition.rs` is dead code (not compiled), so the "no event on unchanged/cleared turn" cases are not actually run in v2.


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- Conformance is 3 fixed positions per AI, one seed each; there is no randomised or full-game legality check, and no check over many seeds.
- The zero-bid streak rule (stated in `docs/ai-player-implementation-guide.md` as part of bid legality) is never exercised by the conformance suite: the scenarios have no game history.
- Bidding legality is checked only for the dealer (last bidder); non-dealer bid range, and bid at hand sizes other than 5, are not checked.
- Play legality is checked only when following suit; leading a trick and being void in the led suit are not checked for every AI.
- Trump legality is checked only via the determinism scenario; no check that a non-winning bidder cannot choose trump.
- The doc requires "never panic" and "legal result or structured error"; the suite only requires success in 3 scenarios, with no error-path or panic test. The doc's "no reliance on global RNG state", "no per-game mutable state" and concurrent-execution safety are untested.
- Unseeded behaviour (seed absent) is not tested for any AI except Strategic's unit tests, which rely on unseeded play being stable.
- Heuristic, RandomPlayer and Tactician have no unit tests of their own (`apps/backend/src/ai/heuristic.rs`, `random.rs`, `tactician.rs`, `trait_def.rs`, `memory.rs`, `mod.rs` contain no tests); Tactician is the default AI for add-AI but the default is never asserted.
- Memory degradation internals are implemented but not asserted: exact-recall probability = level/100 x (0.5 + 0.5 x rank importance) x recency boost, capped at 1; importance A 1.0, K 0.95, Q 0.85, J 0.75, 10 0.6, 9 0.5, 8 0.45, 7 and below 0.4; otherwise suit-only with probability level/100 x 0.7 x boost; otherwise rank-category if level > 30, else forgotten; one RNG stream seeded once per call and consumed in trick then play order; unseeded uses OS entropy.
- Recency bias (`memory_recency` config flag; 1.1x boost for the last 3 completed tricks, none for older) is never tested: every memory test passes recency off.
- Out-of-range memory levels (negative or above 100) map to Full in code; untested.
- Malformed AI config JSON falls back to an empty config in code; untested.
- The current in-progress trick being excluded from memory is stated in code comments only; no test has an incomplete trick.
- The only full AI-vs-AI game test is marked ignored, so game completion by AI auto-play (26 rounds) is not verified in normal runs here.
- AI seat endpoints: no tests for stale version, adding an AI to a full or already-started game, unknown registry name, update/remove of a human or empty seat, remove with an explicit seat, non-host update/remove (only non-host add is tested), or non-member/unauthenticated access.
- Several Reckoner tests assert only weak bounds (final bid >= 3; <= hand size; conditional on mode) and two Strategic tests assert only "a card from the hand" or "bid in 0..=13".
- `packages/ai-simulator` has no tests (no `#[test]` or `#[cfg(test)]` anywhere in the package).


### From: Game services and game routes

- No If-Match header test exists at all: missing/stale/malformed If-Match are untested; version checks are only tested via the JSON body, and a malformed (non-integer/negative) version is untested. Missing version is untested for trump and play; the 400 for missing version asserts no error code.
- Ready endpoint: stale or missing version, un-readying (`is_ready: false`), non-member caller, and ready in a non-lobby game are untested here. Version bump/returned version after ready and delete is not asserted.
- Delete: non-host caller, deleting a started game, and cascade of dependent rows are untested here.
- Snapshot caching tests never involve hands or two viewers: nothing in these files asserts that one viewer's hand is hidden from another, nor that a cached entry is invalidated after a mutation (only that keys differ by version). Snapshot contents are only shape-checked for Bidding; trump-selection, trick-play, scoring and completed phase snapshots are not checked. Snapshot access by a non-member or unauthenticated caller is untested here.
- Waiting-longest: the cap of 5 is never exercised with more than 5 qualifying games; trump-selection and trick-play turns, lobby games awaiting ready, and spectator memberships are untested.
- Engine via services: following suit, trick winner determination, trump beating lead suit, out-of-turn card play, card not in hand (distinct from replay), bid above hand size, trump choice of "no trump", and winner determination at game end are not tested in these files (tricks are inserted directly rather than played).
- "Different seeds produce different deals" is named but not asserted (no hand comparison); seed determinism is not asserted.
- Role checks: no non-Player (spectator) membership is ever created, so the 403 `INSUFFICIENT_ROLE` path is unexercised.
- Display-name endpoint is called without authentication; whether that is intended access policy is not asserted either way.


### From: Errors, HTTP cross-cutting, readiness

- Production rate limits are configured (auth endpoints 5 requests per 60 s per client IP; general API 100 per 60 s per client IP; health exempt, per `apps/backend/src/middleware/rate_limit.rs`) but no test asserts those numbers, the per-IP keying, the health exemption, or the 429 response body shape; the tests use synthetic limits keyed by path.
- Request body size limit and the PAYLOAD_TOO_LARGE error ("Payload too large. Maximum size is NMB.", built in `apps/backend/src/main.rs`) have no test in these files.
- No ETag parsing / If-Match / If-None-Match tests in `apps/backend/src/http/etag.rs` (format generation only); precondition handling is in `handler_games_if_match.rs`, outside this part.
- HTTP status for the game-rule codes (INVALID_BID, MUST_FOLLOW_SUIT, CARD_NOT_IN_HAND, OUT_OF_TURN, PHASE_MISMATCH, PARSE_CARD, INVALID_SEAT, GAME_NOT_FOUND, NOT_A_MEMBER, INSUFFICIENT_ROLE, PRECONDITION_REQUIRED, INVALID_HEADER, FORBIDDEN_USER_NOT_FOUND) is not asserted in these files; only their strings are.
- The uniqueness test lists 36 codes by hand and omits several that exist (e.g. INVALID_SEAT, INVALID_BID, MUST_FOLLOW_SUIT, OUT_OF_TURN, PHASE_MISMATCH, PLAYER_NOT_FOUND); the strings test omits others (SEAT_TAKEN, UNIQUE_EMAIL, OPTIMISTIC_LOCK, CONFLICT, USER_NOT_FOUND, DB_TIMEOUT, DATA_CORRUPTION, INTERNAL_ERROR). No test covers the full code set.
- The `title` field's content and the exact `type` suffix (code appended to the base URL) are not asserted, only presence and URL prefix.
- 403, 422, 429, 500 and 504 responses have no header rules asserted by the shared helper (beyond the unit test that 504 has no Retry-After).
- Readiness: the ready (200) HTTP responses of `/api/readyz` and `/api/internal/readyz` are not tested over HTTP (only JSON shape at manager level); the database dependency failing twice, failures of both dependencies, and a non-consecutive failure pattern (fail, ok, fail) are not tested; monitor poll/backoff intervals (1 s startup, 1 s to 30 s recovery) are untested here.
- Rate-limit test for window reset relies on real sleeping (25 ms); no test of `Retry-After` on 429.
- AI conformance covers one bidding, one play and one trump scenario per AI; no conformance check for leading a trick, void-in-led-suit, zero-bid limit, or unseeded behaviour.


### From: Auth, admission, users, admin

- Real Google token verification is never tested: every login test uses a mock verifier that returns fixed claims. Bad signature, wrong audience, wrong issuer, expired token, unverified email, missing or empty `sub`/`email`, and signing-key rotation retry have no tests (the code in `apps/backend/src/auth/google.rs` handles them, mapping failures to "Invalid or expired Google ID token").
- Session lifetime is untested: 24 h TTL (86400 s) sliding on each authenticated request, 90 s realtime-token TTL that does not slide, and expiry behaviour exist only in `apps/backend/src/auth/session.rs` and `docs/auth.md`.
- Logout is only checked to return 200 without a cookie; nothing asserts that an existing session stops working after logout.
- Several login/admission tests return early without asserting when the session store is unavailable (login answers 503), and three session tests are skipped when the store is not configured, so their assertions may never have run in some environments.
- Allowlist pattern syntax is barely covered: only exact emails and the single form `*@example.test` appear. No tests for wildcard matching rules (other wildcard positions, sub-domains, case of the domain part), nor a restricted-mode login that is admitted purely by a wildcard at HTTP level; the wildcard service tests run under whatever mode the environment gives.
- Email change for a returning user (same sub, new email) is only covered by the pre-login check; nothing asserts what login itself does (whether the stored identity email is updated).
- Username when the Google `name` claim is absent is not asserted (several tests log in with no name but check only success).
- Pre-login check in open mode, and with an invalid/missing email, is not tested.
- Admin search over HTTP: status codes for a missing `q`, an out-of-range `limit` or a bad cursor are not tested (only the validation kinds at service level); case-insensitivity of matching, tie-break on equal creation time, and `display_name` falling back to email when there is no username are not tested.
- Admin HTTP: revoke success, grant/revoke by a non-admin (403) and unauthenticated grant/revoke are not tested at route level; the audit record for a not-found target and the `reason` supplied through the HTTP body are not tested.
- The audit result `rejected` for last-admin protection relies on a set-up where the acting principal is not an admin in storage; no test covers two real admins reduced to one.
- Capability checks are only tested as a pure function; no endpoint is shown to depend on `ManageUserRoles` or `ViewSystemStatus` specifically.
- User options (defaults and validation) are not covered by any of the assigned files.
- Frontend: nothing in the assigned file tests session/JWT claims, token refresh or lifetime; only the presence check of the Google `id_token`.


### From: Realtime, persistence adapters, transactions

- Every WebSocket test except the three registry tests returns early (passes vacuously) when Redis is not configured; the realtime suite may not have been exercised in every environment.
- No test drives a real mutation (bid, play, ready, join) and then observes the resulting realtime update; broadcasts are simulated by calling the registry directly, so "which mutations broadcast" is unverified here.
- Per-viewer privacy on the stream is not asserted: tests only check that `viewer` and `game` keys exist, never that one viewer's hand is absent from another viewer's snapshot, nor that the snapshot `version` equals the game version.
- Your-turn trigger rules are untested in these files: tests inject the notification by hand, so "sent to the seat whose turn it is", "not sent for AI seats", "sent on each turn change" have no coverage here.
- `long_wait_invalidated` (named in `docs/websocket-design.md`) has no test in these files.
- No test for connecting with a missing, invalid or expired token, for subscribing to a non-existent game, or for a spectator (non-seated) subscription; only "authenticated non-member -> forbidden" is covered.
- No test that unsubscribe actually stops delivery, that a single connection can hold several subscriptions, or that a stale/out-of-order version is handled.
- Shutdown with live connections (close frames/codes sent to clients) is untested; no close code is asserted anywhere (tests only observe that the stream ends). Heartbeat ping/timeout and the `service_unavailable` error frame described in the design doc are untested.
- Optimistic locking is only tested with sequential updates inside one transaction; no test of two concurrent transactions racing on the same version.
- No adapter test for cascade delete of rounds/bids/tricks/plays/scores/memberships when a game is deleted, nor for membership uniqueness (one seat per game position, one membership per user per game) in the assigned files.
- No tests exist under `apps/backend/src/ws/`, in `apps/backend/src/db/txn.rs`, or in `packages/backend-test-support`, `packages/migration`, `apps/migration-cli` (grep found none).


### From: Frontend components and app pages

- Ready action: these component tests assert only (game id, ready=true); the version argument sent with ready is not asserted here (only the bid test asserts the version, 1).
- No component test for un-readying, leaving a game, starting a game, joining, spectating or rejoining from the room UI.
- No end-to-end room test for trump selection or card play requests (payload and version); only the panel/hand callbacks are tested in isolation.
- AI seat add/update/remove from the room: only the view callbacks are tested; no test that requests carry the game id/version, and no test of disabled states (`canAdd` false, no free seats, pending).
- Scoring phase and GameOver screens have no rendering tests (no assertion on round scores, winner display or final standings); a scoring fixture exists (`round_scores [12,-3,-5,4]`) but is unused in these files.
- The legal-card hint relies on the server's `playable` list only; no test that the client derives follow-suit itself, and the fixture is inconsistent with follow-suit (lead AS, viewer holds AS, AS not playable).
- Trace id display in the room-level error test is not actually asserted ("displays error messages with traceId" checks the message only); trace id rendering is asserted only at sidebar/view level.
- Trick area tests assert little beyond "region with aria-label renders"; which cards/seats/winner are displayed, last-trick vs current-trick choice, and card-scale clamping bounds are not verified.
- Layout engine: the "group blacks / group reds" step has a test with an empty body (no assertions); exact output is asserted only for the one-row and 3+1 cases.
- Ready-state reset on phase change has no final assertion (only that the phase changes).
- Zero-bid lock test does not assert that the bid handler was not called; max consecutive-zero count is not expressed in these tests.
- Admin UI: grant-admin flow, pagination (`next_cursor`), search debounce/minimum length, and successful revoke are not tested.
- Degraded banner: no test of recovery transition (not ready -> ready).


### From: Frontend hooks, providers, lib

- Reconnect backoff numbers are not asserted by any test. Source (`lib/providers/web-socket-provider.tsx`) has: initial delay 1 000 ms, doubling per attempt, cap 30 000 ms, max 10 attempts then `disconnected` with "Failed to reconnect after 10 attempts.", token fetch timeout 10 000 ms, handshake timeout 10 000 ms, delay reset to 1 000 ms on successful handshake; reconnect also resumes on `online`. Only "one timer tick then reconnect" is tested.
- Readiness tier constants are not asserted except "<= 1 000 ms after reset". Source: probe timeout 1 000 ms; 1 000 ms interval for the first 30 000 ms, 5 000 ms until 300 000 ms, then 30 000 ms; success threshold 2.
- No test for: giving up after the max reconnect attempts; handshake timeout; 401 on token fetch (only non-401 is tested); resubscribe to the game topic after a reconnect; unsubscribe/cleanup on unmount of the sync hook or provider; protocol-version mismatch in the handshake.
- Version handling for request/response-sourced state is only tested for "newer applies" and "not modified"; an older or equal fetched state versus a newer cached/realtime state is not tested. Source gate (`hooks/useGameSync.ts`) rejects only when both versions are defined and cached >= incoming.
- No test of what the client does on a version-conflict response beyond rollback (no assertion of automatic refetch or retry, nor of conflict-specific messaging).
- Rollback when a realtime update lands between the optimistic write and the failure (rollback overwriting newer authoritative state) is not tested.
- Ready-mutation optimistic update/rollback is not tested at hook level (only bid, trump, play).
- Waiting-list cache: pool cap of 5 and de-duplication, `isCompleteFromServer=false` when exactly 5 are returned, refetch failure handling, and removal of the current game from navigation are not tested in these files.
- Error parsing: no code-to-localised-message mapping is tested here (messages are passed through from the server `detail`); `NETWORK_ERROR` detection is tested only for the literal message `fetch failed`.
- No Playwright/Cypress/e2e directory or config exists under `apps/frontend`; no other `*.test`/`*.spec` files exist outside those listed here and those assigned to other agents.


## Test counts per file


### From: Game domain (in-source engine tests, round progression, first-trick leader)

- `apps/backend/src/domain/tests_bidding.rs`: 4 tests
- `apps/backend/src/domain/tests_consecutive_zeros.rs`: 9 tests
- `apps/backend/src/domain/tests_conversions.rs`: 2 tests
- `apps/backend/src/domain/tests_domain_consistency.rs`: 4 tests
- `apps/backend/src/domain/tests_domain_dealing.rs`: 12 tests
- `apps/backend/src/domain/tests_game_transition.rs`: 5 tests (orphaned, not compiled)
- `apps/backend/src/domain/tests_integration.rs`: 1 test
- `apps/backend/src/domain/tests_props_bidding.rs`: 10 tests (4 properties + 6 example tests)
- `apps/backend/src/domain/tests_props_consistency.rs`: 4 tests (4 properties)
- `apps/backend/src/domain/tests_props_legality.rs`: 3 tests (3 properties)
- `apps/backend/src/domain/tests_props_trick_winner.rs`: 4 tests (4 properties)
- `apps/backend/src/domain/tests_props_tricks.rs`: 12 tests (3 properties + 9 example tests)
- `apps/backend/src/domain/tests_scoring.rs`: 5 tests
- `apps/backend/src/domain/tests_snapshot_phases.rs`: 7 tests
- `apps/backend/src/domain/tests_tricks.rs`: 7 tests
- `apps/backend/src/domain/cards_logic.rs`: 7 tests
- `apps/backend/src/domain/cards_parsing.rs`: 4 tests
- `apps/backend/src/domain/cards_serde.rs`: 3 tests
- `apps/backend/src/domain/dealing.rs`: 6 tests
- `apps/backend/src/domain/game_transition.rs`: 4 tests
- `apps/backend/src/domain/rules.rs`: 2 tests
- `apps/backend/src/domain/seed_derivation.rs`: 5 tests
- `apps/backend/src/domain/mod.rs`: 0 tests (module declarations only)
- `apps/backend/src/domain/test_prelude.rs`, `test_gens.rs`, `domain_prop_helpers.rs`, `test_state_helpers.rs`: 0 tests (support)
- `apps/backend/tests/suites/services/game_round_progression_props.rs`: 9 tests (no proptest despite the name)
- `apps/backend/tests/suites/services/test_first_trick_leader.rs`: 2 tests
- `apps/backend/tests/suites/services/domain_prop_tests.proptest-regressions`: 0 tests (1 saved seed, orphaned)
- Total: 131 test functions (126 compiled + 5 orphaned), of which 18 are proptest properties


### From: AI (conformance, AI unit tests, memory, AI seat endpoints)

- `apps/backend/tests/ai_conformance.rs`: 1 test (5 checks x 5 registered AIs inside it)
- `apps/backend/src/ai/config.rs`: 6 tests
- `apps/backend/src/ai/registry.rs`: 3 tests
- `apps/backend/src/ai/reckoner.rs`: 22 tests
- `apps/backend/src/ai/strategic.rs`: 14 tests
- `apps/backend/src/ai/heuristic.rs`, `memory.rs`, `mod.rs`, `random.rs`, `tactician.rs`, `trait_def.rs`: 0 tests
- `apps/backend/src/domain/round_memory.rs`: 4 tests
- `apps/backend/tests/suites/services/ai_memory.rs`: 5 tests
- `apps/backend/tests/suites/services/ai_memory_degradation.rs`: 3 tests
- `apps/backend/tests/suites/services/game_flow_ai.rs`: 1 test (marked ignored)
- `apps/backend/tests/suites/routes/handler_games_ai.rs`: 6 tests
- `packages/ai-simulator`: 0 tests


### From: Game services and game routes

- `apps/backend/tests/performance_tests.rs`: 0 tests
- `apps/backend/tests/suites/performance/mod.rs`: 0 tests
- `apps/backend/tests/suites/services/game.rs`: 1 test
- `apps/backend/tests/suites/services/game_flow_happy_paths.rs`: 7 tests
- `apps/backend/tests/suites/services/game_flow_validations.rs`: 8 tests
- `apps/backend/tests/suites/services/game_state_loading.rs`: 8 tests
- `apps/backend/tests/suites/services/games_snapshot.rs`: 4 tests
- `apps/backend/tests/suites/services/games_snapshot_caching.rs`: 6 tests
- `apps/backend/tests/suites/services/player_view.rs`: 3 tests
- `apps/backend/tests/suites/services/services_players.rs`: 6 tests
- `apps/backend/tests/suites/services/domain_error_mapping.rs`: 2 tests
- `apps/backend/tests/suites/services/game_waiting_longest.rs`: 8 tests
- `apps/backend/tests/suites/routes/handler_games_bid.rs`: 2 tests
- `apps/backend/tests/suites/routes/handler_games_ready.rs`: 2 tests
- `apps/backend/tests/suites/routes/handler_games_if_match.rs`: 10 tests
- `apps/backend/tests/suites/routes/handler_players.rs`: 5 tests
- `apps/backend/tests/suites/routes/snapshot_cache.rs`: 6 tests
- `apps/backend/tests/suites/routes/extractor_game_id.rs`: 5 tests
- `apps/backend/tests/suites/routes/extractor_game_membership.rs`: 5 tests
- `apps/backend/tests/suites/routes/extractor_game_membership_roles.rs`: 2 tests
- Total: 90 tests; no property tests.


### From: Errors, HTTP cross-cutting, readiness

- `apps/backend/src/error.rs`: 7 tests
- `apps/backend/src/errors/error_code.rs`: 2 tests
- `apps/backend/src/errors/tests_error_codes_unique.rs`: 1 test
- `apps/backend/src/errors/tests_error_mapping.rs`: 6 tests
- `apps/backend/src/errors/mod.rs`: 0 tests
- `apps/backend/src/extractors/validated_json.rs`: 6 tests
- `apps/backend/src/http/etag.rs`: 1 test (plus 1 doc example with the same assertion)
- `apps/backend/src/logging/pii.rs`: 7 tests
- `apps/backend/src/trace_ctx.rs`: 3 tests
- `apps/backend/src/lib.rs`: 0 tests
- `apps/backend/src/readiness/manager.rs`: 17 tests
- `apps/backend/tests/suites/routes/error_mappings.rs`: 11 tests
- `apps/backend/tests/suites/routes/error_shape.rs`: 10 tests
- `apps/backend/tests/suites/routes/validated_json.rs`: 6 tests
- `apps/backend/tests/suites/routes/healthcheck.rs`: 2 tests
- `apps/backend/tests/suites/routes/rate_limiting.rs`: 3 tests
- `apps/backend/tests/suites/routes/security_headers.rs`: 3 tests
- `apps/backend/tests/suites/routes/trace_span.rs`: 1 test
- `apps/backend/tests/ai_conformance.rs`: 1 test (top-level file not named in the assignment but present in tests/; contains a real test, so covered here; may overlap with the AI part)
- `apps/backend/tests/adapters_tests.rs`, `auth_tests.rs`, `db_txn_tests.rs`, `routes_tests.rs`, `services_tests.rs`, `websocket_tests.rs`, `performance_tests.rs`, `trace_span_tests.rs`, `commit_policy_tests.rs`: 0 tests each (harness wiring)
- `apps/backend/tests/common/mod.rs`: 0 tests (helpers)
- Total: 87 tests (86 excluding `ai_conformance.rs`); no property tests in these files.


### From: Auth, admission, users, admin

- `apps/backend/tests/suites/auth/admission.rs`: 13 tests
- `apps/backend/tests/suites/auth/check_allowlist.rs`: 5 tests
- `apps/backend/tests/suites/auth/extractor_auth.rs`: 4 tests
- `apps/backend/tests/suites/auth/login.rs`: 5 tests
- `apps/backend/tests/suites/authz/capability_policy.rs`: 3 tests
- `apps/backend/tests/suites/routes/extractor_admin_principal.rs`: 3 tests
- `apps/backend/tests/suites/routes/extractor_current_user_db.rs`: 3 tests
- `apps/backend/tests/suites/routes/handler_admin_users.rs`: 5 tests
- `apps/backend/tests/suites/routes/handler_user_me.rs`: 3 tests
- `apps/backend/tests/suites/services/services_users.rs`: 13 tests
- `apps/backend/tests/suites/services/admin_audit.rs`: 5 tests
- `apps/backend/tests/suites/services/admin_search.rs`: 11 tests
- `apps/backend/tests/suites/services/admin_service.rs`: 8 tests
- `apps/backend/tests/suites/services/ensure_user_unique_retry_commit.rs`: 1 test
- `apps/backend/tests/suites/adapters/users_sea.rs`: 3 tests
- `apps/backend/tests/suites/adapters/auth_identities_sea.rs`: 5 tests
- `apps/frontend/auth.jwt.test.ts`: 3 tests
- `apps/backend/src/auth/` and other in-source modules in scope: 0 tests


### From: Realtime, persistence adapters, transactions

- `apps/backend/tests/suites/websocket/broadcast_tests.rs`: 2 tests
- `apps/backend/tests/suites/websocket/connection_tests.rs`: 3 tests
- `apps/backend/tests/suites/websocket/error_handling_tests.rs`: 4 tests
- `apps/backend/tests/suites/websocket/reconnect_tests.rs`: 2 tests
- `apps/backend/tests/suites/websocket/shutdown_tests.rs`: 3 tests
- `apps/backend/tests/suites/websocket/yourturn_tests.rs`: 3 tests
- `apps/backend/tests/suites/adapters/bids_sea.rs`: 7 tests
- `apps/backend/tests/suites/adapters/bids_sea_simple.rs`: 1 test
- `apps/backend/tests/suites/adapters/db_bootstrap_contention.rs`: 1 test
- `apps/backend/tests/suites/adapters/games_sea.rs`: 11 tests
- `apps/backend/tests/suites/adapters/hands_sea.rs`: 5 tests
- `apps/backend/tests/suites/adapters/infra_bootstrap.rs`: 3 tests (1 `#[ignore]`)
- `apps/backend/tests/suites/adapters/infra_state.rs`: 6 tests
- `apps/backend/tests/suites/adapters/memberships_sea.rs`: 2 tests
- `apps/backend/tests/suites/adapters/migration_lock_tests.rs`: 6 tests
- `apps/backend/tests/suites/adapters/optimistic_lock_repo_tests.rs`: 3 tests
- `apps/backend/tests/suites/adapters/players_sea.rs`: 5 tests
- `apps/backend/tests/suites/adapters/plays_sea.rs`: 6 tests
- `apps/backend/tests/suites/adapters/rounds_sea.rs`: 7 tests
- `apps/backend/tests/suites/adapters/scores_sea.rs`: 6 tests
- `apps/backend/tests/suites/adapters/tricks_sea.rs`: 5 tests
- `apps/backend/tests/suites/db_txn/shared_txn.rs`: 2 tests
- `apps/backend/tests/suites/db_txn/shared_txn_from_req.rs`: 2 tests
- `apps/backend/tests/suites/db_txn/txn_policy_default.rs`: 3 tests
- `apps/backend/tests/suites/db_txn/with_txn.rs`: 2 tests
- `apps/backend/tests/suites/db_txn/with_txn_active_txns_cancellation.rs`: 1 test
- `apps/backend/tests/suites/db_txn/with_txn_shared_txn.rs`: 1 test
- `apps/backend/src/db/mod.rs`: 2 tests
- `apps/backend/src/db/shared_pool_cache.rs`: 2 tests
- `apps/backend/src/db/txn.rs`: 0 tests
- `packages/db-infra/src/config/db.rs`: 2 tests
- `apps/backend/src/ws/`, `packages/backend-test-support`, `packages/migration`, `apps/migration-cli`: 0 tests


### From: Frontend components and app pages

- `apps/frontend/test/components/bidding-panel.test.tsx`: 19 tests
- `apps/frontend/test/components/degraded-mode-banner.test.tsx`: 2 tests
- `apps/frontend/test/components/game-room-client.action-coordination.test.tsx`: 2 tests
- `apps/frontend/test/components/game-room-client.ai-seat-management.test.tsx`: 4 tests
- `apps/frontend/test/components/game-room-client.bid-action.test.tsx`: 1 test
- `apps/frontend/test/components/game-room-client.error-handling.test.tsx`: 2 tests
- `apps/frontend/test/components/game-room-client.initialization.test.tsx`: 2 tests
- `apps/frontend/test/components/game-room-client.manual-refresh.test.tsx`: 4 tests
- `apps/frontend/test/components/game-room-client.ready-action.test.tsx`: 4 tests
- `apps/frontend/test/components/game-room-client.websocket.test.tsx`: 5 tests
- `apps/frontend/test/components/game-room-view.test.tsx`: 13 tests
- `apps/frontend/test/components/layout-engine.test.ts`: 8 tests (1 with an empty body)
- `apps/frontend/test/components/player-hand.test.tsx`: 7 tests
- `apps/frontend/test/components/score-sidebar.test.tsx`: 15 tests
- `apps/frontend/test/components/trick-area.test.tsx`: 12 tests
- `apps/frontend/test/app/admin/admin-layout.test.tsx`: 4 tests
- `apps/frontend/test/app/admin/users/AdminUsersClient.test.tsx`: 5 tests
- `apps/frontend/components/ErrorBoundary.test.tsx`: 9 tests
- `apps/frontend/test/setup/game-room-actions-mock.test.ts`: 1 test (dropped)
- `apps/frontend/test/setup/{game-room-client-mocks.ts,game-room-client-helpers.ts,phase-factories.ts,state-factories.ts,mock-websocket.ts,test-constants.ts,waitingLongest-cache-scenarios.ts}`, `apps/frontend/test/utils.tsx`, `apps/frontend/test/mocks/*`: 0 tests (support code)


### From: Frontend hooks, providers, lib

- `apps/frontend/test/hooks/useGameSync.test.tsx`: 12 tests
- `apps/frontend/test/hooks/useGameSync.version-conflicts.test.tsx`: 10 tests
- `apps/frontend/test/hooks/useGameSync.waitingLongest.cache-scenarios.test.tsx`: 7 tests (7 table rows)
- `apps/frontend/test/hooks/useGameSync.waitingLongest.scenarios.test.tsx`: 5 tests (5 table rows)
- `apps/frontend/test/hooks/useGameRoomActions.test.tsx`: 15 tests
- `apps/frontend/test/hooks/useGameRoomControls.test.tsx`: 15 tests
- `apps/frontend/test/hooks/useGameRoomMutations.integration.test.tsx`: 4 tests
- `apps/frontend/test/hooks/useGameRoomMutations.rollback.test.tsx`: 8 tests
- `apps/frontend/test/hooks/useGameRoomReadyState.test.tsx`: 11 tests
- `apps/frontend/test/providers/web-socket-provider.test.tsx`: 9 tests
- `apps/frontend/test/providers/backend-readiness-provider.test.tsx`: 8 tests
- `apps/frontend/test/lib/lw-cache.test.ts`: 11 tests
- `apps/frontend/test/lib/game-snapshot.test.ts`: 4 tests
- `apps/frontend/test/lib/server/backend-health.test.ts`: 3 tests
- `apps/frontend/lib/api/action-helpers.test.ts`: 9 tests
- `apps/frontend/lib/api/error-parsing.test.ts`: 10 tests
- `apps/frontend/lib/http/drain-response.test.ts`: 4 tests
- `apps/frontend/test/setup/game-room-actions-mock.test.ts`: 1 test
- Total: 146 tests


## Counts per area

Test functions / cases by source group (static count; property tests counted individually):

| Source group | Tests | Notes |
|---|---|---|
| Game domain (in-source + round progression + first-trick leader) | 131 | 18 properties; 5 tests in an orphaned, uncompiled file |
| AI | 65 | 1 conformance test covering 5 AIs; 1 ignored full-game test |
| Game services and game routes | 90 | performance suite: 0 |
| Errors, HTTP cross-cutting, readiness | 86 | excludes the conformance test counted under AI |
| Auth, admission, users, admin (backend) | 90 | plus 3 frontend tests in `apps/frontend/auth.jwt.test.ts` |
| Realtime, adapters, transactions | 108 | websocket 17, adapters 74, db_txn 11, in-source db 6 |
| Backend total | about 570 | |
| Frontend components and app pages | 118 | plus 1 mock-guard test (dropped) |
| Frontend hooks, providers, lib | 145 | includes 12 table-driven scenario rows |
| Frontend total | about 267 | includes `auth.jwt.test.ts` (3) and the mock guard (1) |

Checklist items per section in this file (bullets, after merging near-duplicate tests):

| Section | Items |
|---|---|
| A. Engine rules | 117 |
| B. Player view / snapshot | 19 |
| C. AI | 61 |
| D. Lobby and seat lifecycle | 16 |
| E. Concurrency and versioning | 29 |
| F. Auth and admission | 59 |
| G. Errors | 88 |
| H. Realtime | 17 |
| I. Waiting games | 27 |
| J. User options and admin | 27 (admin only) |
| K. Frontend behaviours | 121 |
| L. Performance and limits | 38 |
| Intentionally dropped | 52 entries |
| Gaps (detailed) | 98 entries |
