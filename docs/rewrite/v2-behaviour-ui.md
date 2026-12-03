# Nommie v2 game room: behaviour specification (UI)

Scope: what the v2 frontend game room does and the rules behind it, written so it can be rebuilt without reading v2. Architecture is deliberately not assessed.

Method and confidence:

- Everything here comes from reading source, tests, CSS and message files. Nothing was built, run, or viewed in a browser.
- Statements marked **(inference)** are conclusions drawn from the code about what would be seen on screen; they were not observed.
- Statements without that mark are direct readings of code with a file:line reference.

Path abbreviations (all relative to the v2 repo root):

| Abbreviation | Path |
|---|---|
| `FE/` | `apps/frontend/` |
| `GC/` | `apps/frontend/app/game/[gameId]/_components/` |
| `GR/` | `apps/frontend/app/game/[gameId]/_components/game-room/` |

Tailwind breakpoints are the defaults (no override in `FE/tailwind.config.js`): `sm` 640px, `md` 768px, `lg` 1024px. Default Tailwind `transition` = 150ms `cubic-bezier(0.4, 0, 0.2, 1)`.

Data model the UI consumes (`FE/lib/game-room/types.ts:1-110`):

- `Seat` = 0..3. `Card` = string, rank characters followed by one suit letter (`S`, `H`, `C`, `D`); ten is `T` (e.g. `TS`, `QH`, `2C`).
- `Trump` = `CLUBS | DIAMONDS | HEARTS | SPADES | NO_TRUMPS`.
- Phases: `Init`, `Bidding`, `TrumpSelect`, `Trick`, `Scoring`, `Complete`, `GameOver`.
- Trick phase data: `trick_no`, `leader`, `current_trick: [Seat, Card][]` (in play order), `to_act`, `playable: Card[]` (server-computed legal cards), `last_trick`.
- Bidding data: `to_act`, `bids[4]` (null = not yet bid), `min_bid`, `max_bid`, `last_trick`, `previous_round` (bids and tricks won of the round just finished).
- Viewer data: `seat` (null for spectators), `hand`, `bidConstraints.zeroBidLocked`.

---

## 1. Screen inventory

The game room view switches on phase (`GC/game-room-view.tsx:519`, `:714`, `:843`). All three screens sit inside `PageContainer` (`FE/components/PageContainer.tsx:9-19`): `max-w-6xl` (1152px) centred, vertical gap 24px, padding 16px sides / 24px top / 48px bottom, becoming 24px sides / 32px top at ≥640px. Play and game-over override bottom padding to 64px.

Above every screen: the global sticky header (section 8.6). Below/over every screen: the toast stack (section 8.4).

### 1.1 Setup / pre-game (phase `Init`) — `GC/game-room-view.tsx:519-712`

Top hero card (`FE/components/PageHero.tsx`): column below 1024px, two columns at ≥1024px (intro flex 1.35; aside max width 384px).

- Intro: kicker "Setup · Game {id}", title "Add players", description paragraph, then the Ready panel.
- Ready panel (`GR/ReadyPanel.tsx`): three states.
  - No ready state available: dashed box "Ready controls will appear once interactions are available."
  - Viewer cannot ready (not seated or not Init): "Game in play / Actions surface here when the table needs you."
  - Otherwise: title "Ready up", description, and a full-width toggle button. Not ready: primary colour, label "I'm ready". Ready: muted colour, label "Mark not ready". While the request is pending: disabled at 50% opacity, label "Marking…" / "Unmarking…". The button toggles readiness both ways (`GC/hooks/useGameRoomActions.ts:69-103`).
- Aside: three stat cards in a row at ≥640px (stacked below): "Total players" `filled/total`, "AI players" count, "Ready players" `ready/total` (`:543-559`). A seat counts as filled if it has a human or an AI (`:158-159`).
- Quick actions box (2 columns at ≥640px): "Manual sync / Refresh game state" (label becomes "Refreshing…" and disabled while refreshing), "Share link / Copy invite" (copies `window.location.href`; success toast "Invite link copied", failure toast "Could not copy link. Please copy from the address bar." — `GC/game-room-client.tsx:178-188`), "Leave game / Leave" (destructive hover colours; "Leaving..." while pending).
- Screen-reader-only span containing the raw phase name (`:688`).
- Error banner (if any): warning-coloured rounded box with message and optional `traceId: …` line (`:690-699`).
- Lower section: column below 1024px; at ≥1024px seat list (flex 1) beside AI manager (flex 0.8).
  - Seat list (`GR/SetupSeatList.tsx`): "Seating / Who is sitting where". One row per seat in seat order 0..3: "Seat N", name (or "Waiting for player" when empty), a Ready / Not ready pill (success colour when ready), a status pill "AI player" / "Human player" / "Open seat", and for the viewer's own seat a "Your seat" pill plus primary-tinted border/background.
  - AI manager (`GR/AiSeatManager.tsx`): only the host gets controls, and only in Init (`GC/game-room-client.tsx:84-87`). Non-hosts see a dashed box "The host is configuring AI players for this game…". Host view: kicker "AI Seats", summary pill "{bots} bots · {filled}/{total} seats filled", "Add AI" button (adds the registry default profile; spinner while pending), "Defaults to {profile}" text, registry error box, a list of AI seats each with seat label, name, "Running {profile} · v{version}", a profile `<select>` (changing it updates the seat) and a bin icon button to remove; empty state text; footer "{n} open seats waiting for players" / "All seats filled".

### 1.2 Play (phases `Bidding`, `TrumpSelect`, `Trick`, and also `Scoring` / `Complete`) — `GC/game-room-view.tsx:843-990`

Two regions:

1. Table section, in this vertical order (gap 24px):
   - Optional caption "Last round's final position" (only in Bidding when a previous trick exists; section 5.6).
   - Seats and trick area (grid at ≥640px, list-then-trick below 640px; section 2).
   - The viewer's hand panel (only when the viewer is seated and holds at least one card — `:888`).
2. Aside, in this vertical order (gap 16px):
   - Phase action panel (`GR/PlayerActions.tsx`): Bidding → bidding panel; TrumpSelect → the same panel in trump mode; Trick → "Last trick" panel; any other phase → placeholder "Table actions / Waiting for next phase / Interactive controls will surface here…".
   - Score sidebar (section 7).
   - "Leave game / Leave" button.

The score-history dialog is mounted alongside and opened from the sidebar.

### 1.3 Game over (phase `GameOver`) — `GC/game-room-view.tsx:714-841`

Content is constrained to `max-w-4xl` (896px), centred.

- Header card (gradient card→muted, rounded 24px, padding 24px/32px): title "Game complete", description "All 26 rounds played. Here's how the table did.", and a winner chip: 🏆 + label "Winner" (one) or "Winners" (several) + names joined by ", ". The chip is omitted when all four seats tie (`:729`). Winners are every seat whose total equals the maximum of `scores_total` (`:358-362`). Names use the display-name rule, so the viewer appears as "You".
- Body grid: one column below 1024px; `[1fr 320px]` at ≥1024px.
  - Left: game-over statistics (section 7.5), or a placeholder box "Loading history…" / "No completed rounds yet…" when history is unavailable.
  - Right: the score sidebar (phase title "Game over", "Turn None", no round facts) and the Leave button.

### 1.4 Spectator view

A spectator is a viewer with `seat === null`. Differences from a player:

- Breadcrumb label has " (spectating)" appended (hard-coded English, `FE/app/game/[gameId]/page.tsx:100-102`).
- No hand panel (`GC/game-room-view.tsx:888`).
- Seats are oriented as if seat 0 were at the bottom (`:188`, `:496`); no seat is marked as the viewer; the bottom seat's badge reads "South seat" (`GR/SeatCard.tsx:30-35`).
- Bidding panel: no form; subtitle "{name} is bidding. Everyone's bids stay visible below."; badge "Waiting for {name}" (`GR/BiddingPanel.tsx:298-320`, `:340`).
- Trump phase: no selection form; "{name} is choosing the trump suit…".
- Trick phase: "Last trick" panel as for players.
- All names are real names (never "You").
- Leave does not ask for confirmation (`GC/hooks/useGameRoomActions.ts:221-236`).
- In setup: Ready panel shows the "Game in play" variant because `canReady` requires a seat (`GC/hooks/useGameRoomReadyState.ts:15-16`).

### 1.5 Other states

- Join failure (`GC/GameJoinErrorClient.tsx`): full-screen dimmed overlay with a small card: title/message chosen by error (`GAME_NOT_FOUND`/404 → "Game not found"; `PHASE_MISMATCH` → "Game already in progress"; `VALIDATION_ERROR` → "Game is full"; otherwise generic) and one button "Back to lobby".
- Route loading skeleton (`FE/app/game/[gameId]/loading.tsx`): pulsing grey blocks approximating header, a 3×3 seat/trick grid, hand, actions and sidebar.
- Backend not ready: full-page overlay replacing the whole UI (section 8.5).

---

## 2. Layout rules

### 2.1 Page-level arrangement by width

| Width | Arrangement (play screen) |
|---|---|
| ≥1024px | Two columns: table section `minmax(0,1fr)` + aside fixed 320px, gap 24px (`GC/game-room-view.tsx:846`). Aside is `position: sticky; top: 24px`, aligned to start (`:907`). |
| <1024px | Single column: table section first, then the aside's panels stacked full-width underneath. The bidding / trump panel is therefore **below the hand**; reaching it needs scrolling on short screens. Nothing collapses into a drawer or tab. |

There are no drawers, tabs, accordions or off-canvas panels anywhere in the game room. The only collapsible element is the scoreboard `<details>` (open by default). The only modal is the score-history dialog.

### 2.2 Seats around the table

Orientation rule (`GR/utils.ts:56-65`): `relative = (seat − viewerSeat + 4) mod 4`; 0 → bottom (viewer), 1 → left, 2 → top, 3 → right. Seats increasing by one therefore run clockwise from the viewer: bottom → left → top → right.

**≥640px — cross layout** (`GC/game-room-view.tsx:860-872`, `GR/SeatCard.tsx:21-28`): a CSS grid, gap 12px, columns `minmax(0,1fr) minmax(0,2.2fr) minmax(0,1fr)`, rows `auto 1fr auto`.

| Cell | Content |
|---|---|
| column 2, row 1 | top seat card |
| column 1, row 2 | left seat card |
| column 2, row 2 | trick area (fills cell width) |
| column 3, row 2 | right seat card |
| column 2, row 3 | bottom (viewer) seat card |

Each seat card is centred in its cell both ways and sized to its content (`w-fit`). Corner cells are empty.

**<640px — list layout** (`:874-886`): the grid is hidden; instead a 2-column grid (gap 12px) of the four seat cards at full cell width, sorted bottom (viewer), right, top, left (`GR/utils.ts:26-31`), followed by the trick area full width. So the rows read: viewer | right, then top | left.

Seat card content (`GR/SeatCard.tsx:42-82`): rounded 12px, 2px border, card background at 80%, padding 12px/8px, 14px text, backdrop blur.

- Badge line, 10px uppercase, letter-spacing 0.4em: "Top seat" / "Left seat" / "Right seat" / "South seat". Hidden below 640px. Not rendered for the viewer's own seat.
- Name, 14px semibold. Always the real player name, including for the viewer.
- Pills (10px, rounded full, overlay 20% background): "Bid {n}" when a bid is a number; "Won {n}" when tricks-won is a number.
- For the viewer only: a "You" pill in success colours. Hidden below 640px. **(inference)** below 640px nothing on the seat list marks which seat is the viewer's other than its first position.
- Active seat (whose turn): border primary 60%, background primary 10%, inset primary shadow. Inactive: border at 60% of border colour. A plain 150ms transition; no pulse.

Which bid / tricks numbers the seat cards show (`GR/utils.ts:206-233`, `GR/phase-helpers.ts:71-84`):

- Bidding phase when `previous_round` exists (round 2 onward): the **previous round's** bids and tricks won, for the whole bidding phase. The current round's bids are shown only in the bidding panel.
- Bidding phase of round 1: live bids from `phase.data.bids` and `tricks_won` (all 0, so "Won 0").
- Other phases: `round.bids` and `round.tricks_won`.

### 2.3 Table section frame

At ≥640px (decided by a JS media query, `GC/game-room-view.tsx:228`, `:848-852`) the table section gets a frame: class `card-wrapper`, corner radius 40px, 1px border, padding 24px sides / 44px top / 24px bottom, elevated shadow. Background of `card-wrapper`: light = vertical gradient muted → card → muted; dark = felt-base colour at 95% (`FE/app/globals.css:394-405`). Below 640px there is no frame and no padding: seats, trick area and hand sit directly on the page background.

### 2.4 Trick area box

Rounded 32px, 1px border, overlay colour at 25%, horizontal padding 16px, backdrop blur, elevated shadow, content centred (`GR/TrickArea.tsx:548-561`). Height is always computed from card size so the box does not jump as cards arrive (`:525-530`); see section 5.2 for the numbers.

Header strip inside the trick area (`GR/TrickArea.tsx:562-578`, `GR/TrickAreaHeader.tsx`): shown only **below 1024px** and only when a round exists. Positioned absolutely at the top (inset 16px left/right, top = top padding). Two pills 28px high: left "{sum of bids}/{hand size}" (11px semibold); right the trump (suit symbol at 24px in its suit colour, or "NT" for no trumps, or "—" when undeclared). At ≥1024px this strip is hidden because the sidebar beside the table shows the same facts.

### 2.5 Hand panel

Full width of the table section. Rounded 28px, 1px border, card colour 80%, padding 16px, gap 12px, backdrop blur (`GR/PlayerHand.tsx:402-407`). Header row then the card viewport. The viewport's width drives the card layout (section 3). Its min-height is set from the layout (one row 136px, two rows 203.2px) with 16px top / 8px bottom padding and overflow visible.

Approximate viewport width available to cards **(inference from padding arithmetic)**: below 640px ≈ window width − 66px (32 page padding + 32 panel padding + 2 border); 640–1023px ≈ window width − 132px; at ≥1024px ≈ min(window, 1152) − 476px. The `body` also reserves scrollbar gutters on both sides (`scrollbar-gutter: stable both-edges`, `FE/app/globals.css:304`), which reduces these further on platforms with classic scrollbars.

### 2.6 Every breakpoint and what changes

JS media queries (via `FE/hooks/useMediaQuery.ts`, a `matchMedia` subscription that re-renders on change):

| Query | Where | Effect |
|---|---|---|
| `min-width: 320px` | `GR/PlayerHand.tsx:273`, `:519` | "Legal:" pill in the hand header is shown. Below 320px it is hidden in confirmation mode but still shown in immediate-play mode. |
| `min-width: 380px` | `GR/TrickArea.tsx:451` | Below 640px only: at ≥380px trick cards sit level with the header strip (cards in the centre, pills at the edges); below 380px the cards are pushed down beneath the header strip and the box is 36px taller. |
| `min-width: 400px` | `GR/PlayerHand.tsx:272`, `:411-424` | Hand title "Your hand" and the status line are shown. Below 400px both are removed (the play button and legal pill remain). |
| `min-width: 640px` | `GC/game-room-view.tsx:228` | Table frame on/off (2.3). |
| `min-width: 640px` | `GR/TrickArea.tsx:450` | Trick cards: diamond by seat (≥640) vs overlapping row by play order with name labels (<640). Padding 16/16 vs 8/6. |

CSS breakpoints:

| Width | Effect |
|---|---|
| `html { min-width: 220px }` | Minimum supported layout width (`FE/app/globals.css:295-297`). Narrower windows scroll horizontally. |
| 275px / 350px | Header "next game" button label: "▶" only below 275px; "▶ Next" from 275px; "▶ Next Game" from 350px (`FE/components/ResumeGameButton.tsx:31-38`). |
| 640px (`sm`) | Seat cross vs list (2.2). Seat badges and "You" pill appear. Play button label "Play card" → "Play selected card"; legal pill label "Legal:" → "Legal cards:" (`GR/PlayerHand.tsx:463-466`, `:526-527`). Page padding 16→24px sides, 24→32px top. Header shows the word "Nommie" and the breadcrumb trail. Setup stat cards 1→3 columns; quick actions 1→2 columns; game-over stat grids 1→2 columns. |
| 768px (`md`, max-width) | Page background simplifies to a vertical gradient and the felt texture overlays drop to 8% opacity (`FE/app/globals.css:425-443`). AI seat rows switch from stacked to one line at ≥768px. |
| 1024px (`lg`) | Two-column page with sticky 320px aside (2.1). Trick-area header strip hidden. Setup hero and lower section become two columns. Game-over body becomes two columns. |
| 1152px | Content stops growing (`max-w-6xl`). Game over stops at 896px. |

Orientation: there is no orientation or height-based rule anywhere (no `orientation`, `min-height` or `max-height` media queries). Landscape phones simply get the width-based layout for their width.

Resizing: the hand and the trick-card scale respond continuously through `ResizeObserver` on the hand viewport (`GR/PlayerHand.tsx:344-366`, `GC/game-room-view.tsx:464-486`); everything else responds through CSS or `matchMedia` change events.

### 2.7 What scrolls

- The page scrolls vertically as a normal document. Header is sticky at the top.
- Score-history dialog body: max-height 60vh with vertical scroll.
- Nothing else has its own scroll region. The hand never scrolls; it overlaps, wraps to two rows, then scales (section 3).

---

## 3. The hand layout engine

Two parts: a pure structural step that decides rows and order (`GR/layout-engine.ts`), and a geometry step that turns rows into pixel positions and a scale (`GR/PlayerHand.tsx:33-185`). A third, separate function computes the scale used by the trick area (`GR/utils.ts:236-342`).

### 3.1 Constants

| Name | Value | Source |
|---|---|---|
| Card (md) width × height | 80 × 112 px | `GR/PlayingCard.tsx:12-16` |
| `CARD_PADDING` | 8 px (2px selection border + 2px padding, each side) | `GR/PlayerHand.tsx:35` |
| `EFFECTIVE_CARD_WIDTH` | 88 px | `:36` |
| `MAX_OVERLAP` | 80 − 17 = 63 px (at most, 25px of each covered card stays visible) | `:66`, `GR/layout-engine.ts:198` |
| `MIN_OVERLAP` | 4 px | `:65` |
| `AESTHETIC_OVERLAP` | 8 px | `:67` |
| `BLEND_THRESHOLD` | 20 px | `:38` |
| `ROW_OVERLAP` | 0.4 × 112 = 44.8 px | `:41` |
| Second-row top offset | 112 − 44.8 = 67.2 px | `:162` |
| `SELECTED_CARD_LIFT` | 8 px | `:42` |
| `MIN_SCALE` | 0.75 | `:43` |
| Bottom-row z-index base | 100 (top row base 0) | `:158-164` |
| Viewport min-height | one row: 112 + 16 + 8 = 136 px; two rows: 112 + 67.2 + 16 + 8 = 203.2 px | `:176-178` |

Minimum width for `n` cards in one row at maximum overlap: `minWidth(n) = 88 + (n − 1) × 25` (n ≤ 1 → 88). Examples: 8 → 263, 10 → 313, 13 → 388.

### 3.2 Structural step: `computeLayout(cards, viewportWidth) → { topRow, bottomRow }`

Inputs: the hand in the order received, and the viewport width in px. Output: two ordered card lists (bottom may be empty).

Preliminaries (`GR/layout-engine.ts:10-63`):

- Canonical suit order and index: S=0, H=1, C=2, D=3. Red suits: H, D. Black: S, C.
- Cards are grouped by suit (last character). **Within a suit the incoming order is preserved**; the engine never sorts by rank. (The v2 backend deals hands sorted ascending by rank within suit — `apps/backend/src/domain/dealing.rs:88`, `apps/backend/src/domain/cards_types.rs:50-82` — so in practice ranks run low → high, left → right.)
- Trump has no effect on ordering or grouping.
- "Adjacency violation" = two neighbouring suit groups in a row with the same colour (`:87-97`).
- `arrangeRowGroups(groups)` (`:100-133`): 0–1 groups unchanged; exactly 2 groups → canonical index order; 3 or 4 groups → try every permutation, keep the one with fewest violations, ties broken by lexicographically smallest index sequence.
- `orderRows(a, b)` (`:175-191`): the longer row is the top row; if equal length, the row whose first card has the lower suit index is the top row.
- `isBalanced(a, b)`: `|a − b| ≤ 2` (`:76-78`).

Algorithm:

0. **One row** (`:218-227`): if `cards.length == 0` or `viewportWidth ≥ minWidth(cards.length)`, return a single row: non-empty suit groups arranged by `arrangeRowGroups`. Resulting orders: all four suits → S H C D; missing hearts → S D C; missing clubs → H S D; missing spades → H C D; missing diamonds → S H C; two suits → canonical order even if same colour.
1. **Two suits per row, alternating colours** (`:242-261`):
   - Candidate A: rows {S,H} and {C,D}; if `isBalanced(nS+nH, nC+nD)` return `orderRows([S,H], [C,D])`.
   - Candidate B: rows {S,D} and {H,C}; if `isBalanced(nS+nD, nC+nH)` return `orderRows([S,D], [H,C])`.
2. **One suit alone, three together** (`:263-288`): for each suit X in order S, H, C, D: if `isBalanced(nX, total − nX)`, the other three suits form a row with the odd-coloured suit in the middle and the two same-coloured suits at the ends in canonical order; return `orderRows([X], thatRow)`.
3. **Blacks together, reds together** (`:290-296`): if `isBalanced(nS+nC, nH+nD)` return `orderRows([S,C], [H,D])`.
4. **Split exactly one suit** (`:298-426`):
   - Split suit X = the suit with most cards (ties → earliest in S, H, C, D).
   - Let `other = total − nX`, `tSmall = floor(total/2)`, `tLarge = ceil(total/2)`. Candidate split sizes `k` (cards of X kept in fragment A = first `k` cards of X; fragment B = the rest): `tSmall − other` and `tLarge − other`, each kept only if `1 ≤ k < nX`. If neither qualifies and `nX > 1`, use `k = clamp(round(nX/2), 1, nX − 1)`.
   - For each `k`, evaluate these row pairings: (a) all three other suits + fragment A in one row, fragment B alone in the other; (b) for each other suit M: (the two remaining other suits + fragment A) in one row, (fragment B + M) in the other.
   - Each row is ordered with `arrangeRowGroups`, rows are ordered with `orderRows`, and the option is scored by, in priority order: fewest total adjacency violations; then smallest `|top − bottom|`; then smallest `topFirstSuitIndex × 10 + bottomFirstSuitIndex`. The first option evaluated wins ties.

Tests covering this: `FE/test/components/layout-engine.test.ts` (one-row canonical order and colour alternation `:27-51`; step 1 both candidates `:55-93`; step 2 with a 6-card suit `:119-132`; step 4 split `:204-246`). The test file notes that step 3 is hard to reach (`:137-200`).

### 3.3 Geometry step: `computeLayoutPositions(cards, viewportWidth)`

(`GR/PlayerHand.tsx:124-185`)

1. `structure = computeLayout(cards, viewportWidth)`.
2. Scale: `maxReq = max(minWidth(topCount), minWidth(bottomCount))`. If `viewportWidth < maxReq` then `scale = max(0.75, viewportWidth / maxReq)`, else 1.
3. `effectiveWidth = viewportWidth / scale`.
4. For each row independently (`:97-122`) with `n` cards:
   - `overlap = overlapForRow(effectiveWidth, n)` (below).
   - `step = 88 − overlap`; `rowWidth = 88 + (n − 1) × step`; `startLeft = (effectiveWidth − rowWidth) / 2` (row centred).
   - Card `i`: `left = startLeft + i × step`; `top = 0` (top row) or `67.2` (bottom row); `zIndex = base + i` (base 0 top row, 100 bottom row). Later cards therefore cover earlier ones, and the bottom row covers the lower 40% of the top row.
5. Result: per-card `{left, top, zIndex}`, the min-height from 3.1, and the single `scale` applied to every card.

`overlapForRow(width, n)` (`:61-95`):

- `n ≤ 1` → 0.
- `space = width − 88n`.
- `space ≥ 20` → 8 (comfortable: fixed slight overlap, hand centred with spare room at the sides).
- `0 < space < 20` → `8 + (4 − 8) × (1 − space/20)`; i.e. it slides from 8 at `space = 20` down to 4 at `space = 0`.
- `space ≤ 0` → `clamp((88n − width)/(n − 1), 4, 63)`.

Rendering of each card (`:583-641`): absolutely positioned button at `left`/`top`, `transform-origin: top left`, `transform: scale(scale)`; cards without a computed position (first paint) are not rendered.

Resulting behaviour as the hand narrows: cards sit with an 8px overlap and are centred → overlap grows until only 25px of each card shows → the hand breaks into two rows (the top row being the longer) → rows compress the same way → finally the cards shrink, to no less than 75%.

Which hand sizes need two rows **(inference from 2.5 and 3.1)**: on a 360px-wide phone (≈294px viewport) one row holds up to 9 cards; 390px → 10; 414px → 11; 13 cards fit one row from roughly 455px window width upward (always at ≥640px).

### 3.4 Trick-area card scale: `calculateCardScale(viewportWidth, cardCount)`

(`GR/utils.ts:300-342`; fed by a `ResizeObserver` on the hand viewport, `GC/game-room-view.tsx:461-486`.) The trick-area cards shrink in step with the hand so the table stays proportionate.

- 0 cards → 1. Fits one row (`viewportWidth ≥ minWidth(n)`) → 1.
- Otherwise assume rows of `ceil(n/2)` and `n − ceil(n/2)` (not the engine's real rows). Compute each row's overlap with `overlapForRow(viewportWidth, rowCount)`. If either row is at maximum overlap (within 0.1 of 63) and `viewportWidth < max(minWidth(topCount), minWidth(bottomCount))`, scale = `max(0.75, viewportWidth / thatMax)`; else 1.
- The scale is only recomputed while the viewer holds cards; spectators always get 1.

---

## 4. Player hand

Source: `GR/PlayerHand.tsx`; wiring in `GC/game-room-view.tsx:220-229`, `:364-450`, `:888-904`.

### 4.1 When it is shown

Whenever the viewer is seated and has at least one card, in every non-setup, non-game-over phase. During Bidding and TrumpSelect it is a non-interactive preview.

### 4.2 Ordering

- Visual order is produced entirely by the layout engine (section 3.2): suit groups in S, H, C, D order, permuted so colours alternate where possible; within a suit, server order (ascending rank).
- Trump does not change the order and trump cards are not marked.
- DOM order (and therefore keyboard Tab order) is the server's hand order, not the visual order (`:550`). The backend's sort order is clubs, diamonds, hearts, spades (`apps/backend/src/domain/cards_types.rs:5-11`), so Tab order differs from left-to-right visual order.

### 4.3 Enabled / disabled and how legality shows

A card button is disabled when any of: not Trick phase; viewer has no play state; the card is not in the server's `playable` list; it is not the viewer's turn to act now; a play request is pending (`:553-558`).

"Can act now" = Trick phase and `to_act` is the viewer and (no trick pause is running, or the viewer leads the next trick) (`:211-219`).

Visuals:

- Disabled and not selected → dimmed: `grayscale(60%) brightness(0.75)` plus saturation 75% (`GR/PlayingCard.tsx:90-92`), and a not-allowed cursor.
- Enabled → full colour.
- Consequences: outside the viewer's turn the **entire hand is dimmed**, including throughout bidding and trump selection. On the viewer's turn legal cards are bright and illegal ones dimmed. This brightening is the main "your turn" signal in the hand.

"Legal" pill in the hand header (`:275-324`, `:519-534`), shown in Trick phase for seated viewers (subject to the 320px rule): label "Legal:" / "Legal cards:" then a value:

- "—" when no lead has been played yet in the current trick, or when a trick pause is running and the viewer is not the next leader.
- "all" when the viewer is the leader acting during a pause, or when the viewer holds no card of the led suit.
- The led suit's letter (S / C / H / D, translatable) when the viewer holds at least one card of the led suit.
- The value is derived in the client from the first card of `current_trick` and the hand, independently of the server's `playable` list.

### 4.4 Selection and confirmation

Setting "card confirmation" on (default) — two-step:

- Clicking an enabled card selects it; clicking the selected card again deselects it; clicking another enabled card moves the selection (`:387`).
- Selected card: lifts 8px × scale, scales to 1.1 × scale (plus 1.02 on the inner card), z-index + 1000 so it clears neighbours in both rows, and gains a 2px primary-colour outline ring (rounded 1.45rem, 2px gap). It is not dimmed. `aria-pressed="true"`.
- A "play" button sits in the centre of the hand header (`:428-517`). Its label and state:

  | Condition (first match) | Label | Enabled |
  |---|---|---|
  | play request pending | "Playing…" | no |
  | viewer can act now | "Play card" (<640px) / "Play selected card" (≥640px) | only when a playable card is selected |
  | viewer's turn but blocked by the trick pause | "Pausing..." | no |
  | someone else's turn | "Waiting for {name}" | no |
  | fallback | "Waiting for next player" | no |

  Style: primary background, rounded 16px, 14px semibold, primary glow shadow; disabled = primary at 40%.
- Pressing the button plays the selected card and clears the selection.
- Selection is cleared by: a pointer-down anywhere in the document outside the cards and the play button (elements carrying `data-selected-card-exempt`; `GC/game-room-view.tsx:364-384`); leaving Trick phase; the selected card ceasing to be playable (including when a trick pause empties the playable list) (`:413-429`); a successful play.

Setting "card confirmation" off — immediate play:

- No play button is rendered.
- Clicking an enabled card plays it at once (`:379-385`).
- The header shows a status line instead (only at ≥400px): "Tap a legal card to play immediately." when the viewer can act; "Pausing..." when it is the viewer's turn but the trick pause blocks it; "Waiting for {name}" / "Waiting for next player" otherwise (`:236-269`). The line is `aria-live="polite"`.

In confirmation mode no status line is ever shown (the status equals the internal "read-only preview" text, which is suppressed, `:417`).

On play (`FE/hooks/mutations/useGameRoomMutations.ts:291-331`): the card is removed from the hand and appended to the current trick immediately (optimistic), before the server answers. On failure the previous state is restored and an error toast appears. On success a "Card played" toast appears.

### 4.5 Hover, focus, touch, keyboard

- Hover (mouse enter, not selected): card rises 1px × scale, scales to 1.05 × scale, z-index + 50; reverts on mouse leave (`:612-623`). Applied by direct style mutation.
- All transform changes animate over 300ms ease-out (`:601`). `left`/`top` changes are not animated: when a card leaves the hand the rest jump to their new positions.
- Focus: cards are native buttons. Focus-visible shows a 2px primary ring at 60% (`:600`). Disabled cards cannot be focused.
- Keyboard: Tab / Shift+Tab move between enabled cards (in server order, see 4.2); Enter or Space activates (select, or play in immediate mode). In confirmation mode the play button is reachable by Tab (it precedes the cards in DOM order). There are no arrow-key, number-key or shortcut handlers.
- Touch: no touch-specific handling; taps are clicks. There is no drag, swipe or long-press behaviour.

---

## 5. Trick area

Source: `GR/TrickArea.tsx`, `GR/LastTrickCards.tsx`, `GR/LastTrick.tsx`.

### 5.1 Content states (first match wins, `GR/TrickArea.tsx:580-758`)

1. Last-trick display (see 5.6).
2. No cards to show: a centred message — "Waiting for {name} to bid" (Bidding), "Waiting for {name} to choose trumps" (TrumpSelect), "Waiting for {name} to lead" (Trick) — and in Trick phase a second line "Trick {n} of {hand size}" (`:225-245`, `:589-602`). `{name}` is "You" for the viewer.
3. Cards, ≥640px: diamond by seat.
4. Cards, <640px: overlapping row by play order with name labels.

### 5.2 Box height

With `s` = card scale (section 3.4, clamped to 0.01–1):

- ≥640px: `60 + 112·s` content + 16px top + 16px bottom padding → 204px at `s = 1` (`:149-155`, `:533-538`).
- 380–639px: `143.2·s + 27` content + 8 top + 6 bottom → 184.2px at `s = 1`.
- <380px: `143.2·s + 63` content + 8 + 6 → 220.2px at `s = 1`.

(The <640px content height is `112s + 11.2s + 13 + 20s + 28 + 16 + 6`, minus 36 at ≥380px; constants at `:23-40`, formula `:166-181`.)

### 5.3 Card positions, ≥640px (diamond)

(`:603-651`.) A 154 × 154px positioning box centred in the area. Each card (md size, 80 × 112) is centred on the box centre and then offset by the **seat's orientation relative to the viewer**:

| Orientation | Offset |
|---|---|
| top | 30px up, plus a horizontal jitter |
| bottom (viewer) | 30px down, plus a horizontal jitter |
| left | 34px left, plus a vertical jitter |
| right | 34px right, plus a vertical jitter |

- Then `scale(s)` about the card centre when `s ≠ 1`.
- z-index = 20 + play order, so later plays lie on top. Cards overlap heavily in the centre.
- No name labels (the surrounding seat cards identify players).
- Jitter (`:453-514`): each of the four positions gets a signed offset of 1–5px, pseudo-random but fixed for a given trick number, so every trick looks slightly differently "thrown" and the cards do not move during a trick. If top and bottom would get identical offsets the bottom one is negated; likewise left/right. Generator: `base = trickNo × 12345 + 67890`; value `i` = advance `seed = (seed × 1103515245 + 12345) & 0x7fffffff` `i + 1` times from `base`, divide by `0x7fffffff`; direction = value < 0.5 ? −1 : +1; amount = `floor(value × 5) + 1`; values 0–7 are used for top-dir, top-amount, bottom-dir, bottom-amount, left-dir, left-amount, right-dir, right-amount. (The multiplication exceeds exact double precision, so identical output requires the same floating-point arithmetic.)

### 5.4 Card positions, <640px (row)

(`:652-758`.) Position depends on **play order, not seat**. With `w = 80·s`, `h = 112·s`, horizontal offsets from the area's centre line:

| Play order | Horizontal offset | Vertical offset |
|---|---|---|
| 1st | −0.9·w | 0 |
| 2nd | −0.3·w | −0.10·h (raised) |
| 3rd | +0.3·w | 0 |
| 4th | +0.9·w | −0.12·h (raised) |

- Adjacent cards therefore overlap by 40% of a card width, in a low-high-low-high zigzag, left to right in the order played.
- Vertical centre of each card-plus-label unit: `gapAbove + 0.1·h + (h + 13 + 20·s)/2`, where `gapAbove` = 44px below 380px width (clears the header strip) or 8px at 380–639px.
- Under each card, 13px below it: the player's name, 10px semibold uppercase, letter-spacing 0.3em, shortened to at most 8 characters (rule in 5.8). The viewer's label is "You".
- z-index = 20 + play order. The whole unit (card, gap, label) is scaled by `s`.

### 5.5 Play animation and winner indication

- There is **no play animation** in the trick area: a played card simply appears at its position on the next render. No flight from hand or seat, no fade.
- There is **no explicit winner indication**: no highlight on the winning card, no winner text, no sweep of cards toward the winner. What changes when a trick completes: the winner's "Won {n}" pill increments, the winner becomes the active seat (highlighted seat card; "Turn {name}" in the sidebar), and the completed trick stays on show for the pause.

### 5.6 Trick-complete pause

(`GR/TrickArea.tsx:247-401`; lifted state in `GC/game-room-view.tsx:223-226`, `:386-409`; hand gating in `GR/PlayerHand.tsx:211-219`.)

- Trigger: while in Trick phase, `trick_no` is higher than on the previous render, no pause is already running, and `last_trick` holds 4 cards.
- Duration: the user setting "trick display duration" in seconds. `null` → default **2.0 s**; `0` → no pause at all; any other value → that many seconds (× 1000 ms). The client applies no upper limit.
- During the pause the trick area shows the **completed trick's four cards** (taken from `last_trick`) in the normal card layout, using the completed trick's number for jitter so the cards do not shift between "fourth card played" and "pause".
- Incoming updates during the pause are applied to state immediately but the new trick's cards are **not displayed** until the pause ends; they then appear together. Seat cards, sidebar trick number, "Won" pills and the "Last trick" side panel update immediately.
- What is blocked: if the viewer is **not** the leader of the next trick, the viewer's playable list is treated as empty for the duration (all cards disabled/dimmed, selection cleared), and if it is already the viewer's turn the play button / status reads "Pausing...". The legal pill shows "—".
- What is not blocked: if the viewer **is** the leader of the next trick, they can select and play straight away (legal pill shows "all"). When their lead card appears in `current_trick`, the pause is cancelled immediately and the new trick is shown.
- The pause is also cancelled if the phase leaves Trick.
- The timer is not restarted or extended by updates arriving during the pause. A further trick completing during a pause does not start another pause.
- Not paused: the **last trick of a round** (the phase changes, so the trick number does not increase), and whatever state is present on initial load or reload.
- End of pause: paused cards are dropped, the live `current_trick` is shown, and the hand is ungated.

### 5.7 Last-trick display

Two places.

**In the trick area, between rounds** (`GC/game-room-view.tsx:436-439`, `GR/TrickArea.tsx:198-207`, `:580-588`): in Bidding phase, when `last_trick` is non-empty (i.e. from round 2 on), the trick area shows the final trick of the previous round for the entire bidding phase, and a caption "Last round's final position" (12px uppercase, letter-spacing 0.35em, left-aligned) appears above the seat grid. Seat cards meanwhile show the previous round's bids and tricks (2.2). In TrumpSelect the trick area reverts to the waiting message. In round 1 bidding there is no previous trick, so the waiting message shows.

**In the aside during Trick phase** (`GR/LastTrick.tsx`): a panel titled "Last trick" showing the previous trick of the current round, or "No trick completed yet." before the first trick completes.

Both use the same diamond component (`GR/LastTrickCards.tsx`): 154 × 154px box inside a block of min-height 200px with 32px vertical padding; **small** cards (56 × 80); offsets top −30px, bottom +30px, left −34px, right +34px by seat orientation relative to the viewer; z-index 20 + play order; no jitter; no scaling. Transform changes on these cards transition over 300ms. The aside version adds name labels outside the box (10px semibold uppercase, 0.3em spacing): above for top, below for bottom (both max 18 characters), left and right of the box for the side seats (max 8 characters). The trick-area version has no labels.

### 5.8 Name shortening

`shortenNameForDisplay(name, max)` (`GR/utils.ts:120-174`): return the first form that fits `max` characters — full name; "First M Last" (3+ words) or "First L" (2 words); "F Last"; first word; initials; else the first `min(max, 8)` characters with no ellipsis. Used with max 8 (trick row labels, side labels), 18 (top/bottom last-trick labels), 12 (history column headers).

---

## 6. Bidding panel and trump selection

Source: `GR/BiddingPanel.tsx`, `GR/PlayerActions.tsx`. One panel serves both phases. Container: rounded 24px, border primary 50%, background primary 10% (15% in trump mode), padding 20px, text in primary colour, elevated shadow.

### 6.1 Header

- Title "Bidding" (14px semibold uppercase, 0.4em spacing); subtitle "Everyone's bids stay visible below." The title block has a 200px minimum width before the badge wraps beneath.
- Turn badge at the right (`:303-334`):
  - Viewer's turn: "Your turn", on a stronger background (primary 25%, border primary 60%).
  - Not viewer's turn: "Waiting" followed by the active player's name in bold 14px, on a lighter background (primary 15%, border primary 40%).
  - Spectator: "Waiting for {name}".

### 6.2 Bid form

Shown to a seated viewer who has not yet bid (`:340`). Disappears as soon as the viewer's bid is recorded (the bid is applied optimistically on submit).

- Label "Your bid"; a 96px-wide text input (`type="text"`, `inputMode="numeric"`, `pattern="[0-9]*"`) and a "Submit bid" button.
- Only digits can be typed; anything else is ignored (`:181-189`).
- The input is **enabled even when it is not the viewer's turn** (pre-entry); only the submit button is disabled until the turn arrives. Both are disabled while a submission is pending (button reads "Submitting…").
- When the turn arrives (and the viewer has not bid) the input receives focus automatically (`:82-86`).
- On blur a non-empty value is clamped into `[min_bid, max_bid]` (`:191-206`).
- Hint text under the input: "Allowed range: {min} – {max}." then "Choose a value and submit when you're ready." (viewer's turn) or "Waiting for {name} to bid." plus, on a new line, "You can enter your bid now - you can submit when it's your turn" (not yet the viewer's turn).

### 6.3 How illegal bids are shown

There are no per-value buttons, so nothing is greyed out. Illegal values are caught by validation of the typed number; the first applicable message is shown (`:147-170`):

1. "Enter a bid before submitting." — input empty after the user has typed or tried to submit.
2. "Bid must be at least {min}."
3. "Bid cannot exceed {max}."
4. "You've bid 0 the maximum number of times." — value is 0 and the server flagged `zeroBidLocked` (zero-bid lock).
5. "Total bids cannot equal {hand size}. Choose another number." — the viewer is the last player still to bid (exactly one bid outstanding) and the other three bids plus this value equal the hand size (the dealer restriction, detected as "last to bid").

While a message applies: it is rendered under the hint in warning text (12px semibold, `role="alert"`); the input border and focus ring turn warning-coloured; `aria-invalid` is true and `aria-describedby` includes the message. The message appears live as the user types, including during pre-entry — but the dealer-restriction message can only appear once the other three bids are in.

Submitting while a message applies (or with an empty field) does not send anything: the input and message pulse for 600ms (`:107-114`, `:223-229`).

A valid submit clamps once more to the range, sends the bid, and on success shows a "Bid submitted" toast. Server rejection shows an error toast and restores the previous state.

### 6.4 Table bids

Always shown beneath (and the only content once the viewer has bid, or for spectators): heading "Table bids" and four rows in **seat order 0–3** (`:555-593`). Each row: name ("You" for the viewer), a small uppercase position word (`bottom` / `left` / `top` / `right`, relative to the viewer), and the bid or "—" if not yet made. The row of the player whose turn it is has a primary-tinted background. Other players' bids appear here as they arrive.

Waiting for others after bidding: the form is gone; the badge reads "Waiting {name}"; table bids keep updating; the trick area and seat cards behave as in 5.7 / 2.2.

### 6.5 Trump selection

In TrumpSelect phase the same panel is shown with (`GR/PlayerActions.tsx:66-94`, `GR/BiddingPanel.tsx:237-279`, `:349-478`):

- Title "Select trumps". Subtitle: "Choose the trump suit for this round. Trump cards outrank all other suits." for the chooser; "{name} is choosing the trump suit…" for everyone else.
- Badge: for the chooser it reads "Confirm trumps" (on the emphasised background); for others "Waiting for {name}".
- Form (chooser only):
  - A row of suit buttons, one equal-width column per allowed suit, in the **reverse of the server's list order** with no-trumps removed. Each shows the suit symbol at 48px in its card colour (red `rose-600` for ♥ ♦, near-black `slate-900` for ♠ ♣) on a card-coloured tile, rounded 16px.
  - Beneath, if allowed, a full-width "No trumps" button (20px semibold text in primary colour).
  - Clicking a tile selects it (border primary, background primary 30%, glow); clicking it again deselects. `aria-pressed` reflects selection.
  - "Confirm trumps" submit button, full width, disabled until a tile is selected; reads "Choosing…" while pending.
  - Hint "Select a trump suit and confirm to continue to trick play."
  - If the allowed list changes so the selection is no longer allowed, the selection is cleared.
- Table bids list as in 6.4 (final bids), with the chooser's row highlighted.
- Success shows a "Trumps selected" toast.

---

## 7. Score display

### 7.1 Sidebar (`GR/ScoreSidebar.tsx`)

Card: rounded 24px, border, card colour 85%, padding 20px, gap 16px, backdrop blur. Contents top to bottom:

1. Header: kicker "Game {id}"; phase title at 24px bold — "Bidding Round", "Select trumps", "Trick play", "Round scoring", "Round complete", "Game over" (also "Initializing", "Unknown phase"); line "Turn {name}" with the name in primary colour ("You" for the viewer; "Waiting" when nobody is to act; "None" at game over). In Trick phase a small stat box at the right: "Trick" over "{trick_no} / {hand size}".
2. Round facts (when a round exists), 2 × 2 grid of label/value pairs: "Round" (number, locale-formatted), "Dealer" (name; "You" for viewer), "Hand size", "Trumps" (suit name, "No trumps", or "Undeclared").
3. Error box (if any): warning colours, message, optional "traceId: …".
4. Scoreboard: a `<details>` element, open by default; summary row "Scoreboard" plus a "History" pill button (document icon; reads "Opening…" and is disabled while history is loading). List of four rows in **seat order 0–3**: real player name, an optional chip with the AI profile name (tooltip "AI: {name} v{version}"), and the cumulative total at the right in 16px semibold.

Not present in the sidebar: per-round scores, bids versus tricks for the current round (those are on the seat cards), ranking order, or any highlight of the leader, the viewer, the dealer or the active player.

### 7.2 Current-round information — where each fact lives

| Fact | ≥1024px | <1024px |
|---|---|---|
| Dealer | sidebar facts | sidebar facts (below the table) |
| Trump | sidebar facts | trick-area header pill + sidebar |
| Hand size | sidebar facts | trick-area header ("bids/hand") + sidebar |
| Sum of bids vs hand size | not shown | trick-area header pill |
| Each player's bid and tricks won | seat cards ("Bid n", "Won n") | seat cards |
| Trick number | sidebar stat; trick-area text when empty | same |

### 7.3 Score-history dialog (`GR/ScoreHistoryDialog.tsx`)

Opened by the "History" button. Fixed full-screen layer (z-index 50) with a blurred dark backdrop (overlay 60%); panel max-width 1024px, rounded 36px, padding 24px, card colour 95%.

- Header: kicker "Score archive", title "Score sheet" (30px), description; a legend pill "★ Trumps caller" (amber star); a "✕" close button.
- Error box if history failed to load.
- Body (max-height 60vh, scrolls): "Loading history…", or "No completed rounds yet…", or a table built from grids with columns `minmax(260px, 1.25fr)` + four × `minmax(120px, 0.9fr)`, gap 16px.
  - Header row: "Round" and the four player names in seat order (real names, shortened to 12 characters, full name as tooltip).
  - One row per completed round, oldest first: a round card ("Round {n}", "{hand size} cards", "Dealer" + name, "Trumps {suit} by {name}" or "(pending)"), then one cell per seat: "Bid {n}" (with an amber ★ if that seat chose trumps), the word "Total", and the cumulative score at 24px bold.
- Only completed rounds are listed: rounds up to `round_no − 1` during play, up to `round_no` at game over (`GC/game-room-view.tsx:324-341`).
- Not shown: tricks won per round, per-round score change, or made/missed colouring.
- Closing: the ✕ button, the Escape key, or clicking the backdrop.

### 7.4 Highlighting summary

- Active seat: seat card tint (2.2), active row in table bids (6.4), "Turn" name in primary colour.
- Viewer: "You" pill on own seat card (≥640px), "You" wording in turn/dealer/labels, primary tint on own row in setup.
- Winner(s): only on the game-over screen.

### 7.5 Game-over statistics (`GR/GameOverStats.tsx`, `FE/lib/game-room/game-stats.ts`)

- Two highlight tiles (2 columns at ≥640px): "Most common trump" (symbol + name; no-trumps symbol "—") and "Most bid wins" (★, the seat that chose trumps most often, "({n}×)"). Ties go to the first encountered (trump) / lowest seat (bid wins).
- "Player stats": four cards in seat order (2 columns at ≥640px). Each: real name, final score (24px bold, primary colour), and four tiles — "Bid accuracy" (percentage, `made/rounds bid`, and a thin progress bar), "Rounds won", "Total tricks", "Biggest round". If any, a green chip "✓ {n} perfect round(s)". Winners get a primary border, a 2px primary ring at 20% and a "WINNER" corner ribbon.
- Derivations (all from round history, `game-stats.ts:27-67`): round score = cumulative difference (floored at 0); tricks taken = the bid if `roundScore ≥ 10` and `roundScore − 10 == bid`, otherwise the round score; bid met = tricks == bid; rounds won = had the (joint) highest positive round score; biggest round = largest round score; perfect rounds = same test as bid met.
- No test file for these statistics exists in `FE/test`.

---

## 8. Turn and status indicators

### 8.1 Whose turn

- Seat card of the active seat is tinted and bordered in primary (2.2).
- Sidebar "Turn {name}".
- Empty trick area: "Waiting for {name} to …".
- Bidding panel badge and highlighted row.
- Hand: play button "Waiting for {name}" (confirmation mode) or status line (immediate mode).

### 8.2 "Your turn" emphasis

- Hand: legal cards switch from dimmed to full colour; play button becomes "Play card" (enabled once a card is selected); immediate mode shows "Tap a legal card to play immediately."
- Bidding: badge "Your turn" on the stronger background; input auto-focused; submit enabled.
- Trump: the selection form appears; badge "Confirm trumps".
- Names read "You" in the sidebar and trick-area messages.
- There is no sound, vibration, title-bar change, pulse animation or banner.
- Outside the room: the header's "next game" button points at another game waiting on the user (section 8.6).

### 8.3 Connection and sync

(`GC/game-room-client.tsx:92-133`, `GC/hooks/useSlowSyncIndicator.ts`, `FE/lib/providers/web-socket-provider.tsx:75-80`.) There is no persistent connection indicator. All signals are toasts:

- Slow sync: if a manual refresh or initial load runs longer than **1000ms**, a warning toast "Updating game state…" appears; it is removed when the refresh ends.
- Reconnecting: on each reconnect attempt a warning toast "Reconnecting... ({attempt}/10)" replaces the previous one; removed on reconnect. Reconnect schedule: first delay 1s, doubling each attempt, capped at 30s, at most 10 attempts; handshake timeout 10s.
- Backend "suspect": warning toast "We're having trouble talking to the game server. Your last action may not have gone through."
- Manual refresh exists only on the setup screen ("Refresh game state").

### 8.4 Toasts (`FE/components/Toast.tsx`, `FE/hooks/useToast.ts`)

- Position: fixed, bottom 16px, right 16px, z-index 100, max width 448px, stacked vertically with 8px gap, newest at the bottom.
- Types: success (success tint), warning (warning tint), error (destructive tint). Rounded 8px, 1px border, padding 16px, 14px medium text, × close button.
- Lifetime: every type auto-dismisses **3000ms** after appearing, fading out over **1000ms** (opacity transition) before removal. Manual close also fades for 1000ms.
- Error toasts carrying a trace id offer a "Show details" / "Hide details" link revealing status, code and trace id.
- Game-room toasts: "Bid submitted", "Trumps selected", "Card played" (after every successful card play), "Left game successfully", AI seat added/removed/updated, invite copied, plus error messages from failed actions.

### 8.5 Error presentation

- Sync / query errors: a warning box. On the setup screen it is directly under the hero. On the play and game-over screens it is inside the score sidebar under the round facts (`GR/ScoreSidebar.tsx:112-121`), i.e. beside the table at ≥1024px and below the table, hand and action panel on smaller screens.
- Action errors (bid, trump, play, ready, leave, AI): error toast only.
- Backend unavailable ("degraded"): the whole UI is replaced by a full-page overlay (z-index 99999, page background) with a 40px spinner, "We're getting things ready", and two lines of explanation (`FE/components/DegradedModeBanner.tsx`, `FE/app/globals.css:497-552`).
- Leaving an active game as a player: native `window.confirm` — "Are you sure you want to leave? An AI will take over your seat and continue playing." No confirmation in setup or for spectators.

### 8.6 Global header (`FE/components/Header.tsx`)

Sticky at the top (z-index 30), translucent muted background with blur, bottom border, padding 12px; inner row max-width 1152px.

- Left: brand button (🃏, plus "Nommie" at ≥640px, plus a ▼ that rotates when open) opening a 192px menu: Lobby, Guide, and Admin for admins; the current page is marked with ● and primary colour. Closes on outside pointer-down or on choosing an item.
- Breadcrumb trail (≥640px only): "Lobby / Game {id}" in the game room; the last crumb is a pill.
- Right: the "next game" button (only when another game is waiting on the user; excludes the current game; label per 2.6), then a 36px round avatar button with the user's initials (amber ring for admins) opening a 224px menu: signed-in email, Settings link, Sign out.

---

## 9. Animations and timing constants

| What | Value | Source |
|---|---|---|
| Trick-complete pause, default | 2.0 s (`null` setting); 0 disables; else setting × 1000 ms | `GR/TrickArea.tsx:247`, `:295-335` |
| Hand card transform (hover, select, scale) | 300ms ease-out, `transform` only | `GR/PlayerHand.tsx:601` |
| Hand hover | translateY(−1px × scale), scale × 1.05, z + 50 | `:590`, `:614` |
| Hand selected | translateY(−8px × scale), scale × 1.1, inner card × 1.02, z + 1000 | `:589`, `:584`, `GR/PlayingCard.tsx:93` |
| Selection outline wrapper / card face | `transition-all` 150ms default easing | `GR/PlayerHand.tsx:629`, `GR/PlayingCard.tsx:84` |
| Last-trick diamond cards | `transition-all` 300ms | `GR/LastTrickCards.tsx:52` |
| Trick-area cards | no transition | `GR/TrickArea.tsx:637-648`, `:737-752` |
| Bid validation flash | Tailwind pulse (2s `cubic-bezier(0.4,0,0.6,1)` infinite) applied for 600ms | `GR/BiddingPanel.tsx:112`, `:500`, `:543` |
| Toast visible time | 3000ms, then 1000ms opacity fade | `FE/components/Toast.tsx:53-58`, `:82` |
| Slow-sync toast delay | 1000ms | `GC/hooks/useSlowSyncIndicator.ts:35-38` |
| WebSocket reconnect | 1s initial, ×2, max 30s, 10 attempts; handshake and token timeouts 10s | `FE/lib/providers/web-socket-provider.tsx:75-80` |
| Seat card, buttons, tiles, chips | default 150ms transition | various |
| "Add AI" spinner | Tailwind spin, 1s linear infinite | `GR/AiSeatManager.tsx:83` |
| Loading skeleton | Tailwind pulse, 2s infinite | `FE/app/game/[gameId]/loading.tsx` |
| Degraded-mode spinner | 0.8s linear infinite | `FE/app/globals.css:525` |
| Header menu caret | rotate 180°, 150ms | `FE/components/Header.tsx:133-135` |
| `card-hover-shadow` utility | opacity and 4px rise over 0.2s ease-out | `FE/app/globals.css:452-474` |
| Oldtime theme film grain | 12s `steps(10)` infinite | `FE/app/globals.css:186-221` |

Reduced motion: there is **no** `prefers-reduced-motion` handling anywhere (no media query, no `motion-reduce` / `motion-safe` utilities in `app`, `components`, `hooks` or `lib`).

---

## 10. Theme system

Source: `FE/app/globals.css:1-152`, `FE/components/theme-provider.tsx`, `FE/app/layout.tsx:57-107`, `docs/frontend-theme-system.md`.

### 10.1 Semantic tokens

CSS custom properties defined in a Tailwind v4 `@theme` block, which generates utilities such as `bg-card`, `text-muted-foreground`, `border-primary/50`:

`border`, `ring`, `background`, `foreground`, `card`, `card-foreground`, `muted`, `muted-foreground`, `primary`, `primary-foreground`, `accent`, `accent-foreground`, `destructive`, `destructive-foreground`, `success`, `success-foreground`, `warning`, `warning-foreground`, `overlay`, `shadow`, `felt-highlight`, `felt-base`, `felt-shadow` (each prefixed `--color-`).

### 10.2 Themes and colour schemes

Two independent axes:

- Theme name: `standard` (default), `high_roller`, `oldtime`. The settings page offers only `standard` and `high_roller`; `oldtime` is fully defined in CSS but hidden from the selector (`FE/components/ThemeSelector.tsx:6-7`).
- Colour scheme: `light`, `dark`, `system` (default).

Token values:

| Token | standard light | standard dark | high_roller light | high_roller dark | oldtime light | oldtime dark |
|---|---|---|---|---|---|---|
| background | `#e9f2f0` | `#0a1210` | `#f5f5dc` | `#1a0a0a` | `#fef9f5` | `#0f0508` |
| foreground | `#12231e` | `#e5f4ed` | `#2a0a0a` | `#fff0e6` | `#2d0510` | `#fce1b8` |
| card | `#fafcfa` | `#112620` | `#fffef8` | `#2a1515` | `#fffcfa` | `#1a0a10` |
| card-foreground | `#12231e` | `#e5f4ed` | `#2a0a0a` | `#fff0e6` | `#2d0510` | `#fce1b8` |
| muted | `#f4f8f5` | `#0b1a16` | `#f8f2e8` | `#1f0f0f` | `#faede8` | `#251015` |
| muted-foreground | `#6d847b` | `#849c95` | `#8a5a5a` | `#b08870` | `#7a3545` | `#c96e87` |
| border | `#becec6` | `#264439` | `#d4a574` | `#5a3030` | `#e8bac5` | `#4a2030` |
| ring | `#ffb06f` | `#fbbc62` | `#ffd700` | `#ffd700` | `#ac0130` | `#c96e87` |
| primary | `#ef954a` | `#78e5ab` | `#c41e3a` | `#ff6b6b` | `#ac0130` | `#c96e87` |
| primary-foreground | `#fffcf8` | `#092418` | `#fff5f5` | `#2a0a0a` | `#fce1b8` | `#0f0508` |
| accent | `#2fb294` | `#62dcbd` | `#daa520` | `#ffd700` | `#c96e87` | `#ac0130` |
| accent-foreground | `#0c2d25` | `#0b1e18` | `#2a1a0a` | `#2a1a0a` | `#2d0510` | `#fce1b8` |
| destructive | `#dc5252` | `#f87171` | `#dc2626` | `#f87171` | `#ac0130` | `#d94060` |
| destructive-foreground | `#fff5f4` | `#300808` | `#fff5f5` | `#2a0a0a` | `#fff8f5` | `#0f0508` |
| success | `#47b575` | `#78e5ab` | `#16a34a` | `#4ade80` | `#9a7840` | `#c5a870` |
| success-foreground | `#0a3524` | `#092418` | `#f0fdf4` | `#14532d` | `#fef9f0` | `#0f0508` |
| warning | `#f6c14b` | `#fde082` | `#ea580c` | `#fb923c` | `#d5a765` | `#fce1b8` |
| warning-foreground | `#5f3c05` | `#2e1a0c` | `#fff7ed` | `#7c2d12` | `#2d1805` | `#2d1805` |
| overlay / shadow | `#000000` | (same) | (same) | (same) | `#030002` | `#030002` |
| felt-highlight | `#2a705c` | `#1a4c40` | `#8b2a3a` | `#6a1a2a` | `#5a1828` | `#4a1020` |
| felt-base | `#0e4335` | `#06251e` | `#5a1a2a` | `#3a0a1a` | `#2d0510` | `#251015` |
| felt-shadow | `#051b14` | `#02100c` | `#2a0a1a` | `#1a0005` | `#150208` | `#0f0508` |

Note the standard theme's primary is orange in light and green in dark.

### 10.3 How the scheme is resolved

- The root element carries `data-theme-name`, `data-colour-scheme` (the preference, possibly `system`) and the class `dark` when the resolved scheme is dark; `style.colorScheme` is set to the resolved value.
- Precedence: for signed-in users the server's stored options win; otherwise `localStorage` (`nommie.theme_name`, `nommie.colour_scheme`); otherwise `standard` / `system`. (The docs name the keys without the `nommie.` prefix.)
- A blocking inline script in `<head>` resolves `system` via `prefers-color-scheme` before first paint to avoid a flash (`FE/app/layout.tsx:59-107`).
- While the preference is `system`, changes to the OS setting apply live (`theme-provider.tsx:300-325`).
- Changes in one tab propagate to others through the `storage` event (`:327-359`).
- On sign-out the page reverts to `standard` / `system` locally (`:361-378`).
- Changing a preference in settings applies immediately, writes `localStorage`, and saves to the backend.

### 10.4 Global styling

- Every element's border colour defaults to the border token at 60% (`globals.css:284-288`).
- Text selection: accent at 30%.
- All links and buttons: focus-visible ring 2px, primary at 70%, 2px offset in the muted colour (`:311-314`); enabled buttons use a pointer cursor.
- `body`: antialiased, `min-height: 100vh`, `font-feature-settings: 'cv02','cv03','cv04','liga','kern'`, `scrollbar-gutter: stable both-edges`.
- Page background (`tabletop-shell`): light = flat background colour; dark = "felt" — two radial highlights plus a 135° linear gradient from felt-base to felt-shadow, a central radial glow, and a faint dot texture blended in soft-light. At ≤768px it becomes a simple top-to-bottom gradient (`#dfece7` light / `#0e1c18` dark → background) with overlays at 8%.
- `shadow-elevated`: `0 22px 55px -26px` shadow colour at 46%.
- Oldtime extras: animated film-grain overlay at 3% opacity over the whole page, a giant faint ⛤ watermark, and decorative images at the left and right of the trick area (`/images/left.webp`, `/images/right.webp`, 30% width, 60% opacity) via the `oldtime-trick-bg` class that the trick area always carries.

### 10.5 Card and suit colours

- **Two-colour suits**: ♠ ♣ near-black (`slate-900`), ♥ ♦ red (`rose-600`). No four-colour option.
- Card faces are hard-coded light (cream-to-pale-grey gradient) in every theme and scheme; they do not use theme tokens.
- Trump pill in the trick-area header: black suits get a lightened pill background in dark mode so the symbol stays visible (`GR/TrickAreaHeader.tsx:35-45`).
- Game-over trump symbol uses `slate-700` / `rose-600` in light and `slate-300` / `rose-400` in dark.
- History ★ is `amber-400`; game-over ★ is `amber-500`.

### 10.6 Fonts

- Default: Inter (variable `--font-inter`, used as the sans family).
- Oldtime theme only: Righteous for `h1`/`h2` (uppercase, 0.02em spacing), Bebas Neue for `h3`/`h4` (0.05em spacing), Playfair Display for an "elegant" class.
- Recurrent typographic motif across the room: tiny uppercase kickers at 10–11px with very wide letter-spacing (0.3em–0.4em).

---

## 11. Card rendering

Source: `GR/PlayingCard.tsx`. Pure HTML/CSS; no images or SVG.

Sizes:

| Size | Width × height | Corner text | Centre symbol | Used by |
|---|---|---|---|---|
| sm | 56 × 80 px | 10px | 24px | last-trick diamonds |
| md | 80 × 112 px | 12px | 36px | hand, live trick area |
| lg | 96 × 144 px | 14px | 48px | not used in the game room |

Structure:

- Outer box: corner radius 1.35rem (21.6px), 2px border white at 70%, vertical gradient `#fffcf8` → `#fdfcfd` → `#eef2f7`, box-shadow `0 18px 35px rgba(0,0,0,0.45)`, plus a drop-shadow `0 6px 12px` tinted `rgba(0,0,0,0.25)` for black suits or `rgba(184,28,28,0.35)` for red suits. `isolation: isolate`.
- Inner panel (pseudo-element): inset 8px, radius 1rem, 1px border white 30%, fill white 40%.
- Top-left index (8px from edges): rank over suit symbol, semibold, rank in `slate-800`, symbol 16px in suit colour.
- Centre: one large suit symbol in suit colour. No pip patterns and no court-card artwork.
- Bottom-right index: same as top-left, rotated 180°.
- Rank text: `T` shows as "10"; J, Q, K, A are translatable; 2–9 as is.
- Symbols: ♠ ♥ ♦ ♣.

States: dimmed (`grayscale(60%) brightness(0.75)`, saturate 75%); selected (scale 1.02, plus the hand's outline wrapper).

Face-down cards: **none exist**. Opponents' hands are not drawn at all; there is no card back.

Accessibility label: each card element has `aria-label` "{rank} of {suit}" (e.g. "Q of Spades"; suit names translated). In the hand, the enclosing button's own label takes precedence (section 12).

---

## 12. Accessibility

Roles and labels found:

- Trick area: `role="region"`, label "Current trick cards" (`GR/TrickArea.tsx:559-560`).
- Hand cards: native buttons; label "{card code}, {state}" where the code is the raw string (e.g. "QS") and state is "selected" / "playable" / "not playable"; `aria-pressed` for selection; `disabled` when not playable (`GR/PlayerHand.tsx:560-572`, `:624-625`).
- Hand status line: `aria-live="polite"` (immediate mode, ≥400px only).
- Play button: label varies — "Play selected card: {card}", "Select card to play", "Playing card", "Pausing...", "Waiting for {name}", "Waiting for next player".
- Bid input: `<label for>` "Your bid", `aria-label` "Bid value", `aria-describedby` the range hint (and the warning when present), `aria-invalid`; warning has `role="alert"`. Submit button label "Submit bid of {n}" / "Submit bid" / "Submitting bid".
- Trump tiles: label "Select {suit} as trump suit" (+ ", currently selected"), `aria-pressed`. Confirm button label "Confirm {suit} as trump suit" / "Select trump suit" / "Selecting trump suit".
- Score-history dialog: `role="dialog"`, `aria-modal="true"`, labelled by its title; backdrop `aria-hidden`; close button "Close score history"; ★ has label and tooltip "Trumps caller". Escape closes.
- History button: "Show score history". Refresh / copy / leave buttons have descriptive labels that change while pending.
- AI manager: labelled selects ("Select AI profile for seat N"), remove button "Remove AI from seat N", add button "Add AI player with profile {x}".
- Header menus: `aria-haspopup`, `aria-expanded`, labels; breadcrumb `<nav>` with label.
- Settings: card-confirmation control is `role="switch"` with `aria-checked`; scheme and language options use `aria-pressed`.
- Decorative emoji and icons are `aria-hidden`.
- A visually hidden span announces the raw phase name on the setup screen only.

Focus management:

- Global focus-visible ring on all links and buttons (10.4).
- The bid input is focused automatically when the viewer's bidding turn starts.
- Nothing else moves focus: the history dialog does not take focus on open, does not trap focus, and does not restore focus on close; header menus do not manage focus and do not close on Escape.

Keyboard paths that exist:

- Tab through header → (play button) → enabled hand cards → aside controls; Enter/Space to activate.
- Bidding: type digits, Enter submits the form.
- Trump: Tab to a tile, Space/Enter toggles; Enter on the confirm button submits.
- Scoreboard `<details>`: native toggle.
- History dialog: Escape closes.

Not present: live announcements of other players' actions, turn changes or trick results; roles or live regions on toasts; arrow-key navigation of the hand; skip links; reduced-motion handling.

---

## 13. Settings

Page `FE/app/settings/page.tsx`: a single column (max-width 896px) of five cards, each with a kicker, title, description and control. Every control saves immediately on change (no save button) and shows a one-line status underneath ("Saving…", "Could not save: {error}", or the current state). On save failure the control reverts.

| Setting | Stored as | Values | Default | Effect |
|---|---|---|---|---|
| Colour scheme | `colour_scheme` | Light, Dark, or "Use system default" (visually separated by an "or" rule) | system | Sets the resolved light/dark scheme (10.3). Applies everywhere the user is signed in. |
| Theme | `theme` | Standard 🎲, High Roller 🎰 (Oldtime exists but is hidden) | standard | Swaps the token palette (10.2). |
| Language | `locale` | en-GB, fr-FR, de-DE, es-ES, it-IT, or "Use browser default" | browser default (null) | Sets a `nommie_locale` cookie (1 year) or clears it; the page refreshes in the new language. Without a preference the browser's `Accept-Language` decides, falling back to en-GB (`FE/i18n/locale.ts`). Affects all UI text, J/Q/K/A rank letters, suit abbreviations and number formatting. |
| Card confirmation | `require_card_confirmation` | switch on/off | on | On: select a card, then press the play button. Off: clicking a legal card plays it immediately; the play button is not shown and a status line replaces it (4.4). |
| Trick display duration | `trick_display_duration_seconds` | decimal seconds ≥ 0, or empty | empty (null → 2.0 s) | Length of the trick-complete pause (5.6). 0 disables the pause. Saved on blur or Enter; invalid or negative input shows "Please enter a valid number (0 or greater)" and reverts. Status shows "Using default: 2 seconds" / "Using custom: {n} seconds" / "Trick display disabled (0 seconds)". No upper bound in the client. |

The two gameplay settings are read once when the game page loads (`FE/app/game/[gameId]/page.tsx:83-92`); a change made in settings takes effect the next time the game page is loaded. If options cannot be loaded the defaults apply (confirmation on, 2.0 s).

Guide page (`FE/app/guide/page.tsx`), structure only: max-width 896px column; title card; a table-of-contents row of four pill links (Rules, UI, Setup, Features); then four section cards with those anchors. The UI section describes the player hand, seat cards, trick area (with a live preview of the trick-area header strip showing "12/13" and ♥), bidding panel, score sidebar and game info. The setup section covers starting a game and AI players (with a static preview of the AI manager). The features section covers leaving a game, the next-game button and spectators.

---

## 14. Accidental or inconsistent behaviour, and assets worth porting

### 14.1 Behaviours that look accidental or inconsistent

Layout and hand:

1. **Scaled hand positions are not scaled** **(inference)**. When the hand scale drops below 1, card `left`/`top` values are computed for a virtual width of `viewport / scale` but applied unscaled, and each card is scaled about its own top-left corner (`GR/PlayerHand.tsx:149-174`, `:603-609`). The rows would extend past the right edge and sit off-centre, and the min-height and second-row offset ignore the scale. Only reachable when a row cannot fit even at maximum overlap (roughly window widths under ~300px with a full hand).
2. **Overlap dips before it grows.** In `overlapForRow`, as free space shrinks from 20px to 0 the overlap goes from 8px down to 4px (cards spread apart), then rises again once space is negative (`GR/PlayerHand.tsx:76-94`). Harmless but not monotonic.
3. **Two different scale calculations.** The hand scales using the engine's real rows; the trick area's scale assumes an even `ceil(n/2)` split and adds a "row at max overlap" condition (`GR/utils.ts:313-339`). They can disagree when the engine's rows are uneven.
4. **Tab order differs from visual order** in the hand (4.2).
5. **Empty suits take part in step-4 ordering.** Suit groups with zero cards are included when permutations and adjacency violations are evaluated for split layouts (`GR/layout-engine.ts:341-372`), which can influence the chosen arrangement.
6. `layoutVariant="scaled"` is passed to the hand but never read (`GR/PlayerHand.tsx:25`, `:187-201`).
7. **Whole hand dimmed during bidding and trump selection** (4.3) — when players most want to study it.
8. Duplicated constants and functions: card overlap constants and `overlapForRow` exist in both `GR/PlayerHand.tsx` and `GR/utils.ts`; `MAX_OVERLAP` is defined in three files; diamond offsets (30/34/154) in two; phase guards in two.

Seats and table:

9. **Mobile seat order runs against play order**: viewer, right, top, left (`GR/utils.ts:26-31`), whereas play proceeds viewer → left → top → right.
10. **No "you" marker on the mobile seat list**; the viewer's seat shows their real name with no badge (2.2).
11. **Seat cards never say "You"** while every other place does.
12. **Trick card placement means different things by width**: by seat at ≥640px, by play order below.
13. **Sticky aside vs sticky header** **(inference)**: the aside sticks 24px from the top while the header (taller than that) is also sticky at 0, so the top of the aside would slide under the header when scrolled.
14. **Bidding panel below the hand** on anything under 1024px (2.1); the action that needs input can be off-screen.

Trick area and pause:

15. **No winner indication and no play animation** (5.5). May be deliberate minimalism; flagged because the brief asks about both.
16. **Final trick of a round is never paused**; instead it is shown throughout the next bidding phase, but not in trump selection (5.6, 5.7). The code comment says "Bidding or TrumpSelect", yet the caller passes an explicit `false` in TrumpSelect, which defeats the fallback (`GC/game-room-view.tsx:436-439`, `GR/TrickArea.tsx:204-206`).
17. **Seat cards show last round's bids for the whole of bidding** from round 2 onward, so live bids are visible only in the bidding panel (2.2).
18. **Spectators are treated as seat 0 for pause logic** (`GC/game-room-view.tsx:496`): when seat 0 leads the next trick and plays, a spectator's pause is cut short; and tricks that complete during a running pause (possible with fast AI play) get no pause of their own.
19. **Duplicate display during the pause**: the completed trick shows in the trick area and simultaneously in the "Last trick" side panel.
20. **Label gap described as "not scaled" is scaled visually**, because the whole card-plus-label unit is transformed (`GR/TrickArea.tsx:118-119`, `:725-727`).
21. **Empty trick area in `Scoring` / `Complete` phases** would request "Waiting for {name} to lead" without a name (`GR/TrickArea.tsx:230-232`). Whether the server ever sends those phases to the client was not established.
22. **Jitter generator depends on floating-point overflow behaviour** (5.3); it is deterministic but not a true LCG.

Bidding, scores, text:

23. **Trump badge reads "Confirm trumps"** for the chooser where bidding reads "Your turn" — a button label reused as a status (`GR/BiddingPanel.tsx:321-327`).
24. **Position words in table bids are raw English identifiers** (`bottom`, `left`…) although translations exist under `gameRoom.orientation` (`GR/BiddingPanel.tsx:582-584`).
25. **Dealer restriction is inferred from "last to bid"**, not from the dealer field (6.3).
26. **Legal-suit pill re-derives legality in the client** rather than from `playable` (4.3).
27. **Black trump symbols on dark tiles** **(inference)**: trump tiles use near-black symbols on the card-colour background, which is dark in dark schemes (`GR/BiddingPanel.tsx:255-268`, `:373-378`); the header pill has a compensation, the tiles do not.
28. **Scoreboard and stats lists are keyed and labelled by raw name in seat order**; duplicate names would collide (`GR/ScoreSidebar.tsx:166`), and there is no ranking or highlight.
29. **History dialog has ~836px of fixed minimum column width** and no narrow-screen layout (7.3).
30. **Game-over tricks are reverse-engineered from scores**; a round score of `10 + bid` is always read as "bid made", which is ambiguous with taking that many tricks while missing (possible when hand size ≥ 11). "Perfect rounds" duplicates "bid accuracy" (7.5).
31. **Game-over description hard-codes "All 26 rounds"**.
32. Unused or stale message keys (e.g. "Read-only preview", `ready.button.readyWaiting`, duplicate `play.submit.*` / `hand.playButton.*` trees).

Status and feedback:

33. **Hard-coded English strings**: "Updating game state…", "Reconnecting... (n/10)", " (spectating)", degraded-mode texts, "AI: … v…" tooltip.
34. **Toast timers restart on re-render** **(inference)**: the dismiss effect depends on a callback recreated on every render of the room (`FE/components/Toast.tsx:24-28`, `:47-66`), so during active play a toast can outlive 3s, or sit invisible (already faded) until a later timer removes it.
35. **Persistent-looking toasts auto-dismiss**: reconnect and slow-sync warnings vanish after 3s even if the condition continues.
36. **A success toast on every card played** ("Card played").
37. **Error box location**: on small screens the sync error sits below the table, hand and action panel (8.5).
38. **Native `window.confirm`** for leaving; unstyled and blocking.
39. **Card faces and suit colours bypass the theme tokens**, contrary to the theme document's own rule; `oldtime-trick-bg` class is always present on the trick area.
40. **Docs/code mismatch on storage keys** (`theme_name` vs `nommie.theme_name`) and a stray leading character in the theme doc's title.
41. **Gameplay settings are read only at page load** (section 13).

### 14.2 Assets worth porting as code

| File | What it is | Dependencies / notes |
|---|---|---|
| `GR/layout-engine.ts` (427 lines) | Pure row-and-order decision tree for the hand (3.2). | Only `CARD_DIMENSIONS.md.width` (80) and the `Card` string type. Its `MAX_OVERLAP`/`fitsInOneRow` must stay in step with the geometry constants. Port with `FE/test/components/layout-engine.test.ts` (plain Vitest, no DOM). |
| `GR/PlayerHand.tsx:33-185` | Geometry: `overlapForRow`, row geometry, `computeLayoutPositions` and constants (3.1, 3.3). | Pure functions embedded in a component file; extract. Decide on item 1 above when porting. |
| `GR/utils.ts` | `getOrientation`, `shortenNameForDisplay`, `buildSeatSummaries`, `ORIENTATION_ORDER_MOBILE`, `calculateCardScale`, small phase accessors. | Types from `FE/lib/game-room/types.ts`; `CARD_DIMENSIONS`. Pure. |
| `GR/phase-helpers.ts`, `FE/lib/game-room/state/phase-guards.ts` | Phase type guards, `getLastTrick`, `getHistoricalStats`, phase → message key. | Types only. Merge the duplicates. |
| `FE/lib/game-room/types.ts` | Snapshot and history types. | None. Must match the new API contract. |
| `FE/lib/game-room/game-stats.ts` | Game-over statistics. | Types only. No tests exist; see item 30. |
| `GR/TrickArea.tsx:22-207` and `:453-514` | Trick-area dimension constants, height formula, play-order position table, seeded jitter. | Pure once lifted out; `CARD_DIMENSIONS`. |
| `GR/PlayingCard.tsx` | CSS-only card. | Tailwind utility classes; translation calls for rank letters and suit names; `cn` (clsx + tailwind-merge). |
| `FE/app/globals.css` | Tokens for three themes × two schemes, felt background, `card-wrapper`, `shadow-elevated`, base focus/border rules, degraded overlay. | Tailwind v4 `@theme`. Oldtime needs `public/images/left.webp`, `right.webp` and three extra fonts. Font variables are currently injected by the Next font loader and need replacing. |
| `FE/components/theme-provider.tsx` + boot script in `FE/app/layout.tsx:59-107` | Theme/scheme state, DOM application, storage and cross-tab sync, OS-change tracking. | Calls a server action to persist; replace with an API call. Boot script is framework-free. |
| `FE/hooks/useMediaQuery.ts` | `matchMedia` hook via `useSyncExternalStore`. | React only. |
| `FE/utils/player-names.ts`, `FE/utils/number-formatting.ts`, `FE/utils/version-formatting.ts` | Name fallback ("Seat N") and "You" substitution; `Intl` number formatting; version trimming. | None. |
| `FE/i18n/locale.ts` | Supported locales and resolution order. | None (the `Accept-Language` part is server-side). |
| `FE/messages/*/game.json`, `settings.json`, `toasts.json` | All wording, in five locales. | ICU message syntax (plurals) as used by next-intl. |
| `FE/components/ui/Button.tsx`, `ui/Card.tsx`, `StatCard.tsx`, `PageContainer.tsx`, `PageHero.tsx` | Small presentational primitives carrying the visual language (radii, borders, kickers). | `cn`, Tailwind. |
| `FE/test/components/*.test.tsx` (trick-area, player-hand, bidding-panel, score-sidebar, game-room-view) | Statements of intended behaviour: validation messages, pause labels, previous-round seat stats, legal-card gating, immediate play. | Testing Library + Vitest; mocks for next-intl and `useMediaQuery` would need adapting. |
