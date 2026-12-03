# nommie-v2 behaviour specification: lobby and seat lifecycle

Scope: everything about a game other than bidding, trump selection and trick play. Extracted by reading the v2 source only. **Nothing was built, run or tested.** Statements are verified by reading the cited code unless marked *(inference)*. Behaviour that looks accidental is described as it is and marked **likely unintended**.

Path shorthand (all relative to the v2 repo root):

- `BE/` = `apps/backend/src/`
- `FE/` = `apps/frontend/`
- `MIG` = `packages/migration/src/m20250823_000001_init.rs`
- `room/` = `apps/frontend/app/game/[gameId]/_components/`

Seats are numbered 0-3 internally and shown to users as "Seat 1" to "Seat 4".

---

## 0. HTTP surface (reference)

All under `/api/games`, all behind session authentication and a 100 req/min rate limit (`apps/backend/src/main.rs:123-131`). Route table: `BE/routes/games.rs:1851-1876`.

| Method and path | Body | Success | Extractors used (who may call) |
|---|---|---|---|
| `POST /` | `{name?: string}` | 200 `{game: GameResponse}` | any signed-in user |
| `GET /joinable` | - | 200 `{games: [...]}` | any signed-in user |
| `GET /overview` | - | 200 `{games: [...]}` | any signed-in user |
| `GET /in-progress` | - | 200 `{games: [...]}` | any signed-in user |
| `GET /waiting-longest` | - | 200 `{game_ids: [...]}` | any signed-in user |
| `POST /{id}/join` | none | 200 `{game: GameResponse}` | any signed-in user |
| `POST /{id}/spectate` | none | 200 `{game: GameResponse}` | any signed-in user |
| `DELETE /{id}/leave` | `{version}` | 204 + ETag | any signed-in user (service checks membership) |
| `POST /{id}/rejoin` | `{version}` | 200 `{version}` + ETag | any signed-in user (service checks eligibility) |
| `POST /{id}/ready` | `{is_ready, version}` | 204 + ETag | any signed-in user (service checks membership and role) |
| `GET /ai/registry` | - | 200 `{ais:[{name,version}], default_name}` | any signed-in user |
| `POST /{id}/ai/add` | `{seat?, registry_name?, version, version_info?, config_seed?}` | 204 + ETag | must have a human membership row (player or spectator), then host check |
| `POST /{id}/ai/update` | same, `seat` required | 204 + ETag | same |
| `POST /{id}/ai/remove` | same (`seat?`, `version` used) | 204 + ETag | same |
| `GET /{id}/state` | - | 200 game-state message + ETag, or 304 | **any signed-in user, no membership check** |
| `GET /{id}/history` | - | 200 `{rounds}` + ETag, or 304 | must have a human membership row (player or spectator) |
| `GET /{id}/players/{seat}/display_name` | - | 200 `{display_name}` + ETag, or 304 | any signed-in user, no membership check |
| `DELETE /{id}` | `{version}` | 204, no ETag | any signed-in user, then host check |

Common preconditions:

- `{id}` must parse as a positive integer and the game must exist, else 400 `INVALID_GAME_ID` / 404 `GAME_NOT_FOUND` (`BE/extractors/game_id.rs`).
- "Membership row" for the `GameMembership` extractor and for every `find_membership` call means a `game_players` row with `player_kind = human` and `human_user_id = caller` (`BE/adapters/memberships_sea/mod.rs:16-27`). It matches both players and spectators. It does **not** match a seat that was converted to AI after the caller left (that row has `human_user_id = NULL`). Missing row gives 403 `NOT_A_MEMBER` (`BE/extractors/game_membership.rs`).
- `version` is the game's optimistic-lock counter. A mismatch gives 409 `OPTIMISTIC_LOCK` (`BE/services/game_flow/mutation.rs:44-52`).
- ETag is derived from (game id, version).

Error status conventions seen in this area: `AppError::bad_request` is HTTP 400 (`BE/error.rs:236`); `DomainError::validation` is HTTP 422 (`BE/error.rs:617-625`); conflicts are 409; `forbidden_with_code` is 403.

---

## 1. States, roles and the state machine

### 1.1 Game state enum

DB enum `game_state` (`MIG:667-684`, `BE/entities/games.rs:5-22`), API strings in `BE/routes/games.rs:613-623`:

| Value | Used? | Meaning |
|---|---|---|
| `LOBBY` | yes | Created, not started. Default on insert. |
| `BIDDING` | yes | Round dealt, bids being collected. |
| `TRUMP_SELECTION` | yes | Winning bidder choosing trump. |
| `TRICK_PLAY` | yes | Cards being played. |
| `SCORING` | transient only | Set when the last trick of a round completes (`BE/services/game_flow/player_actions.rs:380-385`) and replaced within the same operation by `BIDDING` (next round) or `COMPLETED` (`BE/services/game_flow/round_lifecycle.rs:220-249`). *(inference: never observable at rest)* It is still included in the "active" list filter (`BE/services/games.rs:506-511`). |
| `COMPLETED` | yes | All 26 rounds scored. Terminal. |
| `ABANDONED` | **never written** | Exists in the enum, in the phase mapping (treated as game over, `BE/repos/games.rs:225`), in transition derivation (`BE/domain/game_transition.rs:67-70`), in the AI loop exit (`BE/services/game_flow/orchestration.rs:224`) and in frontend labels (`FE/messages/en-GB/lobby.json` `gameStates.ABANDONED`). No code path sets it. |

Domain phase mapping: `LOBBY` is phase `Init`; `COMPLETED` and `ABANDONED` are both phase `GameOver` (`BE/repos/games.rs:215-227`). The frontend switches screens on the phase: `Init` shows the setup screen, `GameOver` shows the game-over screen, anything else shows the table (`room/hooks/useGamePhaseState.ts:14-24`).

### 1.2 Visibility enum

`game_visibility`: `PUBLIC`, `PRIVATE` (`MIG:687-696`). DB column default is `PRIVATE` (`MIG:760-763`) and the adapter default is `Private` (`BE/adapters/games_sea/mod.rs:131`), but the only creation path forces `Public` (`BE/services/games.rs:401-403`). `PRIVATE` is therefore never produced by the application. Code that branches on it: spectate refuses non-public (`BE/services/game_flow/seats.rs:357-362`), lists hide non-public games from non-members (`BE/services/games.rs:463,486`, `BE/routes/games.rs:1019-1021,1082-1084`), frontend shows "Watch" only for `PUBLIC` (`FE/components/LobbyClient.tsx:367,388,447`). There are no join codes or invitations (comment at `BE/services/games.rs:400`).

### 1.3 Membership row (`game_players`)

Columns (`MIG:934-1025`, `BE/entities/game_players.rs`): `game_id`, `player_kind` (`human`|`ai`, default `human`), `human_user_id` (nullable), `original_user_id` (nullable), `ai_profile_id` (nullable), `turn_order` (smallint, nullable; the seat 0-3), `is_ready` (bool, default false), `role` (`player`|`spectator`, default `player`), `created_at`, `updated_at`.

Constraints:

- Unique (`game_id`, `human_user_id`) (`MIG:1028-1038`): one membership per user per game, whether player or spectator. Rows with NULL `human_user_id` (AI rows) are not restricted by it.
- Unique (`game_id`, `turn_order`) (`MIG:1040-1050`): one occupant per seat. Spectators have NULL `turn_order` so any number may exist.
- FK `game_id` cascades on game delete; FK `human_user_id` cascades on user delete; FK `ai_profile_id` cascades on profile delete; FK `original_user_id` set NULL on user delete (`MIG:995-1022`).
- `games.created_by` FK is set NULL on user delete (`MIG:819-825`).

Effective membership kinds actually produced:

| Kind | `player_kind` | `role` | `human_user_id` | `turn_order` | `ai_profile_id` | `original_user_id` | `is_ready` at creation |
|---|---|---|---|---|---|---|---|
| Human player | human | player | user | 0-3 | NULL | NULL | false |
| Spectator | human | spectator | user | NULL | NULL | NULL | false (never changed) |
| Host-added AI | ai | player | NULL | 0-3 | profile | NULL | true |
| Substitute AI (human who left a started game) | ai | player | NULL | 0-3 (unchanged) | default profile | the user who left | unchanged (true, since the game had started) |

There is no "left", "kicked", "disconnected" or "invited" state. There is no connection/presence tracking in membership.

A separate concept, `users.is_ai` (an "AI user" seated through a human membership), is still handled in display-name resolution and snapshot building (`BE/repos/players.rs:74-77`, `BE/routes/games.rs:108`) but no code path in this area creates such memberships. Treat as legacy.

### 1.4 State machine

```
(create) ──► LOBBY ──(4 player rows, all is_ready)──► BIDDING ⇄ TRUMP_SELECTION ⇄ TRICK_PLAY ──(SCORING, transient)──► BIDDING (next round)
                │                                                                            └─(after round 26)────► COMPLETED
                └──(host delete, any state)──► row removed (hard delete, cascade)
```

- `LOBBY -> BIDDING`: only via `check_and_start_game_if_ready` (`BE/services/game_flow/orchestration.rs:96-137`), which is called from exactly two places: after a player marks ready = true (`orchestration.rs:40-45`) and after the host adds an AI seat (`BE/services/game_flow/seats.rs:178-182`). There is no explicit "start game" action and no host override.
- `-> COMPLETED`: when the round just scored has no successor (`hand_size_for_round(current_round + 1)` is none), i.e. after round 26 (`BE/services/game_flow/round_lifecycle.rs:220-249`).
- No transition out of `COMPLETED`. No transition to `ABANDONED`.
- Hard delete is possible from any state (section 10).
- Nothing moves a game back to `LOBBY`.

---

## 2. Create

Handler `BE/routes/games.rs:735-768`, service `BE/services/games.rs:394-433`, adapter `BE/adapters/games_sea/mod.rs:112-149`.

Input: JSON `{ "name": string | omitted }`.

- Backend name rule: if present, byte length must be <= 255, else 400 `VALIDATION_ERROR` "Game name must be 255 characters or less" (`routes/games.rs:745-752`). The check is on UTF-8 byte length, not characters. No trimming, no emptiness check, no uniqueness, no profanity filter on the backend. Column type is unbounded text, nullable (`MIG:792`).
- If the name is omitted the column is NULL and every API response substitutes `"Game {id}"` (`routes/games.rs:711-714`).
- Frontend rule: the create modal has one optional text field, placeholder and fallback `"{creatorName}'s game"` where `creatorName` is the signed-in session's display name, or the word "You" if the session has none (`FE/app/lobby/page.tsx:64`, `FE/components/LobbyClient.tsx:118-121`, `FE/messages/en-GB/lobby.json` `createGame.defaultName`). The frontend trims the input, substitutes the default when empty, and so in practice always sends a non-empty name. The server action also sends `undefined` if the trimmed name is empty (`FE/app/actions/game-actions.ts:41-43`). No client-side length limit.
- Modal behaviour: Escape or backdrop click cancels and clears the field; submit disables the form and shows "Creating…"; on failure the form is re-enabled and an error toast is shown (`FE/components/CreateGameModal.tsx`).

Effects, all in one transaction:

- `games` row: `created_by` = creator, `visibility` = PUBLIC, `state` = LOBBY, `created_at` = `updated_at` = now, `version` = 1, `rules_version` = "1.0" (DB default would be "nommie-1.0.0"), `rng_seed` = 32 bytes from OS entropy (DB check enforces length 32, `MIG:861-868`), `current_trick_no` = 0, `current_round`/`starting_dealer_pos`/`waiting_since`/`started_at`/`ended_at` NULL.
- Creator gets a human player membership at seat 0 with `is_ready = false` (`BE/services/games.rs:416-425`).
- No broadcast (nobody is subscribed yet).

Host: the creator, identified solely by `games.created_by` (section 12).

Limits: none. No cap on games per user, open lobbies per user, or total games.

After success the frontend navigates straight to `/game/{id}` (`LobbyClient.tsx:124-125`).

---

## 3. Lobby lists

### 3.1 Row shape (`GameResponse`, `BE/routes/games.rs:593-610,661-730`)

| Field | Value |
|---|---|
| `id` | game id |
| `name` | stored name or `"Game {id}"` |
| `state` | one of the seven state strings |
| `visibility` | `PUBLIC`/`PRIVATE` |
| `created_by` | creator user id. If NULL the whole response fails with a 500 `DATA_CORRUPTION` (`routes/games.rs:667-676`) |
| `created_at`, `updated_at` | RFC 3339 |
| `started_at`, `ended_at` | RFC 3339 or null |
| `current_round` | 1-26 or null |
| `player_count` | number of rows with `role = player` (humans + AIs, excludes spectators) |
| `max_players` | constant 4 |
| `viewer_is_member` | viewer has a human player row **or** a spectator row (`routes/games.rs:685-694`) |
| `viewer_is_host` | `created_by == viewer` |
| `can_rejoin` | some AI row has `original_user_id == viewer` |
| `viewer_is_turn` | computed only for started games in overview/in-progress; always false in joinable, create, join and spectate responses |

No list exposes player names, host name, spectator count or scores.

### 3.2 `GET /joinable` (`BE/services/games.rs:439-469`)

Games with `state = LOBBY`, `visibility = PUBLIC`, and fewer than 4 player rows. Ordered by `updated_at` descending. No limit, no pagination, no filter by viewer. Includes games the viewer is already in. **Not called by the v2 frontend.**

### 3.3 `GET /in-progress` (`BE/routes/games.rs:1000-1042`, `BE/services/games.rs:502-530`)

Games whose state is `BIDDING`, `TRUMP_SELECTION`, `TRICK_PLAY` or `SCORING`, ordered by `updated_at` descending, kept if public **or** the viewer has a human player row **or** a spectator row. Since all games are public this is every started, unfinished game in the system. `viewer_is_turn` is computed per game. No limit, no pagination. **Not called by the v2 frontend.**

### 3.4 `GET /overview` (`BE/routes/games.rs:1047-1118`)

The only list the frontend uses (`FE/lib/api.ts:156-160`). Concatenation of:

1. every public `LOBBY` game regardless of seat availability (`BE/services/games.rs:472-497`), with `viewer_is_turn = false`;
2. the in-progress set of 3.3.

Then sorted by `updated_at` descending. The sort compares the RFC 3339 **strings** (`routes/games.rs:1104`), not timestamps; this is correct only while all strings have the same shape *(inference: sub-second digit count can vary, so ordering of near-simultaneous rows may occasionally be wrong; the frontend re-sorts by parsed time anyway)*.

No limit, no pagination. `COMPLETED` and `ABANDONED` games appear in no list.

"Is it the viewer's turn" (`BE/services/games.rs:536-561`): true only if the viewer has a human player row with a seat and the next required action (bid / trump / play) belongs to that seat.

### 3.5 `GET /waiting-longest` (`BE/services/games.rs:578-688`)

Returns up to 5 game ids where the viewer is a human player, the state is `BIDDING`/`TRUMP_SELECTION`/`TRICK_PLAY`, `waiting_since` is not NULL and it is the viewer's turn. Order: games that contain at least one other human player first, then games where the viewer is the only human; within each group oldest `waiting_since` first, ties by id ascending. Drives a header "Next game" button (`FE/components/ResumeGameButton.tsx`). The frontend refreshes this from push events rather than polling.

### 3.6 Frontend presentation (`FE/app/lobby/page.tsx`, `FE/components/LobbyClient.tsx`, `FE/components/GameList.tsx`)

- Server render fetches overview once; if it fails (other than allow-list or stale-session errors) the page renders with an empty list.
- Client polls overview every **5 seconds** (`LobbyClient.tsx:64`), plus a manual "Refresh list" button (label "Refreshing…" while fetching).
- Two lists, split client-side (`LobbyClient.tsx:74-84`):
  - **"Joinable games"**: `state == LOBBY` and `player_count < max_players`. Sorted by `updated_at` descending.
  - **"In progress"**: everything else, i.e. started games **and full lobbies** (stat-card description: "Active or full tables"). Games where `viewer_is_member` come first, then the rest; each group by `updated_at` descending (`LobbyClient.tsx:90-106`).
- Three stat cards: joinable table count; total open seats across joinable tables; in-progress count.
- Each list has its own client-side search box (shown only when the list is non-empty) matching a case-insensitive substring of the name or a substring of the decimal id. Empty results: "No games match your search". Empty lists: "No games available to join. Create one to get started!" / "No games currently in progress."
- Card contents: "Game {id}", name, state badge (Lobby / Bidding / Picking trumps / Trick play / Scoring / Completed / Abandoned), Players "n / 4", Seats open, Updated (relative: "just now", "{m}m ago", "{h}h ago", "{d}d ago"), an "In game" tag when `viewer_is_member`, and an accent left border when `viewer_is_turn`. A "Your turn" label string exists but is not rendered by this component.
- Action buttons, joinable list (`LobbyClient.tsx:318-404`), evaluated in this order:
  1. "Delete" if `viewer_is_host` (in addition to whatever follows);
  2. then exactly one branch: "Rejoin" if `can_rejoin`; else "Go to game" if `viewer_is_member`; else if lobby with open seat: "Join" and (public) "Watch"; else if full: a "Full table" label and (public) "Watch".
- Action buttons, in-progress list (`LobbyClient.tsx:412-463`): "Delete" if host; then "Rejoin" if `can_rejoin`, else "Go to game" if member, else "Watch" if public. There is **no Join button for a full lobby** even though the backend would accept the join when an AI occupies a seat (section 4).

---

## 4. Join

Handler `BE/routes/games.rs:773-803`; logic `BE/services/game_flow/seats.rs:27-53,218-343`.

The request carries no version; the service reads the current version at the start of the transaction and uses it for the lock, so a 409 `OPTIMISTIC_LOCK` can only come from a genuinely concurrent change.

Checks, in order:

1. Game exists (404 otherwise).
2. State must be `LOBBY`, else **400** `PHASE_MISMATCH` "Game is not in LOBBY state (current state: …)". Joining a started or finished game as a player is impossible; the only ways into a started game are spectate and rejoin.
3. Caller must have no existing human membership row in this game (player or spectator), else **409** `CONFLICT` "User {id} is already a member of game {id}". A spectator cannot upgrade in place.
4. Capacity, counting rows with `role = player`:
   - Fewer than 4: the joiner takes the **numerically lowest free seat** (0..3) (`BE/services/games.rs:697-705`). The caller cannot choose a seat.
   - Exactly 4 and none is AI: **400** `VALIDATION_ERROR` "Game is full (maximum 4 human players)".
   - Exactly 4 and at least one AI: the AI with the **lowest seat number is evicted** (its override row and membership deleted) and the human takes that seat (`seats.rs:278-311`). No host consent, no notification beyond the normal state broadcast.
5. New membership: human player, `is_ready = false`.
6. Version bumped by 1; `updated_at` bumped.

The join never triggers a start (the joiner is not ready). Other players' ready flags are untouched.

Response: `GameResponse`. Broadcast: new state to subscribers of the game; the `PlayerJoined` transition deliberately does not invalidate "waiting longest" caches (`routes/games.rs:1825-1828`).

Limits: none on games joined per user.

Frontend: "Join" calls the endpoint then navigates to `/game/{id}`. On HTTP 400 with code `VALIDATION_ERROR` it shows "That game just filled up. Please choose another one." and refreshes; otherwise the backend message or "Failed to join game" (`LobbyClient.tsx:136-159`). Opening `/game/{id}` directly (for example from the "Copy invite" link on the setup screen) does **not** join; it only fetches state (`FE/app/game/[gameId]/page.tsx:46`). An error component with texts for "Game not found", "Game already in progress" (`PHASE_MISMATCH`) and "Game is full" (`VALIDATION_ERROR`) exists for that page (`room/GameJoinErrorClient.tsx`), described in its strings as failures of joining "via this link", but with the current page code only the not-found and generic branches can be reached *(inference: an auto-join-on-link behaviour existed or was planned and was removed)*.

---

## 5. Ready-up and auto-start

Handler `BE/routes/games.rs:1156-1194`; logic `BE/services/game_flow/orchestration.rs:27-137`.

Request: `{is_ready: bool, version}`. It sets the flag to the given value (it is a set, not a toggle; the frontend sends the negation of its current view, `room/hooks/useGameRoomActions.ts:74`).

Checks, in order:

1. Version matches (409 `OPTIMISTIC_LOCK`).
2. State is `LOBBY`, else 422 `PHASE_MISMATCH` "Ready status can only be changed in Lobby state".
3. Caller has a human membership row, else 422 `VALIDATION_ERROR` "Player not in game".
4. Role is player, else 422 `VALIDATION_ERROR` "Only players can mark ready".

Effects: flag written; version +1 (even if the value did not change).

Withdrawal: `is_ready = false` is accepted any time before the game starts. It never triggers a start check.

Start check (run only when `is_ready = true` was sent, and after every AI add):

- Start if and only if there are **exactly 4 rows with role = player and every one has `is_ready = true`** and the state is `LOBBY`.
- AI seats are created ready, so the condition is in effect "all four seats filled and every human ready".
- A game can therefore start in the same request in which the host adds the fourth seat as an AI, without any further confirmation, if all humans were already ready.
- A game with one human and three AIs starts as soon as that human marks ready (or, if they were already ready, as soon as the third AI is added).

On start (`BE/services/game_flow/round_lifecycle.rs:27-112`), in the same transaction: state `BIDDING`, `current_round = 1`, `starting_dealer_pos = 0` (seat 0 always deals round 1, so seat 1 bids first), `started_at = now`, `waiting_since = now`, round 1 created and hands dealt from the game seed; version +1. Then the AI loop runs in that same transaction until a human must act (`orchestration.rs:198-305`), each AI action adding +1 to the version. Test evidence: `apps/backend/tests/suites/routes/handler_games_ready.rs:69-138`, `apps/backend/tests/suites/routes/handler_games_ai.rs:19-105`.

Ready flags and seat changes:

- A human joining arrives not ready.
- Nothing ever resets **other** players' flags: not a join, a leave, an AI add/remove/update, nor an AI being evicted by a joiner. Players who marked ready stay ready while the table changes around them.
- A player who leaves the lobby loses their row; if they join again they are not ready.
- Flags are not cleared at start; they stay true for the life of the game (they are irrelevant after start).

Frontend (`room/game-room/ReadyPanel.tsx`, `room/hooks/useGameRoomReadyState.ts`): players in a lobby see "Ready up — Mark yourself ready. The game begins when every seat is ready." with a button "I'm ready" / "Mark not ready" (pending labels "Marking…" / "Unmarking…"). Viewers without a seat see a panel titled "Game in play — Actions surface here when the table needs you." even though the game is still in setup. The setup screen shows three counters: Total players "filled/4", AI players, Ready players "ready/4"; and a seat list with, per seat: "Seat n", the name or "Waiting for player", a Ready / Not ready pill, a type pill (AI player / Human player / Open seat) and "Your seat".

---

## 6. AI seats

Logic `BE/services/game_flow/seats.rs:446-749,864-943`; handlers `BE/routes/games.rs:1238-1390`.

### 6.1 Who and when

- Caller must first pass the membership extractor (any human membership row, player or spectator; otherwise 403 `NOT_A_MEMBER`), then must be the host (`created_by == caller`), else 403 `FORBIDDEN` "Only the host can manage AI seats". Test: `handler_games_ai.rs:361-417`.
- State must be `LOBBY`, else 400 `PHASE_MISMATCH` "AI seats can only be managed before the game starts".
- Version must match (409).
- Consequence: a host who has left the lobby cannot manage AI seats (no membership row), but a host who left and then joined as a **spectator** can.

### 6.2 Add

Request fields: `seat?` (0-3), `registry_name?`, `version_info?` (the AI implementation version string), `config_seed?` (u64), `version`.

- If there are already 4 player rows: 409 `SEAT_TAKEN` "All seats are already filled".
- Seat: if given, must be <= 3 (else 400 `INVALID_SEAT`) and unoccupied (else 409 `SEAT_TAKEN` "Seat n is already taken"). If omitted, the numerically lowest free seat. The v2 frontend never sends a seat.
- Profile selection (`seats.rs:890-943`): `registry_name` defaults to the registry default, which is **Tactician** (`BE/ai/registry.rs:13`). Unknown name: 400 `VALIDATION_ERROR` "Unknown AI registry entry '…'". If `version_info` is given it must equal the server's current version for that AI, else 400 `VALIDATION_ERROR`; if omitted the current version is used. The profile row looked up is (name, version, variant "default"); missing: 400 `VALIDATION_ERROR`.
- Seed: stored only if supplied, **or** generated randomly when the chosen AI is the random player and no seed was supplied. Other AI types get no seed unless one is supplied.
- Membership created: AI, player, `is_ready = true`.
- An override row is always created with the generated display name and, if there is a seed, config `{"seed": n}`.
- Version +1, then the start check (section 5). If the game starts, further bumps follow.
- No limit on the number of AI seats other than the four seats; a host can fill three seats with AI. *(All four seats being AI is not reachable through add, because the host's own seat is human, unless the host has left the lobby and returned as a spectator: then four AI adds are accepted, the fourth starts the game, and the whole game is played by AIs inside that single request.)* **likely unintended**

### 6.3 Update

`seat` is required (400 `VALIDATION_ERROR` "seat is required" if missing; 400 `INVALID_SEAT` if > 3). The seat must be occupied (400 `VALIDATION_ERROR` "No player assigned to seat n") by an AI (400 `VALIDATION_ERROR` "Cannot update AI profile for a human player"). Profile is resolved exactly as for add (so omitting `registry_name` resets the seat to the default AI). The membership's profile is replaced. The seed is overwritten only if one results from resolution (supplied, or random for the random player); switching from the random player to another type leaves the old `{"seed"}` config in place. The display name is **not** regenerated. `is_ready` unchanged. Version +1. No start check. Test: `handler_games_ai.rs:181-283`.

### 6.4 Remove

If `seat` is given: must be <= 3, occupied, and an AI (same errors as update, with "Specified seat is not occupied by an AI player"). If omitted: the AI with the **highest** seat number is removed; if there are none, 400 `VALIDATION_ERROR` "There are no AI seats to remove". Override row and membership are deleted. Version +1. Test: `handler_games_ai.rs:285-359`.

### 6.5 AI display names

`generate_unique_ai_name` (`seats.rs:865-886`) with `friendly_ai_name` (`BE/repos/players.rs:14-22`):

- Pool of 16 names: Atlas, Blaze, Comet, Dynamo, Echo, Flare, Glyph, Helix, Ion, Jet, Kilo, Lumen, Nova, Orion, Pulse, Quark.
- Index = (fresh random 64-bit value XOR seat index) mod 16, so effectively a uniformly random pick each time.
- Uniqueness is checked against the resolved display names of all **seated** members of the game (spectators are ignored; for a conversion the row being converted is excluded). On collision a suffix is appended: "Nova 2", "Nova 3", … (the base name is not re-rolled).
- The name is stored in `ai_overrides.name` and is fixed for the life of that AI row.
- Human display names take part in the collision check, so an AI will not be called exactly the same as a seated human, but a human who joins later is not checked against existing AI names.

### 6.6 Profiles and overrides

- `ai_profiles` catalogue (`MIG:871-931`): unique (registry_name, registry_version, variant); fields display_name, playstyle, difficulty, config (JSON), memory_level, deprecated. Rows are synchronised from the code registry at startup; entries no longer in the registry are flagged deprecated (`BE/repos/ai_profiles.rs:143-250`). Deprecated profiles are not filtered anywhere in this area.
- Registry entries and default memory levels (`BE/ai/registry.rs:40-106`): Random Player 50, Heuristic 80, Strategic 90, Reckoner 90, Tactician 80. All variant "default". No difficulty values.
- `GET /ai/registry` returns every registered AI as `{name, version}` plus `default_name` (`routes/games.rs:332-345`). Test: `handler_games_ai.rs:418-`.
- `ai_overrides` (`MIG:1053-1104`): one row per membership (unique), fields `name`, `memory_level`, `config`. At decision time, effective memory level = override, else profile, else 100; effective config = profile config with override keys merged on top (`BE/services/game_flow/ai_coordinator.rs:144-166`, `BE/services/ai.rs:11-34`).
- **No HTTP path sets an override memory level or any config key other than `seed`.** The `memory_level` override column and `AiService::add_ai_to_game` (`BE/services/ai.rs:60-124`) are reachable only from tests/internal callers.

### 6.7 Frontend (`room/game-room/AiSeatManager.tsx`, `room/hooks/useAiSeatManagement.ts`)

- The AI panel is interactive when the viewer's seat equals the snapshot's `host_seat` and the phase is `Init` (`room/game-room-client.tsx:84-87`). Everyone else sees: "The host is configuring AI players for this game. Seating updates will appear once the match begins."
- "Add AI" always adds the registry default ("Defaults to Tactician") to the next open seat; it is disabled when no seat is open, while the registry is loading, or while any AI request is pending. Summary line "{bots} bots · {filled}/4 seats filled".
- Each AI seat row shows "Seat n", the AI's name, "Running {profile} · v{version}", a dropdown of registry entries (labelled by name only) that calls update on change, and a remove (bin) button that removes that specific seat.
- Footer: "All seats filled" or "n open seat(s) waiting for players". Empty state: "No bots are seated yet. Use the Add AI action to drop one into the next open seat."
- Toasts: "AI seat added", "AI seat removed", "AI seat updated"; failures show the backend message.
- The frontend never sends a seed or a specific seat on add.

---

## 7. Leave

Handler `BE/routes/games.rs:924-965`; logic `BE/services/game_flow/seats.rs:132-164,752-834`. Request: `DELETE` with body `{version}`.

Checks: version (409); caller has a human membership row, else **400** `VALIDATION_ERROR` "User {id} is not a member of game {id}".

Three cases:

1. **Spectator (any state)**: row deleted.
2. **Player, state `LOBBY`**: row deleted. The seat becomes empty. Nothing else changes: no host transfer, no reset of other ready flags, no deletion of the game even if no members remain.
3. **Player, any state other than `LOBBY`** (includes `COMPLETED`): the same row is converted in place to a substitute AI (`seats.rs:794-834`):
   - `player_kind = ai`, `human_user_id = NULL`, `original_user_id = leaver`, `ai_profile_id =` the default AI's default profile (Tactician); seat, role and `is_ready` unchanged.
   - A new override row is created with a freshly generated AI name (section 6.5) and no config (so no seed; memory level comes from the profile, 80).
   - Because all game data is keyed by seat, the AI inherits the hand, bids, tricks and cumulative score of the seat. Display everywhere (table, score sheet, history, winner banner) switches to the AI's name; the human's name disappears from the game.

In all cases version +1.

After commit:

- If the state before the leave was `LOBBY`: new state is broadcast and `PlayerLeft` causes "waiting longest" invalidation for the remaining humans.
- Otherwise (`was_active`): **no direct broadcast**. A background task is spawned that opens one new transaction and runs the AI loop until a human must act or the game completes (`routes/games.rs:845-917`). It broadcasts only if that loop changed the version. If it was not the leaver's turn (and no AI is next), the loop does nothing and other clients are **not told** about the substitution until the next change; the `PlayerLeft` transition is dropped. **likely unintended**
- If the leaver was the last human, the background loop plays the entire remainder of the game with four AIs in that one transaction and the game ends `COMPLETED` (loop bound 2000 actions, `orchestration.rs:207`). There is no detection of "no humans left" and no abandonment.

Host leaving: identical to any other player. `created_by` is never changed. In a lobby the host keeps the right to delete (it needs no membership) but loses the ability to manage AI seats until they have a membership row again; if they re-join they take the lowest free seat (not necessarily seat 0) and are still host. In a started game the host's seat becomes an AI and they can rejoin.

What the leaver can do next: after a lobby leave, join again (if a seat is free or an AI can be evicted) or spectate. After an in-game leave, rejoin (section 8) or spectate (the spectate check only looks for a human row, which they no longer have).

Frontend (`room/hooks/useGameRoomActions.ts:216-270`): a "Leave" button is on the setup screen, the in-game table and the game-over screen. A browser confirm ("Are you sure you want to leave? An AI will take over your seat and continue playing.") is shown only when the phase is neither `Init` nor `GameOver` and the viewer has a seat. The WebSocket is closed before the request and reopened if the request fails. On success: toast "Left game successfully" and navigate to `/lobby`. A string "Cannot leave game: the game has already started" exists but is unused *(inference: earlier rule, superseded by AI substitution)*.

Leaving a `COMPLETED` game as a player also converts the seat to an AI (the backend treats every non-lobby state alike), without confirmation; the finished game's seat is renamed to an AI name. **likely unintended**

---

## 8. Rejoin

Handler `BE/routes/games.rs:1398-1435`; logic `BE/services/game_flow/seats.rs:83-104,397-443`. Request `{version}`.

- Eligibility: there is an AI row in this game whose `original_user_id` is the caller. Otherwise 400 `VALIDATION_ERROR` "No AI seat found for user {id} to rejoin". Version must match (409).
- No state check and no other restriction: it works in any started state including `COMPLETED`, at any point in a round, any number of times (leave/rejoin can be repeated).
- Effect: the same row becomes `player_kind = human`, `human_user_id = caller`, `original_user_id = NULL`, `ai_profile_id = NULL`; the override row (AI name, any config) is deleted. Seat, hand, bids, score are whatever the AI left them as. `is_ready` unchanged. Version +1.
- Only the original occupant can reclaim a seat; nobody else can take over an AI seat in a started game. Host-added AIs (no `original_user_id`) can never be replaced after start.
- No AI loop is run by rejoin. If it is now this seat's turn, the game simply waits for the human. An AI action already committed stands.
- If the caller has meanwhile become a **spectator** of the same game, the update collides with the unique (game, user) index *(inference: surfaces as a 409 conflict from the database error mapping; the user must leave as spectator first)*. **likely unintended**
- Broadcast: new state; `PlayerRejoined` invalidates "waiting longest" for the game's humans.
- Response: 200 `{version}`.

Discovery: `can_rejoin` on list rows drives a "Rejoin" button in both lobby lists (`LobbyClient.tsx:333-342,427-436`). The handler first fetches the game state to learn the version, calls rejoin, toasts "Rejoined game successfully!" and navigates to the game. The snapshot also exposes `original_user_id` per seat (`BE/domain/snapshot.rs:15-16`) "for rejoin detection", but the game page itself offers no rejoin control. A user who opens the game URL after leaving sees it as a seatless viewer. Since `COMPLETED` games are not listed, rejoining a finished game is possible only by calling the API directly.

---

## 9. Spectate

Handler `BE/routes/games.rs:810-839`; logic `BE/services/game_flow/seats.rs:56-80,346-394`.

- Any signed-in user. Game must be `PUBLIC` (always true), else 403 with code `VALIDATION_ERROR` "Only public games can be spectated". Caller must have no human membership row in the game, else 409 `CONFLICT` "… already a member …".
- **No state check**: lobbies, started games and completed games can all be spectated.
- No limit on spectators per game or games per spectator.
- Effect: membership row with role spectator, no seat, not ready. Version +1 (the request carries no version; current is used). State broadcast to subscribers (so every spectator arrival and lobby-phase departure causes a state push to all players).
- What a spectator sees: the same public snapshot as players (seating with names, AI flags, ready flags, AI profile name/version, host seat, scores, bids, current trick, last trick, etc.) with viewer seat null, no hand and no bid constraints (`BE/routes/games.rs:151-211`). Score history is available (membership satisfied). No other player's hand is ever exposed.
- A spectator is counted in `viewer_is_member` (so lists show "Go to game" and the "In game" tag) but not in `player_count`. Spectators are invisible to others: no spectator list or count is exposed anywhere.
- Spectators cannot mark ready (422 `VALIDATION_ERROR` "Only players can mark ready") nor bid, choose trump or play (403 `INSUFFICIENT_ROLE`, `BE/routes/games.rs:1451-1456,1504-1509,1569-1574`).
- Becoming a player: only by leaving (row deleted) and then joining, and only while the game is in `LOBBY`. There is no direct conversion.
- Leaving: section 7 case 1.

Why spectating needs a row at all: real-time subscription to a game requires a `game_players` row with `human_user_id = user` (`BE/ws/game.rs:17-48`), and history requires the membership extractor. Plain `GET /state` does not. So a signed-in non-member who opens `/game/{id}` gets a working read-only page from HTTP (the breadcrumb even labels it "(spectating)", `FE/app/game/[gameId]/page.tsx:99-102`) but no live updates and no history *(inference from the two access checks)*.

Frontend: "Watch" calls spectate then navigates to the game. Its error mapping looks for 403 + code `FORBIDDEN` (to show "Only public games can be spectated") but the backend sends code `VALIDATION_ERROR`, so that message is never selected; 409 `CONFLICT` shows "You are already a member of this game" (`LobbyClient.tsx:189-213`).

---

## 10. Delete

Handler `BE/routes/games.rs:1624-1663`; repo `BE/repos/games.rs:176-208`. Request: `DELETE /{id}` with `{version}`.

- Only the host (`created_by == caller`), else 403 `FORBIDDEN` "Only the host can delete a game". No membership is required: a host who has left can still delete.
- **Any state**: lobby, mid-game, completed.
- Version must match, else 409 `OPTIMISTIC_LOCK`.
- Effect: hard delete of the game row; memberships, AI overrides, rounds, hands, bids, tricks, plays and scores go by cascade. Nothing is archived.
- **No broadcast and no notification** to other members or spectators. They find out when their next request returns 404 `GAME_NOT_FOUND`. Their "waiting longest" caches are not invalidated.
- Response 204 without ETag. Test: `apps/backend/tests/suites/routes/handler_games_if_match.rs:576-`.

Frontend: "Delete" button on every list row where `viewer_is_host`; browser confirm "Are you sure you want to delete this game? This action cannot be undone."; the server action fetches the current version first; toasts "Game deleted successfully", or on 409 "Cannot delete game: game was modified. Please refresh and try again." There is no delete control inside the game page, and since completed games are not listed, a completed game cannot be deleted from the UI.

---

## 11. Game end

- After round 26 is scored: state `COMPLETED`, `ended_at = now` (if not already set), `waiting_since` cleared, version bumped (`BE/services/game_flow/round_lifecycle.rs:220-249`). A `GameEnded` transition invalidates "waiting longest" for the game's humans.
- Nothing else happens: memberships, seats and ready flags are untouched; no cleanup, no archival, no expiry. Completed games remain in the database indefinitely.
- Visibility afterwards: the game appears in **no list**. It is reachable only at `/game/{id}`. Any signed-in user can fetch its state; members and spectators can fetch history; anyone can still spectate it; the host can still delete it (via API).
- Game-over screen (`room/game-room-view.tsx:714-829`, `FE/lib/game-room/game-stats.ts`): title "Game complete", "All 26 rounds played. Here's how the table did."; a Winner/Winners banner naming every seat that has the maximum total score (ties share; the banner is hidden if all four tie); statistics computed client-side from the round history (most common trump, most bid wins, per-player bid accuracy, rounds won, total tricks, biggest round, perfect rounds, final score); the score sidebar with final totals; the full score-history dialog; a "Leave" button.
- There is no "play again", rematch, or "new game with same players" feature, and no link back other than the breadcrumb/Leave.
- No persistent per-user statistics or game archive exist in this area.

---

## 12. Host powers and display names

### 12.1 Host

- Host = `games.created_by` (`BE/services/games.rs:718-723`). Fixed at creation; never transferred; not tied to a seat or to membership.
- Host-only actions: add / update / remove AI seats (lobby only), delete game (any state). Nothing else. The host cannot kick players or spectators, rename the game, change settings, reorder seats, or force a start.
- The snapshot exposes `host_seat`: the seat where a human membership's user equals `created_by`, **defaulting to 0** when the creator holds no human seat (`BE/routes/games.rs:67,110-112`). The frontend decides whether to show host controls from `viewer seat == host_seat` (`room/game-room-client.tsx:84-87`), not from `viewer_is_host`. Consequence: when the creator has left a lobby, whoever sits in seat 0 is shown the AI controls, and every use fails with 403. **likely unintended**
- There are no game settings at all (no round count, scoring variant, timer, visibility or seat-count options). The create modal's helper text says "everything else stays steady".

### 12.2 Human display names

- A user's `username` is set once at first sign-in: the identity provider's display name, trimmed, if non-empty; otherwise the local part of the e-mail address; otherwise the literal "user" (`BE/services/users.rs:166-176,250-268`). The column is a nullable string with **no uniqueness constraint** (`MIG:341`), and there is no endpoint in v2 to change it (`BE/routes/user.rs` only reads it) *(inference from the route file's field list)*.
- In a game, a human seat's name is the trimmed username, or `"User {id}"` if the username is NULL or blank (`BE/repos/players.rs:79-86`).
- Two humans with the same username appear with identical names at the same table; nothing disambiguates them.
- Name resolution order for any seat (`BE/repos/players.rs:42-122`): (1) non-blank override name; (2) for humans: AI-user friendly name if `users.is_ai`, else username, else "User {id}"; (3) for AIs without an override name: the profile's display name (e.g. "Tactician"), else a friendly name; (4) in snapshots only, a final fallback "Player {seat+1}".
- `GET /{id}/players/{seat}/display_name` returns the same resolved name; seat > 3 gives a validation error, empty seat gives not found. It requires only sign-in.
- The frontend falls back to "Seat n" when a seat has no name and shows "Waiting for player" for empty seats in setup.

---

## 13. Timestamps and counters

| Field | Set / changed by | Read by |
|---|---|---|
| `games.version` | 1 at creation. +1 by **every** mutation: join, spectate, leave, rejoin, ready (true or false), AI add/update/remove, deal, every bid/trump/card (human or AI). An AI add that starts the game produces several bumps in one request. | Optimistic lock on every mutation carrying `version`; ETag for `/state`, `/history`, `/display_name`; snapshot cache key; client decides whether a pushed state is newer. |
| `games.updated_at` | Set to now on every version bump (`BE/adapters/games_sea/mod.rs:36-44`). | List ordering (all three lists), "Updated …" on lobby cards. Because spectator joins/leaves and ready toggles bump it, any such activity moves a game to the top of the lists. |
| `games.created_at` | Creation. | Returned only. |
| `games.started_at` | First deal, if NULL. | Returned only. |
| `games.ended_at` | Completion, if NULL. | Returned only. |
| `games.waiting_since` | Set to now at game start (`round_lifecycle.rs:55-59`) and at the start of every accepted bid, trump choice and card play, human or AI (`BE/services/game_flow/player_actions.rs:60,149,198,242,291,396`). Cleared at completion. Not changed by subsequent-round deals, nor by leave/rejoin/spectate. | Ordering of "waiting longest". It means "time of the last game action", i.e. how long the current actor has been awaited. |
| `game_players.created_at/updated_at` | Row creation / any row update. | Not read by any behaviour in this area. |
| `game_players.is_ready` | Section 5. | Start check; setup screen. |
| `users.username` | First sign-in. | Display names. |

Mutations with a `version` in the body: leave, rejoin, ready, AI add/update/remove, delete (plus bid/trump/play). Mutations without: create, join, spectate (server uses the version it reads).

Push side effects after a committed mutation (`BE/routes/games.rs:1740-1849`): if the version changed, a "state available at version N" message goes to the game's subscribers; "your turn" goes to the human whose turn it became; "waiting-longest invalidated" goes to every human member (players and spectators) on game start, game end, player left (lobby case only, see section 7) and player rejoined, but not on join/spectate. Publishing is best-effort and never fails the request.

---

## 14. Edge cases

From tests and comments:

- Adding the last seat as an AI starts the game and the AI in seat 1 has already bid when the request returns (`handler_games_ai.rs:19-105`).
- Marking ready as the fourth ready player returns 204 and the game is in `BIDDING`, round 1 (`handler_games_ready.rs:69-138`).
- Non-host AI management returns 403 (`handler_games_ai.rs:361-417`).
- "Waiting longest": max five ids; games with other humans before solo-vs-AI games; ties on `waiting_since` by id (`apps/backend/tests/suites/services/game_waiting_longest.rs`).
- Comment in the add-AI path: the membership-change version bump must precede the start check because the deal performs its own bump (`seats.rs:650-653`).
- Comment in publish: a join "doesn't start games so shouldn't cause invalidation" (`routes/games.rs:1826-1827`).
- **There are no backend tests for join, leave, rejoin, spectate, or AI eviction on join**; the behaviour in sections 4, 7, 8 and 9 is derived from code alone.

From code reading:

- Joining a full lobby that contains an AI evicts the lowest-seated AI (section 4). The UI never offers this (full lobbies show "Full table"), so it is reachable only via a race (a seat fills between list refresh and click) or the raw API.
- A lobby can be left by everyone. It then has 0 players, stays in `LOBBY` forever, and is listed as joinable "0 / 4"; only the creator can delete it and nobody can add AIs to it unless the creator re-enters.
- A user is "not a member" after leaving a started game (their row has no `human_user_id`): `viewer_is_member` is false, `can_rejoin` is true, history returns 403, live subscription is refused, state fetch works.
- A substitute AI keeps `is_ready = true`; a rejoining human therefore also has it true (irrelevant after start).
- Leave → rejoin discards the AI's generated name; a later leave generates a new, probably different, name.
- Double leave: the second call fails 400 "not a member" (no human row any more).
- Ready on a non-lobby game: 422 `PHASE_MISMATCH`; join on a non-lobby game: 400 `PHASE_MISMATCH`. Same code, different HTTP status.
- Concurrent lobby actions (two joins, a join and a ready) can produce 409 `OPTIMISTIC_LOCK` for the loser even though they do not logically conflict, since each bumps the single game version. The unique (game, seat) index is the last line of defence against two users in one seat.
- The mid-game leave background task and the request that follows from another player can race on the version; the loser gets 409 or the background task logs an error and rolls back (leaving the game waiting on an AI until some later request runs the loop) *(inference)*.
- If a game's creator user row were deleted, `created_by` becomes NULL and **every list containing that game fails with a 500** for all users, because row conversion errors abort the whole response (`routes/games.rs:667-676,985-990`). The only user deletion in v2 is an internal sign-up race cleanup, so this is latent.
- The AI seat update path cannot clear a stored seed.
- Game name is never editable after creation.
- The setup screen's "Copy invite" copies the page URL; the recipient lands on a read-only view and must go to the lobby list to actually join (section 4).

---

## 15. Likely unintended / inconsistent behaviours, and open questions

### 15.1 Likely unintended or inconsistent

1. **Mid-game leave is not broadcast** unless the AI loop subsequently advances the game; the `PlayerLeft` event is dropped in that path (section 7).
2. **Leaving a completed game turns the seat into an AI** and renames the finished game's seat; rejoin is then possible on a finished game (sections 7, 8).
3. **Host controls are shown by seat, not identity**: `host_seat` defaults to 0 when the creator is not seated (section 12.1).
4. **Host as spectator can manage AI seats**, and can thereby start and fully auto-play a four-AI game in one request; host who simply left cannot manage AI seats at all (section 6.1, 6.2).
5. **Empty lobbies persist and stay listed**; no host transfer, no cleanup (section 14).
6. **Last human leaving a started game** makes the server play out all remaining rounds with AIs in one background transaction; the result is a `COMPLETED` game nobody watched (section 7).
7. **Joiner silently evicts an AI** from a full lobby, with the host's chosen AI lost; the UI neither offers nor explains this (section 4).
8. **Ready flags are never reset when the table changes**, so a game can start with a line-up some ready players never saw (e.g. host swaps a human's vacated seat for an AI and the game starts instantly) (section 5).
9. **Rejoin while holding a spectator row fails** on a database uniqueness error rather than a clear rule (section 8).
10. **Spectating a completed game is allowed**, and spectator joins/leaves bump the game version and `updated_at`, re-ordering lobby lists and pushing state to all players (sections 9, 13).
11. **`GET /state` and the display-name endpoint have no membership check**, while history and live updates do; "spectating" is thus half-available without a spectator row (section 9).
12. **Delete gives other participants no notification**, and is allowed mid-game (section 10).
13. **Frontend/Backend code mismatches**: spectate error mapping expects `FORBIDDEN` but receives `VALIDATION_ERROR`; "game filled up" is inferred from any 400 `VALIDATION_ERROR` on join; `PHASE_MISMATCH` is 400 on join but 422 on ready (sections 4, 9, 14).
14. **Seatless viewers of a lobby see "Game in play"** in the ready panel (section 5).
15. **`ABANDONED`, `PRIVATE`, the override `memory_level`, AI-user (`users.is_ai`) handling, `/joinable` and `/in-progress` endpoints, the "Your turn" label, and the join-error dialog texts are dead or unreachable** in the running product (sections 1, 3, 4, 6).
16. **Name length limit is in bytes** and a blank or whitespace-only name is accepted by the backend (section 2).
17. **Usernames are not unique and not editable**; identical names at one table are possible; AI names are only checked against humans at creation time (sections 6.5, 12.2).
18. **A game with a NULL creator breaks all lists** (section 14).
19. **Overview sorts timestamps as strings** (section 3.4).
20. **Updating an AI seat without a registry name resets it to the default AI**, and keeps a stale seed when switching away from the random player (section 6.3).
21. **`SCORING` is in the "active" filter although it is never a resting state** (section 1.1).

### 15.2 Open product questions for the rewrite

1. **Finished games**: should completed games be listed anywhere (history, "my games")? Should they expire? Can a player "leave" one, and what should that mean? Is spectating or rejoining a finished game meaningful?
2. **Closing AI-only games**: the rewrite closes a game when the last human explicitly leaves. What terminal state is that (the unused `ABANDONED`?), is it listed, and can a leaver still rejoin a closed game? Does a spectator count as a human for this rule? What about a game whose humans are all merely absent?
3. **Empty or host-less lobbies**: transfer host to another seated human, auto-delete when the last human leaves, or keep v2's behaviour?
4. **Host identity vs seat**: should host powers require being seated? May a spectating host manage AI seats? Should the host be able to kick players, rename the game, or start manually?
5. **Start rule**: keep "four seats filled and all humans ready, start instantly", including instant start when the host adds the fourth AI? Should changing the table (join, leave, AI add/remove/change) clear other players' ready flags? Should there be a countdown or host confirmation?
6. **Joining a full lobby with AIs**: keep AI eviction (lowest seat first)? Offer it in the UI? Let the joiner or host choose the seat?
7. **Seat choice**: always lowest free seat (v2), or selectable? Seat 0 always deals first and seat 1 always bids first; should the first dealer be randomised?
8. **Invite links**: should opening a game URL offer or perform a join (the v2 strings suggest it once did)? With all games public, is a share link still the invitation mechanism?
9. **Substitute AI**: fixed default profile (Tactician) or host/leaver choice? Keep the human's name with an "(AI)" marker instead of a random name, so history stays readable? Should the other players be told immediately?
10. **Rejoin**: unlimited leave/rejoin cycles? Any cooldown or restriction when it is the seat's turn? Should the game page itself offer "take your seat back"? Should another user ever be allowed to take over an AI seat in a started game?
11. **Spectators**: with "any signed-in user may spectate", is a persisted spectator row needed at all, or is spectating just viewing? Should spectators be visible to players (count or list)? Any cap? Should spectator activity affect list ordering or game version? How does a spectator become a player in a lobby (direct "take a seat" action)?
12. **Delete**: allowed mid-game and after completion? Soft delete or hard? How are other participants told?
13. **Lists**: which lists does the SPA need (v2 uses a single unpaginated "overview" polled every 5 s and splits it client-side)? Pagination, limits, server-side search? Should full lobbies be shown under "in progress"? Should lists show host name, player names, or spectator counts? Should every public in-progress game be listed to everyone?
14. **Limits**: any cap on concurrent games created or joined per user, AI seats per game (v2 allows three, or four via the spectating-host route), or spectators?
15. **Game name**: required or optional, trimmed, character (not byte) limit, default text ("{name}'s game" is currently produced client-side; server fallback is "Game {id}"), editable later?
16. **Display names**: enforce uniqueness per table (suffixing) or globally? Allow users to change their name? Reserve the AI name pool?
17. **AI configuration**: expose memory level or other per-seat overrides (schema supports it, API does not)? Keep seeds settable? Show deprecated profiles? Should changing a profile rename the AI?
18. **Error contract**: one status code per error code; distinct codes for "game full", "already a member", "not in lobby", "not public".
19. **Read access**: should state, history and display-name reads all follow the same rule (any signed-in user, per the rewrite's spectating decision)?
20. **`waiting_since` semantics**: keep "time of last action" as the basis for "next game needing me", and should leave/rejoin or a new round reset it?
