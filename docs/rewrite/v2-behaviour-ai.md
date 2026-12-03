# nommie-v2 AI behaviour specification (extracted by reading source only)

Status of this document: everything below was obtained by reading source files. Nothing was built, run, tested or simulated. Statements are marked **[inference]** where they are a consequence worked out by hand from the formulae rather than something the code states directly; all other statements are direct readings of the code at the cited lines.

Abbreviations for paths (all relative to the v2 repo root):

| Abbrev. | Path |
|---|---|
| `S` | `apps/backend/src/ai/strategic.rs` |
| `R` | `apps/backend/src/ai/reckoner.rs` |
| `T` | `apps/backend/src/ai/tactician.rs` |
| `H` | `apps/backend/src/ai/heuristic.rs` |
| `RND` | `apps/backend/src/ai/random.rs` |
| `MEM` | `apps/backend/src/ai/memory.rs` |
| `REG` | `apps/backend/src/ai/registry.rs` |
| `CFG` | `apps/backend/src/ai/config.rs` |
| `PV` | `apps/backend/src/domain/player_view.rs` |
| `GC` | `apps/backend/src/domain/game_context.rs` |
| `RM` | `apps/backend/src/domain/round_memory.rs` |
| `SIM` | `packages/ai-simulator/src/` |
| `PY` | `packages/ai-simulator/analyze_results.py` |

Conventions used by all AIs: seats 0–3; `Rank` is an ordered enum Two..Ace, and `rank as i16` gives Two=0 … Ace=12 (`apps/backend/src/domain/cards_types.rs:50-65`). `Card` ordering (`Ord`) is **suit first (Clubs < Diamonds < Hearts < Spades), then rank** (`cards_types.rs:73-82`); this matters because Strategic and Reckoner sort cards and break ties with it. "Cash weight" below always means the table A=1.0, K=0.85, Q=0.55, J=0.35, 10=0.25, other=0 (`S:83-92`, `R:201-210`).

---

## 1. Information available to an AI, and the memory model

### 1.1 The interface

Three methods, each receiving `(state: &CurrentRoundInfo, context: &GameContext)` (`apps/backend/src/ai/trait_def.rs:147-286`):

- `choose_bid -> u8`
- `choose_trump -> Trump` (one of four suits or `NoTrumps`)
- `choose_play -> Card`

AIs must be `Send + Sync`, must not panic, and must not hold per-game mutable state; the engine may create a fresh AI instance for every decision (`docs/ai-player-implementation-guide.md:56-66`), and the production coordinator does exactly that (`apps/backend/src/services/game_flow/ai_coordinator.rs:168-172`). Constructors take an optional `u64` seed (`REG:19`).

### 1.2 `CurrentRoundInfo` (`PV:80-159`)

| Field | Type | Meaning |
|---|---|---|
| `game_id` | i64 | Game id |
| `player_seat` | u8 | Own seat 0–3 |
| `game_state` | Phase | `Bidding`, `TrumpSelect` or `Trick{trick_no}` |
| `current_round` | u8 | Round number (doc comment says 0–25; simulator and zero-bid validator use 1–26) |
| `hand_size` | u8 | Cards dealt per player this round (constant during the round) |
| `dealer_pos` | u8 | Dealer seat; bids last; seat `dealer+1` bids first and leads trick 1 |
| `hand` | Vec<Card> | Cards currently held (shrinks as cards are played) |
| `bids` | [Option<u8>;4] | Bids so far this round by seat |
| `trump` | Option<Trump> | None until chosen |
| `trick_no` | u8 | Current trick, 1-based during play (0 during bidding) |
| `current_trick_plays` | Vec<(seat, Card)> | Cards on the table in play order; first is the lead |
| `scores` | [i16;4] | Cumulative scores from completed rounds |
| `tricks_won` | [u8;4] | Completed tricks won this round by seat |
| `trick_leader` | Option<u8> | Leader of the current trick during trick play |

Helpers: `legal_plays()` (`PV:197-246`; follow suit if able, otherwise whole hand; empty if not own turn) and `legal_trumps()` (`PV:283-291`; always the five options).

### 1.3 `GameContext` (`GC:53-77`)

- `game_id`.
- `game_history() -> Option<&GameHistory>` (`GC:115`): `rounds: Vec<RoundHistory>` with, per round (`PV:335-362`): `round_no`, `hand_size`, `dealer_seat`, `bids[4]`, `trump_selector_seat`, `trump`, and `scores[4]` each `{round_score: u8, cumulative_score: i16}`. Tricks won are not stored; AIs and the simulator derive them as `bid` if `round_score >= 10 && round_score - 10 == bid`, else `round_score` (`S:392-396`, `SIM/metrics.rs:139-143`).
- `round_info()` (optional duplicate of the state).
- `round_memory() -> Option<&RoundMemory>` (`GC:200`): completed tricks of the *current round only*, after degradation. The trick in progress is never in memory; it is in `current_trick_plays`. `None` when memory level is 0 or no trick has completed.
- `legal_bids(state) -> Vec<u8>` (`GC:237-276`): sorted 0..=hand_size; if three bids are already in, removes `hand_size - sum(bids)` (dealer restriction); removes 0 if the player's bids in the three most recent completed rounds were all 0 (`apps/backend/src/domain/bidding.rs:199-236`; only checked when `current_round >= 4`). Empty if not this seat's turn.

No AI receives other players' hands. There is no cross-round card memory. Nothing tells an AI which seats are human or what other AIs' personalities are.

### 1.4 Memory types (`RM`)

`RoundMemory { mode: MemoryMode, tricks: Vec<TrickMemory> }`, `TrickMemory { trick_no, plays: Vec<(seat, PlayMemory)> }` (`RM:15-51`).

`PlayMemory` (`RM:59-75`):

- `Exact(Card)` — full recall.
- `Suit(Suit)` — suit remembered, rank lost.
- `RankCategory(High|Medium|Low)` — only the band remembered, suit lost. Bands (`RM:116-122`): High = J,Q,K,A; Medium = 7–10; Low = 2–6.
- `Forgotten`.

Who played (the seat) and the play order are always retained, even for forgotten cards.

### 1.5 Memory level and degradation (`MEM`)

Level mapping (`MEM:31-38`): `None` or 100 → `Full`; 0 → `None` (memory is absent); 1–99 → `Partial{level}`; any other value → `Full`.

`Full`: every play is `Exact` (`MEM:146-160`). Recency has no effect.

`Partial{level}`, per card, in trick order then play order, drawing from one `StdRng` (`MEM:161-248`):

```
base      = level / 100
w         = importance(rank)         # A 1.0, K 0.95, Q 0.85, J 0.75, 10 0.6, 9 0.5, 8 0.45, 7..2 0.4   (MEM:253-269)
boost     = 1.1 if recency enabled and (total_completed_tricks - trick_index) <= 3 else 1.0   (MEM:177-187)
p_exact   = min(1, base * (0.5 + 0.5*w) * boost)
p_suit    = min(1, base * 0.7 * boost)

draw 1: with probability p_exact            -> Exact(card)
draw 2: else with probability p_suit        -> Suit(card.suit)
        else if level > 30                  -> RankCategory(band of rank)
        else                                -> Forgotten
```

Worked values **[inference]**: at level 80 without recency an Ace is exact 80%, a low card 56%; of the remainder 56% keep the suit; nothing is ever fully forgotten above level 30. At level 50: Ace 50% exact, low card 35% exact, then 35% suit-only, rest band-only. At level 30 and below the last tier becomes `Forgotten`.

Recency (`CFG:66-77`, `MEM:130-134`): config key `memory_recency` (default false). The last three completed tricks get ×1.1 on both probabilities; older tricks get no penalty.

Seeding: the RNG is `StdRng::seed_from_u64(seed)` or OS entropy if no seed (`MEM:163-167`). In production the seed is `first 8 bytes (LE) of BLAKE3("nommie/memory/v1" || game_seed[32] || round_no || seat)` (`apps/backend/src/domain/seed_derivation.rs:35-54`), not the AI config seed (`ai_coordinator.rs:236-240`). The whole round's completed tricks are re-degraded from scratch at every decision (`ai_coordinator.rs:242-249`). **[inference]** Without recency this is stable (same seed, same prefix of draws, so an earlier trick is remembered identically all round). With recency enabled the boost for a trick changes once it is more than three tricks old, which changes both its probabilities and the number of RNG draws consumed, so recollection of older tricks can change between decisions.

Effective level in production: override `memory_level`, else profile `memory_level`, else 100 (`ai_coordinator.rs:148-152`). Registry defaults: Random 50, Heuristic 80, Strategic 90, Reckoner 90, Tactician 80 (`REG:40-106`).

How the three main AIs consume degraded memory (identical in all three):

- Only `Exact` plays count toward "which high cards are gone".
- `Exact` and `Suit` plays are used for the lead suit of a past trick and for void detection.
- `RankCategory` and `Forgotten` are ignored entirely by every AI.
- **[inference]** Consequence: a forgotten high card is treated as still outstanding, so weaker memory makes these AIs more pessimistic about winners, never falsely confident; void detection has no false positives (a remembered suit is always the true suit), only misses.

---

## 2. The three main AIs

### 2A. Strategic (`S`, version 1.3.0, deterministic, seed unused `S:20-23`)

#### 2A.a Bidding (`S:537-578`)

Pipeline: `estimate_tricks` → `adjust_for_opponent_bids` → `adjust_for_first_trick_leader` → `adjust_for_aggregate_bidding` → `adjust_for_history` → subtract calibration correction → clamp to [0, hand_size] → nearest legal bid, **lower on an exact tie** (`S:438-455`).

**Base estimate** `estimate_tricks(hand, hs)` (`S:239-311`). No trump suit is assumed.

```
scale      = min(13/hs, 6.5)
card value (S:95-113):  A 1.0 | K 0.85 | Q 0.55
                        J 0.35 + 0.15*(scale-1)
                        10 0.25 + 0.20*(scale-1)
                        9  0.15*(scale-1) | 8 0.10*(scale-1) | 7 0.05*(scale-1) | <=6: 0
high       = sum of card values
avg        = hs/4 ; longest, second = two longest suit lengths
shape_mult = max(hs/13, 0.3)
shape      = max(longest-avg, 0) * 0.35 * shape_mult
ruff_mult  = max(hs/13, 0.4)
short      = 0.30*ruff_mult per void suit + 0.18*ruff_mult per singleton suit
high_mult  = 0.8 + 0.15*min(13/hs, 2.5)          # 0.95 at 13 cards, 1.175 at <=5 cards
est        = high*high_mult + shape + short
if longest >= 1.5*avg and second >= 1.2*avg:  est += max(second-avg,0)*0.15*shape_mult
if hs >= 6 and est/hs > 0.5:                  est *= 1 - (est/hs - 0.5)*0.25
est clamped to [0, hs]
```

**[inference]** At 2 cards `scale` = 6.5 so a Ten is worth 1.35 and a Jack 1.175, more than an Ace (1.0); at 3 cards a Ten is 0.92.

**Opponents' bids this round** (`S:313-344`): with `opp_avg` = mean of bids already made, `dev = opp_avg - hs/4`, `f = min(13/hs, 3)`:
`adj = dev*0.08*f * (1 + (|dev|-1)*0.2 if |dev|>1 else 1)`; `est *= 1 - clamp(adj, -0.15, +0.15)`. High bids by others reduce the estimate, low bids raise it.

**First-trick leader** (`S:457-489`): only if own seat is `dealer+1`. `avg_strength = high/hs`; `est += min(13/hs,3) * min(avg_strength/0.5, 2) * 0.1` (maximum +0.6).

**Aggregate / auction** (`S:491-535`):
- Dealer (three bids in): `remaining = hs - sum(bids)` (saturating). If `remaining > hs/2` (integer division) `est += 0.2`; else if `remaining > 0` `est += 0.1*remaining/hs`.
- Otherwise, if `est > highest_bid_so_far + 0.3` (expects to choose trump): with `s = est/hs`, `bonus = 0.5 + (s-0.5)*0.4` if `s > 0.5` else `s*0.5`; `est += min(bonus, 0.8)`. For the first bidder `highest` is 0, so this applies whenever `est > 0.3`.

**History** (`S:346-436`): only when at least 8 rounds are in history. For each opponent take the last 8 rounds, keep those where the opponent bid and scored more than 0 (rounds where the opponent took no tricks are dropped); need at least 3. Weighted mean (most recent has weight n, then n-1 …) of `achievement = tricks - bid` and `bid_value = bid - (current hs)/4`. `effective = mean_bid_value + mean_achievement`; per-opponent adjustment `-0.6*effective`; mean over opponents, clamped to ±1.0, added to `est`. Past bids from other hand sizes are compared with the *current* round's `hs/4`.

**Calibration correction** (`S:556-574`): `base = 0.8 if est<2.0, 0.7 if <3.5, 0.5 if <5.0, else 0.3`; `est -= base * (0.5 + 0.5*min(13/hs, 2))` — i.e. subtract 0.3–0.8 at 13 cards and 0.45–1.2 at 6 cards or fewer.

**Dealer restriction and zero-bid limit**: no special reasoning; the forbidden value is simply absent from the legal list and the nearest legal value is taken, lower on ties.

**Randomness**: none. Scores (`state.scores`) are not used.

Intent recorded by in-file tests (`S:1780-2159`, `2766-2824`): a 7-card-suit "swingy" hand should not bid more than a balanced honour-rich hand; void-heavy hands should not bid more than one above a comparable hand; bids stay in range.

#### 2A.b Trump choice (`S:643-765`)

For each of the five options compute the four-bucket expectation (below) for the full hand with no memory, sum the buckets, and pick the maximum. Ties within 0.001 are rotated by `(current_round + seat) % number_tied` (`S:711-718`). A multiplier of 1.1 / 0.95 / 1.0 based on the sum of all bids versus `hs/2` and `3hs/4` is applied (`S:672-680`), but **[inference]** it multiplies every option equally and therefore cannot change which option wins. The older scoring path (`trump_score` = 10×count + A6/K5/Q2/J1/10 1; No Trumps if `prefer_no_trump` and best suit score < 55; `S:584-641`, `720-764`) is only reached if no option was evaluated, which cannot happen with five legal options **[inference]**.

**Bucket estimator** `estimate_remaining_tricks_by_bucket` (`S:794-981`); also used during play with memory:

- `e_cash`: for **every** suit including the trump suit, the top three cards; each contributes `scaled card value * discount`, where `u = (tracked highs 10..A of that suit not in own hand and not seen as Exact in memory)/5` and discount = A `1-0.1u`, K `1-0.3u`, Q `1-0.5u`, others `1-0.6u`.
- `e_trump` (suit trumps only): `high` = number of trumps ranked 10 or above, `low` = other trumps, `len` = both.
  `winners = high + 0.7*low` if `len>=5 and high>=3`; `high + 0.6*low` if `len>=4 and high>=2`; `high + 0.5*low` if `high>=2`; else `0.9*high + 0.4*low`.
  `scale = min(1/clamp(hs/13, 0.15, 1), 2.5)`; `e_trump = winners*scale + low*0.2*scale`.
- `e_ruff` (suit trumps, needs at least 2 trumps): 0.55 per void side suit + 0.25 per singleton side suit, times `clamp(trump_len/hs, 0.2, 1)`.
- `e_length`: No Trumps: per suit `max(n-3,0)*0.55 + 0.15*(count of A,K,Q in the suit)`. Suit trumps: per side suit `max(n-3,0) * safe_factor`.
- `safe_factor` (`S:983-1016`): 0 if any seat is known void in the suit; otherwise 0.2, or 0.35/0.45/0.55 with 3/4/5+ trumps; +0.2 if 4 or fewer tricks remain, +0.1 if 6 or fewer; clamped to [0, 0.8].

**[inference]** Because trump honours are counted in both `e_cash` and `e_trump`, and any held suit yields a positive `e_trump` (at 13 cards a 4-card suit with no honours already scores 4×0.4 + 4×0.2 = 2.4), while No Trumps only gains 0.15 per A/K/Q plus long-suit length, Strategic will choose No Trumps very rarely; it effectively picks its longest/strongest suit.

#### 2A.c Card play (`S:1262-1373`)

**Target state** (`S:771-792`): `need = max(bid - won, 0)`; `avoid = won >= bid` (equivalent to `need == 0`); `remaining = hs - (trick_no - 1)`; `pressure = -2` if `need == 0`; `+2` if `need >= remaining`; else `clamp(1.5*need/remaining, -0.2, 1.5)`.

**Endgame override** (`S:137-143`, `1276-1334`): endgame is `remaining <= 4` when `hs >= 10`, else `remaining <= 3`. **[inference]** Rounds of 2 or 3 cards are entirely endgame.
- `need == 0`: sort legal cards ascending (suit order, then rank). If following, play the first that does not beat the current winning card; if none, or if leading, play the first in sort order (so a lead is the lowest card of the lowest-ordered suit held, not the lowest rank overall).
- `need >= remaining` (must win every remaining trick): following → cheapest (first in sort order) card that beats the current winner, else first in sort order; leading → highest trump if any, else the last card in sort order (highest card of the highest-ordered suit held).
- Otherwise fall through to scoring.

**Scored selection** (`S:1131-1245`): every legal card gets a score; highest wins; ties go to the lower card in sort order (`S:1247-1260`).

1. *Win certainty* (`S:1047-1093`):
   - Leading: trump A/K/Q → Likely; other trump → Fragile; side-suit Ace → Likely; anything else → Fragile.
   - Following: does not beat current winner → No; last to play and beats → Sure; otherwise `v = base(rank) - 0.5*risk - 0.08*players_still_to_act`, base A 1.0, K 0.85, Q 0.65, J 0.5, 10 0.4, other 0.25; `risk` = outstanding tracked highs (10..A) in the **led** suit / 5; `v >= 0.75` → Likely else Fragile. **[inference]** With two players to act an Ace is Likely only if no other tracked high of the led suit is outstanding; a low ruff is always Fragile unless last to play.
2. *When avoiding* (`need == 0`): subtract 8 (Sure), 5 (Likely), 2.5 (Fragile), 0 (No) (`S:1139-1145`; the 5/3.5/1.5 branch at `S:1147-1152` is unreachable because `avoid` implies `need == 0`), then subtract `2 * accidental_win_risk` (`S:1095-1129`): any trump 0.8; leading A 0.9, K 0.75, Q 0.55, J 0.4, 10 0.3, other 0.15; following off-suit non-trump 0.05; following in suit A 0.85, K 0.7, Q 0.5, J 0.35, 10 0.25, other 0.1.
3. *When needing tricks*: reward Sure 3.0, Likely 2.4, Fragile 1.2, No 0; a Fragile win with players still to act is multiplied by 0.6; plus `pressure * reward * 0.35` (`S:1156-1169`).
4. *Bucket guidance* (`S:1172-1209`), with `e_total` = sum of the four buckets for the current hand and memory, `gap = need - e_total`:
   - needing: `gap > 1.5` → +1.5 if trump, + cash weight×1.0; `gap > 0.5` → +0.75, ×0.5; `gap > 0.25` → +0.45, ×0.25.
   - avoiding: `e_total > need+2` → − cash weight×0.8; `> need+1` → −×0.4; `> need+0.75` → +×0.15.
5. *Conserve* (`S:1211-1217`): if avoiding, or `1 <= need <= 2` with `e_total >= need`: − cash weight×0.2, and −0.1 if trump.
6. *Leading into known voids* (`S:1219-1242`): per opponent known void in the suit: −0.15 if needing more than 2, −0.35 if needing 1–2, −0.1 if avoiding.

Observed consequences **[inference]**:
- Needing tricks and leading: Aces and trump A/K/Q are strongly preferred (2.4 + pressure bonus versus 0.72 for everything else); it does not check whether the Ace's suit has been ruffed beyond the small void penalty.
- Needing tricks, following, unable to win, and behind pace (`gap > 0.25`): the guidance term rewards high cash weight, so it tends to throw its *highest* losing honour rather than its lowest card.
- Avoiding, following suit: it plays the lowest card (accidental-risk term), not the highest card that stays under the current winner; avoiding and void: all side-suit discards are near-equal and the guidance/conserve terms favour *low* discards, so it does not unload dangerous high cards except in the narrow band `need+0.75 < e_total <= need+1`.
- Voids are learned only from completed tricks; remaining trumps are not counted; there is no model of what later players in the trick hold other than the tracked-highs proxy.
- It never considers other players' bids or trick counts during play (no spoiling), nor scores.

Intent recorded by in-file tests (`S:1479-1747`, `2161-2710`): with need 0, holding A and 2 of the led suit, play the 2; needing 3 of 3, play the Ace; over bid, play the 2; endgame need 0 → losing card; endgame must-win-out → winning card; non-endgame uses scoring; `e_length` is 0 for a suit an opponent is known void in; `e_trump` and `e_ruff` are 0 in No Trumps.

#### 2A.d Character sketch

A cautious, methodical under-bidder. It values its hand without assuming a trump suit, shades up a little when it expects to pick trump or lead first, shades for what others have bid and (late in the game) for how many tricks the table has been taking, then knocks roughly half a trick to a full trick off and rounds down on ties. It picks its longest/strongest suit as trump and almost never No Trumps. In play it is entirely self-centred: grab tricks with Aces and top trumps while short of the bid, then go limp the moment the bid is reached, with hard "lose everything / win everything" rules in the last three or four tricks. It is perfectly predictable (no randomness).

Evident weaknesses **[inference]**: systematically low bids mean it frequently has to shed tricks; once on target it keeps its high cards and plays low ones, so it gets stuck winning late tricks; it throws honours away when it cannot win a trick while behind; leads use fixed suit order (clubs first) for tie-breaks, which is exploitable and looks mechanical; it ignores every other player's situation.

---

### 2B. Reckoner (`R`, version 2.0.0, deterministic, seed unused `R:51-54`)

#### 2B.a Bidding (`R:1080-1215`)

Reckoner computes two estimates — tricks if it chooses trump ("pick") and tricks if someone else does ("follow") — converts each to an integer, then chooses a mode from the auction so far.

**Card value** (`R:212-238`): `cash weight(rank) + (1 - hs/13) * (ordinal/12) * 0.35`, ordinal Two=0 … Ace=12. (At 13 cards this is just the cash weight; at 2 cards an Ace is 1.30 and a Seven 0.12.)

**Estimate for a given trump** `estimate_tricks_for_trump` (`R:700-776`):

```
baseline = floor(hs/4)                          # 0 for 2-3 cards, 1 for 4-7, 2 for 8-11, 3 for 12-13
high     = sum of card values
m        = min(2, 13/hs)
shape    = max(longest - hs/4, 0) * 0.35 * m
short    = 0.35*m per void suit + 0.20*m per singleton suit
raw      = 0.85*high + shape + short
shrink   = clamp(hs/13, 0.15, 1) ^ 1.6          # 1.0 at 13, ~0.46 at 8, ~0.22 at 5, ~0.05 at 2
est      = baseline + (raw - baseline) * shrink
suit trump:  strength = trump_len + sum(card values in trump suit)
             if strength >= baseline + 1.25:  est += (strength - baseline) * 0.15 * shrink
no trumps:   stoppers = suits with stopper_strength >= 2  (Ace = 3; King with 2+ cards = 2; Q+J with 3+ cards = 1; R:1234-1254)
             if stoppers >= 3 or (hs <= 5 and stoppers >= 2):  est += max(stoppers-2, 0) * 0.1 * shrink
est clamped to [0, hs]
```

**Pick / follow** (`R:780-853`): evaluate the four suits; evaluate No Trumps only if `prefer_no_trump` holds (no void, no suit of 7+, at least 3 stopper suits or 2 when `hs <= 5`; `R:1256-1283`). `pick_est` = best (No Trumps only if strictly better than every suit). `follow_est` = mean of all the other evaluated options.

**Adjustments to `pick_est` only** (`R:1088-1111`):
- −0.25 if No Trumps is best.
- Auction strength (`R:991-1036`): `strength = max( max over suits (len + sum card values), 0.6 * stopper_suits )`; `+0.35*shrink` if `>= baseline+1.8`; `+0.15*shrink` if `>= baseline+1.2`; `−0.35*shrink` if `<= baseline+0.3`.
- Table history (`R:1038-1078`): only with 8+ rounds of history. For each opponent, mean bid over the last 12 rounds minus current `hs/4`; average over opponents, clamp to ±2.5 → `bias`; `k = 0.22 + 0.18*min(1, 6/hs)`; `pick_est -= bias*k`. (Only bids are used, not results; bids from all hand sizes are compared with the current `hs/4`.)

**Follow penalty** (`R:856-863`): `follow_est` minus 0.25 (6–7 cards), 0.50 (8–10), 0.60 (11–13), 0 otherwise.

**Estimate → integer** `est_to_bid` (`R:866-894`): `round(clamp(baseline + (est - baseline)*shrink, 0, hs))` — the shrink toward the baseline is applied a **second** time here. For `hs <= 3`: return 0 unless `est >= 0.90`, in which case at least 1.

**Mode and finalisation** (`R:897-976`, constant `WIN_EDGE = 0.35` at `R:697`): `required = highest_bid_so_far + 1`.
- PICK if `pick_raw >= required` and (`pick_raw - follow_raw >= 0.35` or (`required <= 2` and `pick_raw >= required`)); else FOLLOW.
- PICK: start from `pick_raw`; +1 if the bid is 2–4 and `pick_est >= bid + 0.35`; +1 if `hs >= 6` and the bid is 2–4; raise to at least `required`; cap at `pick_raw + 1` (`hs <= 7`) or `pick_raw + 2`.
- FOLLOW: `follow_raw`.
- Both: if `hs >= 6`, a bid of 4 becomes 3, and a bid of 5 becomes 4 when the relevant estimate is below 5.6. If No Trumps is best and bid >= 4, −1. Cap at `hs`.

**"If it would be the highest bid, treat as pick"** (`R:1140-1198`): if the provisional bid exceeds the current highest bid, recompute through the PICK steps (raise to `required`, cap, nudge, bump, cap, dampen 4→3 / 5→4, No-Trumps −1), then if `hs > 5` and the result is below `pick_raw + 1`, +1.

**Small-hand cap** (`R:1187-1190`, `1203-1206`): for `hs <= 6` the bid is capped at `ceil(hs/2)`.

**Legality**: if the result is illegal (dealer restriction, zero limit), take the nearest legal value, lower on ties (`R:978-989`, `1193-1195`, `1209-1212`). No randomness. Scores are not used.

**[inference]** Net behaviour by hand size:
- 13 cards: shrink is 1, so bids track the hand-strength formula, with the pick/follow gap, the mid-bid bumps and the 4→3 dampener producing a clustered distribution (few bids of exactly 4 from the follow side).
- 6–10 cards: the double shrink leaves roughly 10–35% of the distance from the baseline, so bids sit at or within one of `floor(hs/4)` (1 or 2) plus PICK bumps.
- 4–5 cards: almost always 1 (baseline), capped at 2–3.
- 2–3 cards: the 0.90 threshold is effectively unreachable (a hand of three Aces evaluates to about 0.8), so it bids 0, and the zero-bid limit then forces a 1 on every fourth such round. There are six consecutive rounds of 3,2,2,2,2,3 cards.

Intent recorded by in-file tests (`R:1362-1836`): mode selection (no attempt to win the auction when `pick_raw < required`; cheap win when `required <= 2`), nudge and bump on bids 2–4, reach caps +1/+2, the 4→3 and 5→4 dampeners, the No-Trumps −1 guardrail, tiny-hand thresholds (est 0.6 → 0, 0.85 → 0, 1.1 → 1), follow penalty at 8 cards but none at 5 or fewer.

#### 2B.b Trump choice (`R:1285-1329`)

If `prefer_no_trump` (above) and the best suit's `trump_score` < 55, choose No Trumps. `trump_score = 10*count + (A 6, K 5, Q 2, J 1, 10 1)` (`R:1217-1232`). Otherwise the suit with the highest `trump_score`; ties rotated by `(current_round + seat) % number_tied`. **[inference]** A 5-card suit with an Ace or King, or any 6-card suit, reaches 55 and blocks No Trumps.

Note the bidding estimate and the trump choice use different formulae, so the trump finally chosen is not necessarily the option `pick_est` was based on.

#### 2B.c Card play (`R:526-690`)

**Policy** (`R:74-110`): identical definitions of `need`, `avoid`, `pressure`, `endgame` to Strategic, plus `must_win_out = need >= remaining`.

**Expectation from here** (`R:291-413`), used only for the guidance term:
- cash: per suit, top three cards, **unscaled** cash weight × discount (A 1.0, K `1-0.35u`, Q `1-0.55u`, others `1-0.65u`; `u` as in Strategic).
- trump: `(0.55*len + 0.45*sum trump weight) * min(1/clamp(hs/13,0.15,1), 2) * 0.35`, trump weight A 1.0, K 0.9, Q 0.7, J 0.55, 10 0.45, 9 0.3, other 0.15 (`R:240-250`).
- ruff: as Strategic (0.55 void / 0.25 singleton, × `clamp(trump_len/hs, 0.2, 1)`, needs 2+ trumps).
- length: No Trumps `max(n-3,0)*0.55`; suit trumps `max(n-3,0) * safe_factor` (same `safe_factor` as Strategic; `R:260-289`).

**Endgame hard rules** (`R:542-584`):
- avoiding: lowest card (sort order) that does not beat the current winner; if none or if leading, lowest in sort order.
- must win out: following → cheapest winner; if there is none, fall through to scoring. Leading → highest trump, else last in sort order.

**Scoring** (`R:586-689`); highest score wins, ties to the lower card in sort order:

1. Following (`R:598-631`): win certainty as Strategic but with position penalty 0.12 per player still to act and risk factor 0.55 (`R:447-485`). Avoiding: −5 (Sure), −3.5 (Likely), −1.5 (Fragile). Needing: +3.0 / +2.4 / +1.2, Fragile ×0.6 when players remain, plus `pressure * reward * 0.35`.
2. Leading (`R:632-660`): no certainty estimate. Avoiding: − cash weight×0.8, and −0.6 if trump. Needing: + cash weight×0.25, +0.15 if trump. Per opponent known void in the suit: −0.35, unless must-win-out.
3. Accidental-win risk when avoiding: −2 × the same table as Strategic (`R:487-520`, `664`).
4. Guidance (`R:667-676`): needing and `e_total + 0.25 < need` → +0.45 if trump, + cash weight×0.25. Avoiding and `e_total > need + 0.75` → **+** cash weight×0.15 (unload high cards; no upper band, unlike Strategic).
5. Tie-break: − cash weight×0.05 unless must-win-out.

Observed consequences **[inference]**:
- Leading while needing tricks: always the highest honour held (Ace, then King, …), trump preferred among equals, regardless of how many tricks are needed or whether the honour is likely to stand; with no honours, the lowest card of the first suit in suit order.
- Avoiding and able to discard: side-suit discards have near-equal base scores, so when its remaining hand still looks strong (`e_total > need + 0.75`) it sheds the highest honour available; otherwise the lowest.
- Avoiding and following suit: plays low (risk term), like Strategic.
- Needing, cannot win, behind pace: throws the highest honour (same quirk as Strategic, single tier).
- No spoiling, no use of others' bids/tricks during play, no trump counting.

#### 2B.d Character sketch

A book-keeper. Its bid is anchored to "one quarter of the hand" and only moves off that anchor in proportion to how big the hand is; on small hands it bids the same number almost regardless of its cards (1 on 4–7 cards, 0 on 2–3 until the rules force a 1). On big hands it openly distinguishes "I want trump" from "I am following": if its best-trump estimate beats what it would make otherwise and the price is affordable it out-bids the table by exactly enough, otherwise it bids a deliberately reduced "defender" number. It is the only AI that leans against the table's long-run bidding level. Trump choice is conventional (No Trumps with three stopped suits and no long suit). In play it is close to Strategic but blunter on lead (cash the top honour) and more willing to ditch honours once safe.

Evident weaknesses **[inference]**: near-constant small-hand bids are transparent and waste strong small hands; automatic zero bids on 2–3 cards run into the three-zeros limit; the many integer bumps and dampeners make mid-range bids (3 vs 4) arbitrary; leading the highest honour unconditionally is easily ruffed; like the others it ignores opponents' needs.

---

### 2C. Tactician (`T`, version 1.4.0, production default `REG:13`; uses an RNG only for bid ties)

#### 2C.a Bidding (`T:392-469`)

**Hand evaluation** `evaluate_hand(hand, trump, is_declarer)` (`T:67-166`):

```
per suit:  honours = sum( A 0.95, K 0.55, Q 0.30, J 0.15, 10 0.08 )
           if count >= 4:  + (count-3)*0.50 if trump suit else (count-3)*0.25
           if trump suit and is_declarer:  + count*0.15
if a real trump suit is assumed and at least 2 trumps are held:
           + 0.50 per void suit + 0.25 per singleton suit
size factor on the total:  x0.85 if hand <= 5 cards; x0.95 if <= 9; x1.05 otherwise
```

**Declarer and defender estimates**:
- `declarer = max over the four suits of evaluate_hand(hand, suit, true)` (No Trumps not considered here).
- `defender = evaluate_hand(hand, NoTrumps, false) * 0.75` (honours and side-length only, no ruff or trump terms).

**Combination** (`T:398-439`): `high` = highest bid so far (0 if none).
- If `round(declarer) > high` and `declarer >= 2.0`: `est = declarer + 0.8`.
- Otherwise blend by bidding position: declarer weight 0.45 (first to bid), 0.35 (second), 0.30 (third), 0.25 (dealer); `est = w*declarer + (1-w)*defender`.

**Estimate → bid**: `target = round(est)`; choose the legal bid nearest to `target`; if two are equally near (only possible when the target itself is illegal: dealer restriction or forced non-zero), choose **uniformly at random** between them (`T:444-466`).

Not used: opponents' individual bids (only the maximum), history, scores, first-leader status as such (position weight only).

**[inference]** The +0.8 "will choose trump" bonus on top of an estimate that already includes 0.15 per trump makes Tactician the highest bidder of the three whenever it holds a hand that can top the current auction; as a non-contender it bids a discounted (×0.75) honour count, so its bids are bimodal: bold when contending, modest otherwise.

#### 2C.b Trump choice (`T:471-521`)

`suit_strength = 2*count + sum( A 3.0, K 2.5, Q 1.5, J 1.0, 10 0.5, other 0.1 )` (`T:169-189`). Best suit wins (on equal scores the later suit in the order Clubs, Diamonds, Hearts, Spades wins, by `max_by` semantics **[inference]**). No Trumps is chosen instead when the weakest suit scores at least 2.0 (so no void), the best suit scores below 8.0, and every suit contains a Jack or better. **[inference]** A suit of three cards including an Ace already scores 9.2, so No Trumps arises only on small, flat hands with an honour in all four suits (roughly 4–7 card rounds).

#### 2C.c Card play (`T:523-557`)

If only one card is legal it is played. Otherwise the mode is decided once per decision:

**Urgency** `play_urgency` (`T:193-225`): `remaining = hs - trick_no + 1`, `need = max(bid - won, 0)`.

| Situation | Mode | Urgency |
|---|---|---|
| exactly on bid | duck | 1.0 |
| over bid | duck | 0.9 |
| `need >= remaining` | win | 1.0 |
| `need == remaining - 1` | win | 0.9 |
| `need/remaining > 0.3` | win | the ratio |
| `need/remaining <= 0.3` | **duck** | 1 − ratio |

So with a small need and many tricks left, Tactician deliberately ducks and waits.

**Memory-derived quantities**:
- `detect_void(seat, suit)` (`T:233-261`): a past trick led in `suit` (lead remembered as Exact or Suit) in which the seat's remembered card (Exact or Suit) was of another suit.
- `count_remaining_higher(suit, rank)` (`T:306-356`): cards of the suit above `rank`, minus those in own hand, minus those seen as Exact in memory. Assumes all 13 cards of the suit are in play.
- `estimate_void_probability(suit)` (`T:563-615`): if `k` opponents are known void → `0.9*k` (can exceed 1). Otherwise `rem = 13 - own cards in suit - cards of the suit remembered (Exact or Suit)`; `rem == 0` → 0.9; `rem >= 3*hs` → 0; `rem <= 3` → `0.5 + (3-rem)*0.15`; else `(1 - rem/(3*hs)) * 0.4`. Uses the round's `hs`, not current hand sizes, and does not account for undealt cards.

**Leading, win mode** (`T:635-717`):
- *Trick 1* (`T:732-866`), "patience": `p = 1.0` if bid 0 (not reachable in win mode); `0.2` if `bid/hs > 0.6`; `0.5` if `> 0.4`; else `0.8`. Per card, with `len` = own length in its suit and prior void estimate `v` = 0.05 / 0.15 / 0.35 / 0.6 for `13-len` ≥ 9 / ≥ 6 / ≥ 3 / less:
  - trump: +3 if `len >= 5` and rank ≥ Q; else +4 if Ace and `len >= 4`; else −4 if `p > 0.5`; else −1.
  - side Ace: −2 if `p > 0.6`; else +4 if `v < 0.2`; else +1.
  - side King: +3 if the Ace of the suit is also held; else −1 if `p > 0.5`; else +1.
  - side Q/J: +2 if `len >= 3`, else +0.5.
  - side low card: +4 if `len >= 4` (+1.5 more if rank ≤ 5); +2 if `len == 3`; else +1.
  - void penalty: `−3v` for J or higher, `−1v` for lower.
  - if urgency > 0.85: `+0.25 * rank_index`.
  - Highest score; first encountered wins ties.
- *Later tricks, urgency > 0.7*: first side-suit Ace whose suit has void probability < 0.3; else the trump Ace if holding 4+ trumps.
- *Otherwise score each card*: `12 − 2*remaining_higher`; side suits `− 6*void_probability`; trumps `+3` if holding 4+ trumps, else `−2` if urgency < 0.6; `+1.5` if the suit has 4+ cards and the card is K or A. Highest wins.

**Leading, duck mode** (`T:869-933`): score `−rank_index`; `+4` singleton, `+2` doubleton (creating a void); `−15` if trump; `+2.5` if suit of 3+ and rank ≤ 5; trick 1 and side suit with `13-len >= 9`: `+1`; later tricks, side suit with void probability > 0.5: `−2`.

**Following, win mode** (`T:953-997`): winners = legal cards that beat the current best card (includes ruffs when void). Order: non-trumps before trumps, then ascending rank. Last to play → cheapest winner. Not last, urgency > 0.8 and more than one winner → the winner at index `floor(count/3)` (the second-cheapest when there are 3–5 winners; with 2 it is still the cheapest). Otherwise cheapest winner. No winner → lowest side-suit card by rank, else lowest trump (`T:1147-1169`).

**Following, duck mode** (`T:999-1019`): if following suit, play the **highest** card that does not beat the current best (saving low cards); if every card beats it, play the lowest. If void: discard by `smart_discard` among non-trumps (`T:1091-1144`): `+5` from a singleton, `+3` from a doubleton, `−0.3*rank_index`, `−8` for an Ace or King; if only trumps are held, the lowest trump.

**[inference]** The "only ruff if urgency > 0.4" and over-ruff logic inside `choose_discard` (`T:1044-1079`) is never reached with `should_win = true`, because win mode returns earlier; in win mode Tactician ruffs with its cheapest winning trump whenever it can.

Other observations **[inference]**:
- No endgame rules, no special handling of 2–3 card rounds (beyond the 0.85 bid factor and the urgency table, where every state is "must win all", "need all but one", or duck).
- In duck mode a void discard keeps Aces and Kings (−8) and throws a low card from a short suit, so dangerous winners are retained; when following suit in duck mode it does unload its highest safe card.
- "Does not beat the current best" ignores players still to act, so the "safe" high card can end up winning.
- Trump management exists only here: draws trumps with 4+ trumps, avoids trump leads when ducking, conserves trumps when not urgent.
- No spoiling, no use of opponents' bids, tricks or scores during play.

#### 2C.d Character sketch

A two-speed player. In the auction it is bold when it can top the bidding (it prices in the advantage of naming trump and adds most of a trick) and modest when it cannot; the earlier it bids, the more it assumes it will get trump. In play it flips between "win" and "duck" and is visibly patient: opening leads are probes (low from a long suit, King from Ace-King, Aces held back) unless it needs most of the tricks, and when it needs only a few tricks of many it ducks first and collects later. It draws trumps with length, ruffs at the first opportunity when it wants tricks, creates voids when ducking, and plays its biggest safe card under someone else's winner. It is the only one of the three with any randomness, and only when its preferred bid is illegal.

Evident weaknesses **[inference]**: the binary mode with thresholds (0.3 ratio) makes it flip abruptly; waiting on a small need can leave it needing tricks it can no longer take; no endgame logic; keeps Aces and Kings when discarding in duck mode; "safe" under-plays ignore later players; void probabilities assume a full 52-card deal even in small rounds; it ignores opponents' needs.

---

## 3. Comparison and shared toolkit

### 3.1 Side-by-side

| Dimension | Strategic | Reckoner | Tactician |
|---|---|---|---|
| Determinism | Fully deterministic | Fully deterministic | Random only between equidistant legal bids |
| Bid estimate basis | Trump-agnostic per-card values + shape + shortness | Per-trump estimate, shrunk toward `floor(hs/4)` (twice) | Best-suit "declarer" vs No-Trump "defender" ×0.75 |
| Ace / King / Queen value | 1.0 / 0.85 / 0.55 × (0.95–1.175) | (1.0 / 0.85 / 0.55 + small-hand uplift) × 0.85 | 0.95 / 0.55 / 0.30 |
| Small-hand treatment | Low cards gain value; multiplier up; correction ×1.5 | Collapses to baseline; 0 at 2–3 cards; cap `ceil(hs/2)` at ≤6 | ×0.85 at ≤5 cards |
| Trump advantage in bid | +≤0.8 if estimate exceeds highest bid by 0.3 | Explicit PICK mode, raises to `highest+1`, capped +1/+2 | +0.8 and declarer estimate if it would be highest |
| Others' bids this round | Mean deviation, ±15% | Only the highest (price of winning) | Only the highest |
| Game history | Opponents' recent tricks taken, ±1.0 | Opponents' mean bid over 12 rounds, coefficient 0.22–0.40 | Not used |
| Scores / standings | Not used | Not used | Not used |
| Systematic bias | Explicit −0.3 to −1.2, ties low | Follow penalty −0.25…−0.6; 4→3, 5→4; ties low | None downward; +0.8 when contending |
| Dealer / zero rule | Nearest legal, lower on tie | Nearest legal, lower on tie | Nearest legal, random on tie |
| Trump choice | Max of bucket expectation; No Trumps almost never | `10*len + honours`; No Trumps with 3 stoppers, no void, no 7-suit, best suit < 55 | `2*len + honours`; No Trumps only on flat small hands with J+ in every suit |
| Play structure | Per-card score, continuous pressure, hard endgame rules | Same family, simpler lead scoring, hard endgame rules | Binary win/duck mode + urgency; separate lead/follow/discard routines |
| Opening lead | No special case (Ace / top trump when needing) | Highest honour when needing | Dedicated "patient probe" logic |
| When on target, following suit | Lowest card | Lowest card | Highest card under the current winner |
| When on target, discarding | Low cards (keeps honours, mostly) | Highest honour if hand still strong, else low | Low card from short suit; never A/K |
| Trump handling | None beyond scoring bonuses | None | Draws with 4+, conserves otherwise, ruffs freely in win mode |
| Win-security estimate | Sure/Likely/Fragile from rank, tracked highs, seats to act (0.5, 0.08) | Same (0.55, 0.12), following only | Count of higher cards outstanding; void probability |
| Endgame | Last 3 (or 4 at 10+ cards): lose-all / win-all rules | Same | None |
| Spoiling opponents | Never | Never | Never |
| Default memory level | 90 | 90 | 80 |

How different they really are **[inference]**: Strategic and Reckoner share the play engine design (same policy variables, same endgame rule, same certainty and risk tables with slightly different constants) and differ mainly in bidding. Tactician is structurally different in both bidding and play. In terms a human would notice: bidding level and shape differ across all three; play style differs clearly only between Tactician and the other two.

### 3.2 Shared helper computations (candidate toolkit)

| Helper | Purpose | Formula / rule | Where; differences |
|---|---|---|---|
| Suit counts | Cards per suit in hand | count | `S:115`, `R:252`, `T:79-86` (array) |
| Tricks remaining | Tricks left including current | `hs - (trick_no - 1)` | `S:67`, `R:79-80`, `T:196` |
| Need / avoid / must-win-out | Position relative to bid | `need = max(bid-won,0)`; `avoid = won>=bid`; `must = need>=remaining` | `S:771-778`, `R:82-84`, `T:197-198` |
| Pressure | Continuous urgency | −2 / +2 / `clamp(1.5*need/remaining, -0.2, 1.5)` | `S:779-789`, `R:92-100` identical. Tactician uses its own urgency table `T:193-225` |
| Endgame flag | Switch to hard rules | `remaining <= 4` if `hs >= 10` else `<= 3` | `S:137`, `R:86-90` identical |
| Is-trump | Card in trump suit | suit match | `S:73`, `R:191`, inline in `T` |
| Current trick winner / would-win-now | Does a card beat the table | fold with `card_beats(a,b,lead,trump)` (`apps/backend/src/domain/cards_logic.rs:9`) | `S:1018-1045`, `R:423-445`; Tactician has its own `beats` `T:370-389` and `can_beat_current_trick` `T:280-303` |
| Players left to act | Seats after self in trick | `4 - plays - 1` | `S:145`, `R:419`; `T:985` (`3 - position`) |
| Void detection | Seats known void per suit | off-suit Exact/Suit play in a trick whose lead suit is known | `S:154-190`, `R:116-153` identical (all four seats at once); `T:233-277` per seat/suit |
| Tracked highs remaining | Outstanding 10..A in a suit | 5 − own − Exact-seen | `S:197-233`, `R:155-185` identical |
| Higher cards remaining | Outstanding cards above a rank | (ranks above) − own − Exact-seen | `T:306-356` only |
| Void probability | Chance a lead gets ruffed | see 2C.c | `T:563-615` only |
| Cash weight | Honour trick value | A 1 / K .85 / Q .55 / J .35 / 10 .25 | `S:83`, `R:201` identical; Tactician table differs (`T:89-96`) |
| Scaled card value | Small-hand uplift | Strategic: J..7 gain `c*(min(13/hs,6.5)-1)`; Reckoner: all ranks gain `(1-hs/13)*(ord/12)*0.35` | `S:95-113` vs `R:212-238` — different |
| Trump rank weight | Trump quality | A 1 … 9 .3, other .15 | `R:240-250` only |
| Bucket expectation (trump / cash / length / ruff) | Expected tricks from the remaining hand | see 2A.b and 2B.c | `S:794-981` vs `R:291-413`: same structure; cash discounts (0.1/0.3/0.5/0.6 vs 0/0.35/0.55/0.65), scaled vs unscaled weights, and a completely different trump bucket; No-Trump length adds a quality bonus only in Strategic |
| Safe-to-run factor | Discount long side suits under ruff risk | 0 if any void; 0.2/0.35/0.45/0.55 by trump length; +0.1/+0.2 late; cap 0.8 | `S:983-1016`, `R:260-289` identical |
| Win certainty | No / Fragile / Likely / Sure | see 2A.c | `S:1047-1093` (0.5, 0.08; also defined when leading) vs `R:447-485` (0.55, 0.12; following only) |
| Accidental-win risk | Chance a card wins when unwanted | table in 2A.c | `S:1095-1129`, `R:487-520` identical |
| Stopper strength | No-Trump guard per suit | A 3; K with 2+ cards 2; Q+J with 3+ cards 1 | `S:590-612`, `R:1234-1254` identical |
| Prefer-No-Trumps test | Balanced with stoppers | no void, no 7+ suit, 3 stopper suits (2 if `hs<=5`) | `S:614-641` (unused in practice), `R:1256-1283` identical; Tactician's own test `T:499-518` |
| Trump suit score | Length-first suit ranking | `10*len + A6 K5 Q2 J1 T1` | `S:584-588`, `R:1217-1232` identical; Tactician `2*len + A3 K2.5 Q1.5 J1 T.5 other .1` `T:169-189`; Heuristic `10*len + 2 + 1` |
| Nearest legal bid | Map estimate to a legal bid | min absolute distance; tie → lower | `S:438-455`, `R:978-989`, `H:135-149` identical; Tactician tie → random `T:444-466` |
| Rotating tie-break | Fair deterministic choice among equals | `(round + seat) % n` | `S:711-715`, `R:1321-1325` |
| Lowest-loser / cheapest-winner | Endgame and fallback picks | sort ascending (suit order then rank), first that does not / does beat | `S:1279-1303`, `R:545-570`, `H:186-241`; Tactician sorts by rank with non-trumps first `T:963-973`, `1147-1169` |
| Smart discard | Choose a throw-away | short suit +5/+3, −0.3×rank, −8 for A/K | `T:1091-1144` only |

---

## 4. Heuristic and Random

**Heuristic** (`H`, v1.0.0; deterministic; ignores memory, history and scores). Bid: `0.9 * min(0.4*longest_suit + 0.9*(hi/6) + 0.3*(0.5 per held suit with one card), 0.6*hand_size)`, where `hi` adds 2 for each suit held and 1 more for each suit with two or more cards (it does not look at ranks) (`H:79-132`); nearest legal bid, lower on ties. Trump: No Trumps if every suit has 2–5 cards and `ceil(n/4) >= 3` (i.e. 9+ cards); else highest `10*len + hi` (`H:153-182`, `257-296`). Play (`H:298-390`): on lead, lowest card of its longest suit, always; following and already at or over bid, lowest card of the led suit that does not beat the **lead card** (not the current winner), else lowest card; following and short of bid, cheapest card that beats the current winner, else lowest of suit, else (void) lowest trump only if at least two cards are already on the table, else lowest card.

**Random** (`RND`, v1.0.0): uniform choice among legal bids, legal cards and the five trump options, from a seeded or entropy RNG.

---

## 5. Names, descriptions, and the profile/override data model

### 5.1 Registry (`REG:40-106`)

| Registry name | Version | Display name | Playstyle tag | Default memory level |
|---|---|---|---|---|
| `RandomPlayer` | 1.0.0 | Random Player | `random` | 50 |
| `Heuristic` | 1.0.0 | Heuristic | `heuristic` | 80 |
| `Strategic` | 1.3.0 | Strategic | `strategic` | 90 |
| `Reckoner` | 2.0.0 | Reckoner | `strategic` | 90 |
| `Tactician` | 1.4.0 | Tactician | `tactical` | 80 |

Default for new AI seats: `Tactician` (`REG:13`). All have `variant = "default"`, `difficulty = None`, `config = None`.

### 5.2 What players see

- The registry endpoint `GET /ai/registry` returns only `name`, `version` and `default_name` (`apps/backend/src/routes/games.rs:320-345`). Seat data exposes the profile's registry name and version (`routes/games.rs:117-126`).
- UI strings (`apps/frontend/messages/en-GB/game.json:360-395`): "AI Seats", "Bring bots to fill the table", "Use bots to fill empty seats before the game starts.", "Add AI", "Defaults to", "Running {name} · v{version}", "Select an AI profile to tune this bot", option label "{name} · v{version}". Guide text (`apps/frontend/messages/en-GB/guide.json:95-99`): "Change the AI profile for each seat to try different playstyles—from random to more strategic bots."
- There are **no** per-AI descriptions in the en-GB messages; the only prose descriptions are in the simulator README (`packages/ai-simulator/README.md:46-50`): strategic "balanced bidding and play", heuristic "Rule-based approach", reckoner "Counting-focused strategy", tactician "Tactical play emphasis", random "Random bids and plays (baseline)".
- AI seats are given a name from a fixed list of 16 (Atlas, Blaze, Comet, Dynamo, Echo, Flare, Glyph, Helix, Ion, Jet, Kilo, Lumen, Nova, Orion, Pulse, Quark), made unique within the game by appending a counter (`apps/backend/src/repos/players.rs:14-22`, `apps/backend/src/services/game_flow/seats.rs:865-887`). The name is unrelated to the AI type.

### 5.3 Data model

- `ai_profiles` (`apps/backend/src/entities/ai_profiles.rs`): `registry_name`, `registry_version`, `variant`, `display_name`, `playstyle?`, `difficulty?` (int, unused by any AI), `config?` (JSON), `memory_level?` (0–100), `deprecated`. Seeded from the registry at start-up (`apps/backend/src/infra/db/core.rs:30-113`).
- `ai_overrides` per game seat (`apps/backend/src/entities/ai_overrides.rs`): `name?`, `memory_level?`, `config?`. Override memory level wins over the profile's; override config is shallow-merged over the profile config, override keys winning (`apps/backend/src/services/ai.rs:10-36`, `ai_coordinator.rs:148-166`).
- `AiConfig` (`CFG:53-86`): `seed?: u64`, `memory_recency?: bool` (default false), and any other keys preserved in `custom` (no AI reads `custom`).
- What a host can set per seat through the seat API (`seats.rs:15-23`, `890-943`): registry name, registry version (must match the server's), and a config seed. Only `RandomPlayer` is given a random seed automatically. Memory level and name overrides exist in the data model and service layer (`services/ai.rs:42-46`) but are not part of `ManageAiSeatParams`.

---

## 6. The simulator

### 6.1 What it does and what can be varied

CLI (`SIM/main.rs:23-75`): `--games N`; `--seats <type>` or `--seat0..3 <type>` (strategic, heuristic, reckoner, tactician, random; default strategic); `--seed <u64>`; `--output-dir`; `--output-format jsonl|json`; `--compress`; `--show-output`; `--verbose`; `--metrics-level` (parsed, not referenced elsewhere in `main.rs`).

Each game is a full 26-round game played in memory using the backend's domain functions for dealing, bidding, trick play and scoring (`SIM/simulator.rs:133-214`). Per decision it builds `CurrentRoundInfo` and a `GameContext` with the accumulated history and round memory (`simulator.rs:342-415`).

Facts relevant to fairness:

- **Memory**: every seat always receives `Full` memory with all plays `Exact` (`simulator.rs:418-443`; comment: "For now, use full memory"). Profile memory levels, recency, and the degradation code are not exercised.
- **Seats**: the AI type per seat is fixed for the whole run; there is no rotation.
- **Dealer**: `dealer = (round_no - 1) % 4` (`simulator.rs:163`). Seat 0 always deals round 1; seats 0 and 1 deal 7 rounds each and seats 2 and 3 deal 6; every seat meets the same hand sizes in the same bidding position in every game.
- **Seeds**: without `--seed`, each game gets a random 32-byte seed. With `--seed`, the same seed is used for **every** game in the run (`main.rs:165-173`), so all N games have identical deals. Deals derive from `BLAKE3("nommie/deal/v1" || seed || round_no)`.
- **AI instances**: created once per run with a random config seed each and reused across all games (`main.rs:151-156`, `234-242`); production creates a new instance per decision.
- **Legality**: AI outputs are applied through the domain functions without separate validation; an AI error aborts that game and is counted (`main.rs:201-204`).
- **Winner**: `metrics.rs:105-111` records a single winning seat; on tied top scores the highest-numbered tied seat is recorded **[inference from `max_by_key` semantics]**. The console summary instead counts every tied seat as a winner (`main.rs:277-290`).
- Output: one JSON object per game (`simulation_<timestamp>.jsonl`, optionally gzipped) and always a per-game CSV (game id, seed hex, winner, four scores, four AI types) (`SIM/output.rs`). With `--output-format json` no JSONL file is written.
- `SIM/analysis.rs` is not declared as a module in `main.rs` and so is not part of the binary.

Recorded per game (`SIM/metrics.rs:10-76`): seed, timestamp, AI types, final scores, winner, duration; per round: round number, hand size, dealer, bids, trump selector, trump, tricks won, round scores, and per-seat bid accuracy (bid, tricks, exact, underbid amount, overbid amount); per player: total score, rounds won (top round score), exact/under/over counts and exact %, average tricks per round. Individual card plays and trick-by-trick data are **not** recorded.

### 6.2 What `analyze_results.py` reports

Input: one JSONL file (or the newest in a directory). Convention: `error = actual_tricks − bid`; positive = underbid, negative = overbid (`PY:335-342`). Per AI type (pooled over all seats holding that type):

1. Round-level: total rounds; trump selection frequency for the five options, over all rounds regardless of who chose (`PY:310-332`).
2. Overall bid accuracy: N; exact / overbid / underbid %; mean, median, standard deviation of error; MAE; RMSE; error histogram from ≤−6 to ≥+6 (`PY:345-376`).
3. By exact hand size: N, the three percentages, mean bid, mean actual, mean error, MAE (`PY:379-398`).
4. By trump type, only when the MAE range across trump types exceeds 0.5 (`PY:401-455`).
5. By seat: bid-sample N, win rate, mean final score, MAE; plus MAE for first leader (seat `dealer+1`) versus not (`PY:458-511`).
6. Auction dynamics: the same bid statistics split into highest bidder (trump selector) versus not (`PY:514-547`).
7. Calibration tables: for each bid value, count, average actual tricks, mean error — overall and for hand-size buckets 2–5, 6–9, 10–13 (`PY:550-590`).
8. Score metrics: win rate (wins ÷ seat-games of that type), mean and standard deviation of final score, average points per hand, bonus (+10) hit rate (`PY:593-631`).
9. Contract conversion: average bid, average tricks, average bonus points per hand, total (`PY:634-659`).
10. Optional CSV export of every bid sample when `SIM_EXPORT=1` (`PY:662-692`).

### 6.3 Gaps for a fair tournament (factual)

- No seat rotation or permutation of AI-to-seat assignments; a comparison of types is confounded with seat and with the fixed dealer schedule.
- Dealer always starts at seat 0, and dealer counts are 7/7/6/6.
- No way to play the same deals with rotated seating (a fixed `--seed` repeats one game N times; random seeds are not reusable as a set, although each game's seed is logged).
- Memory is always perfect; memory level and recency cannot be set, so degraded-memory difficulty levels cannot be evaluated.
- Per-seat config (seed, custom parameters) cannot be set from the CLI.
- No confidence intervals, significance tests, or paired comparisons; win rate with several seats of one type is per seat-instance; ties are assigned to one seat.
- No statistics by bidding position (other than first-leader MAE), by dealer status, by zero bids, by trump choice per AI, by rank/placement, or head-to-head; no play-level data (cards played, leads, ruffs, discards), so play style cannot be measured or verified from the output.
- Reused AI instances mean a seeded-RNG AI's random stream runs across games rather than per decision as in production.

---

## 7. Suggestions (based strictly on what the code does)

### 7.1 Behavioural dimensions that are currently differentiated

- **Bid level and shape**: Strategic shades down (explicit subtraction, ties low); Tactician shades up when it can win the auction (+0.8) and down otherwise (×0.75); Reckoner anchors to `floor(hs/4)`.
- **Appetite for choosing trump**: Reckoner (explicit pick mode, pays up to +1/+2) and Tactician (declarer path) versus Strategic (small bonus only).
- **No-Trumps tendency**: Reckoner (most willing), Tactician (small flat hands), Strategic (practically never).
- **Opening-lead temperament**: Tactician probes patiently; Reckoner cashes the top honour; Strategic leads Aces/top trumps.
- **Timing of trick-taking**: Tactician ducks first when the need is small; Strategic/Reckoner scale continuously with pressure.
- **What is thrown when ducking**: Tactician plays the highest safe card in suit but hoards A/K on discards; Reckoner unloads honours on discards when strong; Strategic plays low.
- **Trump management**: only Tactician draws/conserves trumps.
- **Endgame discipline**: Strategic/Reckoner hard rules; Tactician none.
- **Use of table history**: Strategic (tricks taken), Reckoner (bid level), Tactician (none).

### 7.2 Dimensions NOT currently differentiated (new work needed for a personality built on them)

- **Spoiling**: no AI ever looks at another player's bid versus tricks during play; none tries to force a trick onto, or take a trick from, an opponent who is on target.
- **Score awareness**: no AI reads `scores`; none plays safer when leading the game or takes risks when behind.
- **Risk attitude as a parameter**: there is no single knob for "prefers a safe low contract" versus "gambles on a high one"; biases are scattered constants.
- **Zero-bid ("nil") appetite**: no AI treats a zero bid as a deliberate plan; Reckoner's zeros on tiny hands are a by-product.
- **Dealer-restriction tactics**: none exploits being last to bid beyond a small Strategic bump; none reasons about total bids versus tricks available (over- or under-subscribed rounds) during play.
- **Small-hand (2–3 card) play**: no dedicated logic in any AI; Strategic/Reckoner just apply endgame rules.
- **Opponent modelling in the trick**: nobody estimates whether the players still to act want or do not want the trick.
- **Trump counting**: nobody tracks how many trumps are outstanding.
- **Variability**: Strategic and Reckoner are fully deterministic; no AI has style-level randomness (mixed strategies, occasional deviation).
- **Tempo/"table presence"**: nothing (thinking time, signalling) exists.

### 7.3 Candidate sets of three personalities

**Set A — temperament of the bid (closest to existing code; least new work)**

1. *The Cautious One* — "Bids low and makes sure of it." Draws on Strategic's trump-agnostic estimate with the downward correction and low tie-break (`S:239-311`, `556-577`), the hard endgame rules (`S:1276-1334`), and accidental-win-risk scoring.
2. *The Bold One* — "Wants to name trumps and will bid to get them." Draws on Tactician's declarer estimate with the +0.8 bonus (`T:398-439`), Reckoner's pick mode and reach caps (`R:897-976`), Tactician's trump drawing and free ruffing (`T:649-703`, `953-993`).
3. *The Steady One* — "Bids the book number and plays the percentages." Draws on Reckoner's baseline anchoring and table-history adjustment (`R:700-776`, `1038-1078`), win-certainty and tracked-high logic (`R:447-485`), Tactician's higher-card counting (`T:306-356`).
   Differences players would see: bid sizes and who fights for trump. Play differences would be modest unless the lead and discard policies are also split along the same lines.

**Set B — tempo of the play (builds on Tactician's distinctive routines)**

1. *The Patient One* — "Sits back early and collects late." Tactician's first-trick probing and duck-while-need-is-small rule (`T:193-225`, `732-866`), highest-safe-card under-plays (`T:1000-1012`).
2. *The Front-runner* — "Takes its tricks at once, then gets out of the way." Reckoner's lead-the-top-honour scoring (`R:632-645`) and Strategic's Ace/top-trump leads (`S:1047-1060`), then Reckoner's unload-honours rule (`R:673-676`) and the endgame lose-all rule.
3. *The Counter* — "Remembers every card and plays the odds." Strategic's bucket expectation with memory (`S:794-981`), safe-to-run factor (`S:983-1016`), Tactician's void probability and remaining-higher counts (`T:306-356`, `563-615`). This personality's edge depends most on memory, so it would be the one most visibly affected by the medium/weak difficulty levels.
   New work: a common bidding core with per-personality bias, since tempo alone does not differentiate bids.

**Set C — attitude to the other players (most distinct to a human; most new work)**

1. *The Loner* — "Only cares about making its own bid." This is what all three existing AIs do; any of the existing engines fits (Strategic/Reckoner scoring is the most complete).
2. *The Spoiler* — "If it cannot make its bid, it makes sure others miss theirs." Needs new logic using `bids` and `tricks_won` of other seats; reusable parts: would-win-now, win certainty, void detection, players-left-to-act, cheapest-winner / lowest-loser.
3. *The Gambler* — "Bids big, picks trumps, and adapts to the scoreboard." Tactician/Reckoner pick-side bidding plus new score-aware risk adjustment (no existing code reads `scores`).

A hybrid is possible: take the bidding temperaments of Set A (already distinct in the code) and attach one distinctive play habit from Set B or C to each, so that each personality differs in both the auction and the play.
