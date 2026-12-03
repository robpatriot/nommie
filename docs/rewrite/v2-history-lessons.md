# Lessons from the nommie-v2 git history

Source: read-only mining of the 1197 commits of nommie-v2 (2025-08-22 to 2026-04-10). All subjects were read; roughly 300 commit bodies and about 40 diffs were inspected.

Conventions used below:

- **Shown** = verifiable from a commit message, diff or doc change.
- **Inferred** = a reading of motive or cause that the commits do not state outright. Marked explicitly.
- **Rewrite status** is judged against the stated target: Go backend, Postgres only, protobuf + Connect RPC with server-streaming, React + Vite SPA, backend-run Google sign-in with cookie sessions, no Redis, each AI move in its own transaction.
  - *Avoided* = the stated architecture removes the cause.
  - *Partly* = the architecture removes one cause but an equivalent hazard remains.
  - *Attention* = nothing in the stated architecture prevents it.

Limits of the evidence:

- No commit in the history names Safari, iOS, WebKit, Android or any specific browser. Searches of messages and of frontend diffs for `safari`, `ios`, `webkit`, `dvh`, `100vh`, `safe-area`, `touch-action` found nothing relevant. The mobile lessons that do exist are browser-generic (backgrounded tabs killing sockets, layout feedback loops at narrow widths). Any Safari-specific behaviour will have to be discovered by testing, not from this history.
- Many early commits (Aug to Nov 2025) have one-line messages with no body. Where the cause was needed, the diff was read; otherwise the item is described only as far as the subject allows.
- Commit counts for reversals are rough (subject-line and diff-text matches), not exact accounting.

---

## 1. Game rules and scoring

### 1.1 The first trick of a round is led by the player left of the dealer, not the winning bidder
- **What happened (shown):** The first implementation had the winning bidder lead trick one (`set_trump` set `leader = bidder`, and the service looked up the winning bid to find the leader). It was changed so the player left of the dealer leads, and the rules doc gained that line. The next day a second copy of the same logic in the snapshot-loading service was found still using `turn_start = dealer_pos` and fixed to `(dealer_pos + 1) % 4`; a two-round test was added to check interaction with dealer rotation.
- **Commits:** `b9a6cd3a` (2025-10-13), `01570e16`, `3dd6324f`, `d4bc481e` (2025-10-14).
- **Rewrite status:** Attention. Write the rule down once, derive leader in one function, and test over two consecutive rounds so dealer rotation is exercised.

### 1.2 "Who acts next" must be derived, not stored
- **What happened (shown):** The snapshot reported `to_act = state.turn`, a stored field that was wrong after a trick resolved; the fix computed it as `(leader + plays_count) % 4`. The leader for a trick in progress was also wrong when derived from "last trick's winner" (it picked up an incomplete trick). The later sync rework states "Simplify turn derivation by removing sentinel fields and deriving from dealer/leader".
- **Commits:** `985a1a53` (2025-11-11), `4c034dca` (2026-01-26).
- **Rewrite status:** Attention. Derive turn from dealer, bids placed, and plays in the current trick; do not persist a `turn` column or sentinel values.

### 1.3 Hands sent to clients must have played cards removed
- **What happened (shown):** The snapshot returned each player's originally dealt hand; the same commit as 1.2 added removal of every played card when building the view. A later optimistic-update fix had to do the equivalent on the client.
- **Commits:** `985a1a53` (2025-11-11), `3f03ae20` (2026-03-08).
- **Rewrite status:** Attention. Decide whether hands are stored as dealt (and filtered on read) or stored as remaining; test "hand after N plays".

### 1.4 Cumulative totals must come from completed rounds only
- **What happened (shown):** `get_current_totals` took the latest round by number without checking completion, so totals displayed as 0 whenever a later round was in progress. Fixed by filtering to completed rounds.
- **Commits:** `d66b1807` (2025-11-12).
- **Rewrite status:** Attention. Test totals mid-round, not only at round boundaries.

### 1.5 Bidding constraints belong in the domain function, and the client needs them precomputed
- **What happened (shown):** The "no more than three consecutive zero bids" rule was added a few days after the first full game flow, in a separate validation path. Until a refactor two months later, the pure `place_bid` did not enforce either the zero-bid rule or the dealer "sum must not equal hand size" rule; the refactor moved both inside it. The UI then needed the same constraints to disable illegal choices, and the server was changed to compute the zero-bid lock only for the viewer rather than all four seats.
- **Commits:** `38df5ccb` (2025-10-14), `de431642` (2025-11-15), `6948cf20` (2025-11-18), `cf55bc8b` (2025-12-15).
- **Rewrite status:** Attention. One domain function validates a bid; the state message carries the viewer's legal bids so the client never re-derives rules.

### 1.6 No Trumps is a first-class choice everywhere, including the AI interface
- **What happened (shown):** No Trumps was added to the domain after the first pass; the AI trait still returned a plain suit, so AIs could not choose it until fixed. Naming flipped between `NoTrump` and `NoTrumps` and was standardised across the codebase later.
- **Commits:** `13327eb4` (2025-10-01), `bac6e2c2` (2025-10-13), `75071454` (2025-12-15).
- **Rewrite status:** Attention. Model trump as its own enum (four suits plus none) from the first proto definition.

### 1.7 Home-made RNG produced visibly biased deals
- **What happened (shown):** Dealing used a simple LCG with modulo reduction. Clubs was chosen as trumps noticeably more often; the cause was positional bias in dealing. It was replaced by a SplitMix64-style generator with rejection sampling. Separately, both heuristic AIs broke score ties by taking the first suit in the list, giving Clubs about 25.8% versus Spades about 21.5%; fixed with a rotation. Seeds were later tightened to 32 bytes with a database length constraint, and per-round and per-seat seeds are derived from a single game seed so games can be replayed.
- **Commits:** `40c93dfb` (2025-10-14), `c9e9cf22`, `1a8102a9` (2026-01-06), `641f7702` (2026-01-18).
- **Rewrite status:** Attention. Use a standard library shuffle with a seeded, well-regarded generator; never use `% n`; add a distribution test; avoid "first of equal" tie-breaks in AIs.

### 1.8 Statistical fairness tests are themselves a flakiness source
- **What happened (shown):** The first bias tests used chi-square bins and independence assumptions that produced false failures; they were rewritten twice, with sample sizes and thresholds adjusted for CI stability.
- **Commits:** `46cd28fd` (2026-01-06), `feb8e595` (2026-01-14), `902d6037` (2026-01-18).
- **Rewrite status:** Attention. Use fixed seeds and very conservative thresholds; fail only on strong signals.

### 1.9 Indexing conventions (seats, rounds, tricks) caused repeated churn
- **What happened (shown):** Tricks were changed to 1-indexed to match rounds; `hand_size` was added to history so AI authors did not have to compute it from a 1-indexed round number; seat labels and indexing were fixed in the UI; integer seats were later confined to boundary conversions across 70 files. Denormalised `hand_size` and `dealer_pos` columns were added and later removed as derivable.
- **Commits:** `80329a73`, `5c76115c` (2025-10-14/15), `35f27607` (2025-11-10), `24f2d9f7` (2025-11-18), `839a8005` (2025-12-25).
- **Rewrite status:** Attention. Fix the conventions in the proto file and domain types on day one; use a seat type rather than raw integers.

### 1.10 Phases that exist only as transitions should not be persisted states
- **What happened (shown):** `dealing` and `between_rounds` game states were removed "as not needed"; `started_at` and `ended_at` were only set correctly at the same time, six months in.
- **Commits:** `0b381fe4` (2026-02-10).
- **Rewrite status:** Attention. Keep the persisted state enum minimal; set lifecycle timestamps in the transition code.

---

## 2. Lobby and seat lifecycle

### 2.1 Auto-start must be checked after every seat-filling action, in one place
- **What happened (shown):** Game start was checked only in "mark ready", so a host who marked ready and then added the last AI got a game that never started. The check was extracted and called after adding AI seats. It broke again in a different way twice more (see 2.2 and 3.2).
- **Commits:** `5a4347ca` (2025-11-12), `6b099e4b` (2025-11-18).
- **Rewrite status:** Attention. A single "seats changed" post-step that evaluates the start condition, called from join, add-AI, ready and rejoin.

### 2.2 An action that triggers a cascade must not bump the version again with the caller's stale value
- **What happened (shown):** Adding the last AI started the game, which dealt and ran AI turns, bumping the version several times; the handler then called `touch_game` with the version from the request and failed the optimistic lock. The first fix predicted "will this start the game?" before acting; the later fix reordered so the membership bump happens before the auto-start check.
- **Commits:** `8f316cc2` (2025-11-18), `d1af472f` (2025-12-24), `d4f3e10e` (2026-02-03).
- **Rewrite status:** Attention. Check the caller's expected version once at the start of the transaction; everything after that increments from the row, never from the request.

### 2.3 Every lobby mutation must change the version and broadcast
- **What happened (shown):** Three separate fixes on one day: human join by invite link did not broadcast; the explicit join endpoint did not broadcast; ready/unready did not bump the version, so other clients' UIs stayed stale until reload.
- **Commits:** `224387ec`, `63fe5079`, `37fa9c04` (2025-12-24).
- **Rewrite status:** Attention. Make "commit, then publish" a property of the mutation wrapper rather than something each handler remembers. Membership rows are part of game state for versioning purposes.

### 2.4 GET must not join a game
- **What happened (shown):** Fetching the snapshot auto-joined the viewer. This was removed in favour of an explicit join call ("Simplified snapshot building to only read state").
- **Commits:** `cf0e2d70` (2025-12-24).
- **Rewrite status:** Attention. Opening a stream or fetching state is read-only; joining is an explicit RPC.

### 2.5 Join codes were built and then deleted in favour of invite links
- **What happened (shown):** Join-code generation, a conflict error and its translations were removed; joining became "navigate to the game URL". A human joining a full lobby replaces the lowest-seat AI.
- **Commits:** `218c9583` (2025-11-04), `3a7624e6`, `4b8619d1` (2025-12-24). 41 files, 584 lines deleted.
- **Rewrite status:** Attention (product decision). Do not build join codes. Decide deliberately whether a human displaces an AI in a full lobby.

### 2.6 Leaving an active game converts the seat to AI; rejoin needs the original user remembered
- **What happened (shown):** Leaving mid-game first deleted the membership; it was changed to convert the human to an AI in place, preserving hands, bids and scores. Twelve days later `original_user_id` was added so the player could take the seat back.
- **Commits:** `1a7932f6` (2025-12-24), `d97b5697`, `60f38ce5` (2026-01-05).
- **Rewrite status:** Attention. Model the seat as the stable entity with a changeable occupant, and keep the original user from the start.

### 2.7 Close the realtime subscription before leaving, and reopen if leave fails
- **What happened (shown):** The client was made to disconnect before the leave call "to prevent broadcasts to non-members" and to reconnect if the leave was rejected.
- **Commits:** `cf0e2d70` (2025-12-24).
- **Rewrite status:** Partly. With server-streaming, the server should end the stream itself when membership ends; authorisation must be re-evaluated on membership change, not only at subscribe time.

### 2.8 Spectators required nullable seat order and exclusion from ready/turn logic
- **What happened (shown):** A `role` column was added and `turn_order` made nullable; ready-state logic, the "next game" query and hand display each needed a spectator exclusion.
- **Commits:** `055fdaa8`, `f419725e`, `0da10c3c`, `e52e3f24` (2026-01-05).
- **Rewrite status:** Attention. If spectators are in scope, keep them out of the seats table entirely.

### 2.9 AI display names: unique within a game, varied between games
- **What happened (shown):** Duplicate AI names appeared at one table; then names were identical in every game because the generator was seeded with the profile id.
- **Commits:** `ce684515` (2025-11-11), `90599ba2` (2025-12-21).
- **Rewrite status:** Attention.

### 2.10 A missing viewer seat must not default to seat 0
- **What happened (shown):** The client defaulted `viewerSeat` to 0 and also carried the previous snapshot's seat forward when the server sent null, so the wrong seat was marked "You". Both were removed. A similar masking default sent requests to `/api/games/0/snapshot` when a route parameter was mishandled.
- **Commits:** `7361c660` (2025-11-12), `ff1104a5` (2025-12-12).
- **Rewrite status:** Attention. In proto3, absent scalars read as 0; use `optional` or a wrapper for seat and ids so "missing" is distinguishable from "seat 0".

---

## 3. AI orchestration

### 3.1 AI players should not be rows in the users table
- **What happened (shown):** AI players were first created as users; three days later they were moved to reusable profiles with per-game overrides "so they don't pollute the users table". Seeding moved from SQL migrations to idempotent runtime seeding under an advisory lock.
- **Commits:** `355953a8` (2025-10-11), `5b7b7831` (2025-10-14), `59a74be2` (2025-11-15), `49d17f01` (2025-12-28).
- **Rewrite status:** Attention.

### 3.2 Draining AI turns inside the caller's transaction couples unrelated concerns
- **What happened (shown):** `process_game_state` loops AI turns inside the transaction of the human action that triggered them. Consequences visible in history: about 1,400 redundant game loads per game until caching was added; a round cache to cut query counts; the version bumped many times per request (2.2); a later fix had to "gate drain on start"; and for the leave-game path the AI processing was moved to a spawned background task after commit so the HTTP response could return.
- **Inferred:** Because clients only see the state after the whole burst commits, a completed trick was never visible on screen, which is why the client-side trick pause (4.9) and the server-provided `last_trick` were needed.
- **Commits:** `ee929973`, `e7d92bfc` (2025-10-11/12), `b1176f76` (2025-11-18), `1a7932f6` (2025-12-24), `d4f3e10e` (2026-02-03), `0c057a34` (2026-03-10).
- **Rewrite status:** Avoided for the transaction coupling (one AI move per transaction). Attention for what replaces it: the driver that schedules the next AI move must survive restarts (a game left "AI to act" with nobody driving it), must not double-play when two triggers race, and each move must publish its own update.

### 3.3 Removing an AI type must not break games using it
- **What happened (shown):** Deleting a profile cascaded into games that referenced it. A `deprecated` flag was added; deprecated profiles are hidden from selection but still loadable by id.
- **Commits:** `2826295f` (2025-12-28).
- **Rewrite status:** Attention. Never hard-delete AI definitions referenced by seats.

### 3.4 Give AIs the information they need through one context, with documented indexing
- **What happened (shown):** The AI interface was reworked several times in one week: memory of completed tricks, game history, `hand_size`, `tricks_won`, and `legal_bids` relocation. An in-memory simulator was added later for fast AI evaluation.
- **Commits:** `7da5ec0e`, `16dff5fc`, `1a103150` (2025-10-12/14), `0b5fabb9`, `a2c96f5f` (2026-01-05), `61577f19` (2026-01-06).
- **Rewrite status:** Attention. Keep the domain engine free of I/O so a simulator can drive it directly.

---

## 4. Realtime sync, reconnection and mobile behaviour

### 4.1 Mobile browsers silently kill the connection when the tab is backgrounded; on return, reconnect and refetch full state
- **What happened (shown):** Three fixes over two months. First, reconnect attempts were suppressed while the page is hidden or frozen (to stop "background retry burn") and a resume handler was attached to `visibilitychange`, `pageshow`, `freeze`/`resume`, `focus` and `online`. Second, a full HTTP state refetch was added on every resubscribe "to recover missed messages". Third, the final fix notes "Mobile browsers silently kill ws connections on background"; the connection state was not being set to `reconnecting` when a reconnect was deferred, and server-side abrupt EOFs were downgraded from warnings to debug to stop log spam.
- **Inferred:** In the third fix, leaving the state at `connected` meant the effect that resubscribes and refetches never re-ran on return to foreground.
- **Commits:** `98b4854d` (2026-02-16), `ef19a136` (2026-04-05), `2dc6f57f` (2026-04-10).
- **Rewrite status:** Attention, high priority. A server stream over fetch/HTTP2 is killed in the same way. On every (re)open the server should send current full state as the first message; the client must treat hidden-to-visible as "assume the stream is dead until proven otherwise", and must not run retry timers while hidden. Abrupt client disconnects are normal and should not log as warnings.

### 4.2 Resume handlers and reconnect logic create duplicate connections unless there is exactly one owner
- **What happened (shown):** Duplicate sockets appeared four times from different causes: an effect dependency chain recreating `connect()` (server-side active connection count kept climbing); React StrictMode double-invocation (fixed with a generation counter checked by every handler, and by only closing sockets that are OPEN); nulling handlers before `close()` so `onclose` never fired; and install-once lifecycle listeners that captured the first provider instance's handler, producing a second socket on tab focus.
- **Commits:** `7755c1f7` (2025-12-21), `a5d161e4` (2025-12-28), `22bd079d` (2026-01-05), `5d4edf12` (2026-03-07).
- **Rewrite status:** Attention. Keep the stream manager outside the React component lifecycle (module-level singleton), give each attempt a generation number, ignore events from stale generations, and expose an active-stream count per user on the server to detect leaks.

### 4.3 State updates must be monotonic by version on both ends
- **What happened (shown):** Concurrent snapshot builds on the server could finish out of order, so a client's `last_version` regressed and it received stale state. Fixed with `max()` on the server and "ignore older versions" on the client. A later test suite covers same-version, undefined-version and rapid-progression cases.
- **Commits:** `d73fdcc5` (2025-12-27), `13a3ce71` (2026-02-13).
- **Rewrite status:** Attention. Every state message carries the game version; the client drops anything not newer; the server orders sends per stream. Decide what the client does when an optimistic change and a same-version server message collide.

### 4.4 Do not refetch over HTTP what the push channel is about to deliver
- **What happened (shown):** After each bid/play the client both invalidated its query (HTTP refetch) and received the pushed state, doubling work and causing flicker. Refetch-after-action was removed in December; a second copy of the same pattern in the mutation hooks was removed in January. Window-focus refetch was also disabled for game state because it caused flicker.
- **Commits:** `d70b3f8e` (2025-12-04), `743acff6` (2025-12-20), `f82f4fe0` (2026-01-19).
- **Rewrite status:** Attention. One writer to the client's game-state cache per event; the RPC response and the stream must not both trigger renders of different vintages.

### 4.5 One connection per user with explicit subscriptions, not one per game
- **What happened (shown):** The first WebSocket design used `/ws/games/{id}` with a hook-owned socket. It was replaced by a single user-scoped endpoint with a hello/ack handshake, topic subscribe/unsubscribe, server-side subscription authorisation, and user-scoped events such as `your_turn` delivered regardless of which game is on screen (suppressed for connections already subscribed to that game). An app-wide provider then took ownership of the connection.
- **Commits:** `c5c1318d` (2025-12-04), `4c034dca` (2026-01-26), `4a936b9d` (2026-01-29), `8a46a131` (2026-02-10).
- **Rewrite status:** Attention. Server-streaming is one-way, so "subscribe to another game" means a new stream or a separate RPC. Decide early whether there is one user-level stream (carrying turn notifications for all games) plus a game stream, because the "your turn elsewhere" feature depends on it.

### 4.6 Authorise subscriptions and send nothing before subscribe
- **What happened (shown):** The rework lists "Server-side validation ensures users may only subscribe to authorised games" and "No data before subscribe; ordering guarantees asserted" as acceptance items; tests assert behaviour rather than timing.
- **Commits:** `4c034dca` (2026-01-26).
- **Rewrite status:** Attention.

### 4.7 A failed push must tell the client, which then recovers by fetching
- **What happened (shown):** When building a snapshot for broadcast failed, clients got nothing and stayed stale. An error message type was added; the client refetches over HTTP and only shows an error if that also fails.
- **Commits:** `39c0bf9b` (2025-12-27).
- **Rewrite status:** Attention. A stream handler that fails to build a view should end the stream with an error so the client's reconnect path runs, rather than skipping the update.

### 4.8 Any inbound traffic counts as liveness; idle timeouts must not fire during activity
- **What happened (shown):** The heartbeat only counted ping/pong, so an actively used connection could time out. All received frames were made to refresh it. Protocol errors needed an explicit close before stop.
- **Commits:** `ca3e0903`, `f1c4f015` (2025-12-09).
- **Rewrite status:** Partly. Server-streaming needs server-sent keepalives so proxies and mobile networks do not idle the stream out, and so the client can detect a dead stream (see 4.1).

### 4.9 A completed trick must stay visible; this needs a pause and a rule about who may act during it
- **What happened (shown):** A 2-second client-side pause after trick completion was added, using server-supplied `last_trick` because the live state has already moved on. Next day: only the leader of the next trick may play during the pause; everyone else waits so they can see what was played. Card transition animations were removed because they glitched when the pause ended. The duration became a user setting (0 disables). Later a "Pausing..." status was added because it was the viewer's turn but input was disabled with no explanation.
- **Commits:** `fe0b83d5` (2025-11-20), `06085017`, `46db0262`, `683db7fd` (2026-01-03), `8f50420a` (2026-01-27).
- **Rewrite status:** Attention. With one AI move per transaction the server will emit intermediate states, but AI moves can still arrive faster than a human can read. Decide whether pacing is server-side (delay between AI moves) or client-side (queue and replay), and carry the previous trick in the state message either way.

### 4.10 Carry previous-round context into the next round's first phases
- **What happened (shown):** The final trick of the previous round is shown during bidding and trump selection, bids stay visible through the trick phase, and last round's position is highlighted during bidding. Each required extra fields in the bidding and trump snapshots.
- **Commits:** `d8387370` (2025-11-20), `239314cf`, `f996934b`, `bc8e6ad7` (2025-11-21).
- **Rewrite status:** Attention (state message design).

### 4.11 Content-Security-Policy and reverse-proxy routing both blocked the realtime connection on first deployment
- **What happened (shown):** CSP `connect-src` did not include the backend origin, blocking the socket; Caddy routed `/ws/*` to the frontend. Both fixed within days of the WebSocket launch.
- **Commits:** `eceb45ee` (2025-12-04), `c44a988f` (2025-12-09).
- **Rewrite status:** Partly. Same-origin Connect calls avoid the CSP `connect-src` problem; the proxy must still not buffer streaming responses and must have long enough timeouts.

### 4.12 Graceful shutdown hangs on open long-lived connections
- **What happened (shown):** Shutdown blocked on WebSocket teardown; a 2-second timeout and deterministic server stop were added, plus fixes for map-lock contention between shutdown and unregister, and a deadlock from removing an outer map entry while holding an inner reference.
- **Commits:** `a930e7a1` (2025-12-09), `8d366324`, `4991b1a8` (2025-12-11).
- **Rewrite status:** Attention. In Go, open streams keep `http.Server.Shutdown` waiting; cancel stream contexts first and bound the wait. Do not hold a registry lock while sending.

### 4.13 The ETag is an HTTP concern only; never synthesise one from pushed data
- **What happened (shown):** The client built an ETag from the WebSocket version and later sent it on a conditional GET; this was removed. Earlier, a 304 with an empty client cache needed a fallback, which was later replaced by an explicit error.
- **Commits:** `48aba468` (2025-12-20), `3d4461eb` (2025-12-27), `1327ef42` (2026-02-10).
- **Rewrite status:** Avoided if conditional GETs are not used at all (recommended: they added three fixes and no visible benefit once push existed).

---

## 5. Optimistic updates and client state

### 5.1 Read the expected version at send time, not from a closure
- **What happened (shown):** Actions captured the version in a React closure; by the time the user clicked, a push had advanced it and the server rejected the action with an optimistic-lock error. Fixed by reading the version from the cache at request time.
- **Commits:** `03a04ecd` (2025-12-23).
- **Rewrite status:** Attention. Also decide whether a player's own move should require a version at all: turn order already prevents double moves, and version checks make a player's action fail when an unrelated change (a spectator joining, a ready toggle) lands first.

### 5.2 A server echo of older state must not overwrite an optimistic update
- **What happened (shown):** Toggling ready flipped back briefly because an incoming snapshot with the old value overwrote local state during the mutation. Fixed by tracking the last synced server value. Rollback tests for bid, trump and card play were added later.
- **Commits:** `37fa9c04` (2025-12-24), `13a3ce71` (2026-02-13).
- **Rewrite status:** Attention.

### 5.3 Optimistic card play must update both the trick and the hand
- **What happened (shown):** The first optimistic update put the card in the trick area but left it in the hand until the server responded. Fixed two months later.
- **Commits:** `d722ff89` (2026-01-04), `3f03ae20` (2026-03-08).
- **Rewrite status:** Attention. Keep optimistic changes to plain state edits; the history explicitly keeps winner computation and phase transitions on the server.

### 5.4 Keep one client model of game state
- **What happened (shown):** The client held a "snapshot" shape from HTTP and a different message shape from the socket, with a transform between them. A 53-file unification replaced both with one `GameRoomState` model and renamed the endpoint from `/snapshot` to `/state`.
- **Commits:** `dcd11c20` (2026-02-13).
- **Rewrite status:** Avoided if one protobuf message is used for both the unary "get state" and the stream.

### 5.5 Background refreshes must not show loading indicators or block input
- **What happened (shown):** During the polling era a sync indicator flickered every 3 seconds and actions were blocked while a poll was in flight; this was changed to queueing actions and showing a "slow sync" notice only after 1 second. Later, `isFetching` was replaced by `isLoading` so background refetches do not show spinners. The manual sync button was eventually removed from gameplay.
- **Commits:** `bf806b6b`, `4b8d103d` (2025-11-19), `26b7c132` (2025-12-21), `a3f84ca3` (2026-01-01).
- **Rewrite status:** Attention.

### 5.6 Navigation and cache invalidation interfere
- **What happened (shown):** Invalidating list queries on create/join/leave caused re-renders that interfered with the navigation that followed; the invalidations were removed. Closing the create-game modal before navigation finished flashed the lobby; the modal now stays open until navigation completes.
- **Commits:** `f705797e` (2025-12-23), `60f38ce5` (2026-01-05).
- **Rewrite status:** Attention.

### 5.7 Toasts: one shared store, unique ids, FIFO, auto-dismiss
- **What happened (shown):** Separate hook instances each had their own toast state so some toasts never appeared; ids collided; ordering was changed from "warnings first" to FIFO; auto-dismiss with fade was added.
- **Commits:** `36390175` (2025-11-21), `d75daa48` (2025-12-21), `5e751af8`, `aca79b10` (2025-12-23).
- **Rewrite status:** Attention (minor).

### 5.8 Interaction decisions that were iterated
- **Shown:** No trump suit is preselected (users must choose) `9758f06a`; only the chooser sees the trump picker `21ab2cdb`; card play has an optional confirm step, a per-user setting `505a029b`; tapping outside the hand deselects a selected card `0d8ccd47`; bids can be entered before the player's turn with submit disabled `26b8e925`; trump selection was merged into the bidding panel `e3135b4e`; when the game completes only the scoreboard is shown `dcaa53c9`; spectator banners were removed in favour of a breadcrumb note `06802317`.
- **Rewrite status:** Attention (carry these over rather than rediscover them).

---

## 6. Auth and session

### 6.1 Two session layers (frontend session plus backend token) produced most of the auth bugs
- **What happened (shown):** NextAuth held a 14-day session while the backend JWT lived 60 minutes. Fixes included: duplicate login requests and an infinite redirect loop from proactive refresh; refresh that could not persist because cookies cannot be set during server-component render (leading to a separate HTTP-only cookie and three context-specific wrappers); users locked out of the home page when both expired after downtime; a WebSocket token route that did not refresh first; and three separate "stale session" handlers for server components, client queries and the socket provider.
- **Commits:** `c08d67ff`, `e1278e7d` (2025-11-06/07), `1c2ab39e` (2025-11-20), `498ef68b` (2025-11-30), `7ffe53df`, `1e5d0e2a` (2025-12-04), `9612c2b7`, `9d4e8756` (2025-12-24), `779412e1` (2025-12-27), `d9d2337a` (2026-01-16), `9f5e53ef` (2026-01-27).
- **Rewrite status:** Avoided (one backend-issued cookie session). Still needs one central 401 handler in the SPA with a guard against multiple simultaneous redirects.

### 6.2 A session that refers to a user who no longer exists must end cleanly
- **What happened (shown):** After a database reset, tokens named users that did not exist; the error was a 403 and caused loops. It was changed to 401 and routed through a sign-out path that clears cookies. The message was also changed to avoid revealing whether a user exists.
- **Commits:** `d0db1416` (2025-12-01), `4043ae4f` (2025-12-24), `d9d2337a` (2026-01-16).
- **Rewrite status:** Partly. Sessions in Postgres with a foreign key remove the mismatch; the client still needs "401 means clear local state and go to sign-in, once".

### 6.3 Backend unavailable must never be treated as signed out
- **What happened (shown):** A failed token refresh during backend downtime signed the user out; the token route returned 401 or 500 for connection errors, causing sign-out or reconnect storms. Fixed by classifying connection errors as 503 and guarding the stale-session handler.
- **Commits:** `a4f29aef` (2026-03-02), `a64addbe`, `4436c91e` (2026-03-10).
- **Rewrite status:** Attention. Only an explicit 401 from the backend clears the session; network errors and 5xx do not.

### 6.4 The allowlist is a registration gate, not a per-request check
- **What happened (shown):** The allowlist was first checked at signup, at login and in the per-request middleware (to invalidate sessions). A pre-check endpoint was added to stop work for disallowed emails. Later notes reverse this: the gate applies only when creating a new account; removing an email must not invalidate existing users; the pre-check wrongly blocked returning users and was removed. Setting admin emails while leaving the allowlist empty silently closed signup until an explicit open/restricted mode was added. The list moved from an environment variable to a table.
- **Commits:** `1b3dfa1d` (2025-12-03), `1ce9de80` (2025-12-24), `cfde5506` (2026-03-09), `f9e900a8` (2026-03-10), `e0ecea89` (2026-03-20, see `docs/auth-implementation-notes.md` in that commit).
- **Rewrite status:** Attention.

### 6.5 Identify users by provider subject, verify the ID token on the server, and expect email changes
- **What happened (shown):** For six months the backend trusted an email, name and subject posted by the frontend. Server-side Google ID token verification (JWKS, audience) and an identities table keyed by (provider, subject) arrived in March. A follow-up fixed returning users whose email had changed being looked up by email. Early on, a changed subject for a known email was made an explicit error; emails are normalised (NFKC) before comparison.
- **Commits:** `2b87d352` (2025-09-14), `1602b114` (2025-10-09), `bc41381c` (2026-03-08), `47503e9a` (2026-03-10).
- **Rewrite status:** Avoided for verification (backend-run sign-in). Attention for the identity model: key on subject, treat email as mutable, normalise before comparing.

### 6.6 First login is a race
- **What happened (shown):** Concurrent first requests for the same new user aborted transactions or created duplicates. Fixed with `INSERT ... ON CONFLICT DO NOTHING` then select, plus cleanup of orphan rows; a later fix added retry on a unique-email conflict and an atomic upsert for admin bootstrap.
- **Commits:** `7baff4a2` (2025-12-18), `aaed7342` (2026-03-10).
- **Rewrite status:** Attention. Use upserts for user and identity creation; a failed insert inside a Postgres transaction poisons the transaction.

### 6.7 Auth bypass flags reach production code unless removed deliberately
- **What happened (shown):** A `DISABLE_AUTH` bypass existed in the middleware and extractor and a frontend equivalent; both were removed in separate security passes two weeks apart.
- **Commits:** `a31a35cf` (2025-11-12), `1b7d025b` (2025-11-27).
- **Rewrite status:** Attention. Provide test-only session injection in test code, not a runtime flag.

### 6.8 Sign-out must be a real navigation
- **What happened (shown):** The sign-out button's click handler closed the menu and unmounted the form before it submitted ("Form submission canceled because the form is not connected"); a redirect after sign-out was also missing. Theme state also had to be reset on logout/login because a client-side navigation does not rebuild the document.
- **Commits:** `34aa688a` (2025-11-22), `63aeaf6b` (2026-01-13).
- **Rewrite status:** Attention. In an SPA, sign-out should clear all client caches and per-user settings; a full page load is the simplest way.

### 6.9 Behind a reverse proxy, cookie security and host trust need explicit configuration
- **What happened (shown):** NextAuth needed `trustHost` and secure-cookie settings when placed behind Caddy; the frontend also needed separate "browser-facing" and "server-to-server" backend URLs.
- **Commits:** `1219d6dd` (2025-11-27), `50eef42e` (2026-02-21).
- **Rewrite status:** Partly. The Go backend must derive scheme and host for the OAuth redirect URI and the `Secure` cookie flag from configuration or trusted forwarded headers, not from the raw request.

### 6.10 Security hardening arrived as a late batch
- **What happened (shown):** Rate limiting (auth 5/min, API 100/min per IP), security headers, CSP, body-size limits, tightened CORS, startup validation of required environment variables, security-event logging, PII redaction in logs, and hiding dependency details in 503 bodies were all added between late November and March.
- **Commits:** `8a3c85d9`, `c3be0f19`, `44ed47af` (2025-11-28), `98478113`, `a602d2a6` (2025-11-30), `a7c126fc`, `74aab6d8`, `b9263e52` (2025-12-01), `c0a61ee2` (2026-03-08).
- **Rewrite status:** Attention. Put these in the first server skeleton. Per-IP rate limits behind a proxy need the real client address.

---

## 7. Database, transactions and locking

### 7.1 Read anything you return or publish inside the transaction that wrote it
- **What happened (shown):** Handlers fetched the new game version after the transaction closure returned, using a pooled connection. This failed under the test harness (shared uncommitted transaction) and was fixed by returning the version from inside the transaction.
- **Commits:** `b01d6ca1`, `23de72ae` (2025-12-26), `8bb40328` (2025-12-24).
- **Rewrite status:** Attention. The mutation returns the post-commit version and the data to publish; nothing re-reads after commit.

### 7.2 Publish after commit, and treat publishing as best effort
- **What happened (shown):** Redis publish failures were made non-fatal to the HTTP request ("log errors but don't fail HTTP requests"), with reconnect loops for subscriber and publisher.
- **Commits:** `de64ba35` (2025-12-26).
- **Rewrite status:** Partly. No Redis removes the broker, but the rule stands: commit first, then notify; a lost notification must be recoverable by the client's refetch-on-reconnect (4.1). If more than one backend process is ever run, in-process fan-out is not enough (Postgres LISTEN/NOTIFY would be the no-Redis option).

### 7.3 Building one view per subscriber per update is expensive without sharing
- **What happened (shown):** A cache keyed by (game id, version) was added for the parts of a snapshot common to all viewers, with per-key deduplication to avoid a thundering herd; per-user parts (hand, bid constraints) are still built per viewer.
- **Commits:** `09a63949`, `8771e3f7` (2025-12-26).
- **Rewrite status:** Attention. Build the shared view once per version inside the mutation and derive per-viewer views from it in memory.

### 7.4 All mutations and multi-read operations go through one transaction wrapper
- **What happened (shown):** A codebase-wide refactor made transactions mandatory for mutation and consistent multi-read paths; an in-flight transaction counter later needed a guard so it decremented on cancellation or panic.
- **Commits:** `eaab4893` (2025-10-11), `dfafb178` (2026-02-27).
- **Rewrite status:** Attention. In Go, `defer tx.Rollback()` and context cancellation cover the equivalent.

### 7.5 Startup migration and seeding need a cross-process lock
- **What happened (shown):** Multiple processes and test threads initialising the same database raced. Advisory locks were introduced for migrations and AI-profile seeding, later consolidated into one helper with retry/backoff. Lock release on failure paths was fixed separately. Advisory locks must be taken and released on the same connection ("you don't own a lock" warnings came from using a pool).
- **Commits:** `0b2929b0` (2025-10-18), `c7e71274` (2025-10-30), `49d17f01` (2025-12-28), `f6d7f15f` (2026-03-05), `e0d550a7` (2026-03-10).
- **Rewrite status:** Attention. Hold `pg_advisory_lock` on one dedicated connection for the duration of migrate-and-seed.

### 7.6 The application role cannot run migration-library calls that create tables
- **What happened (shown):** The health check called an ORM helper that tries to `CREATE` the migrations table; the least-privilege app role logged permission errors on every probe. Fixed by querying the table directly.
- **Commits:** `8f32a8f9` (2025-12-10).
- **Rewrite status:** Attention if separate owner and app roles are kept.

### 7.7 Connection strings: percent-encode credentials
- **What happened (shown):** Passwords containing special characters broke the constructed URL.
- **Commits:** `cac0f79d` (2025-12-01).
- **Rewrite status:** Attention.

### 7.8 Serialise timestamps as RFC 3339 explicitly
- **What happened (shown):** Game dates were serialised with the default `to_string()` format and were changed to explicit RFC 3339. (Inferred: the default format was not parsed correctly by the client; the commit says only "Fix game date serialization".)
- **Commits:** `ba20e654` (2025-12-21).
- **Rewrite status:** Avoided if `google.protobuf.Timestamp` is used throughout.

### 7.9 "Updated at" is not a business timestamp
- **What happened (shown):** `updated_at` was bumped by every mutation including membership changes, then reused to order "waiting longest". A dedicated `waiting_since` column replaced it (see reversal R7).
- **Commits:** `8f316cc2` (2025-11-18), `e52e3f24` (2026-01-05), `7bd81686` (2026-02-03).
- **Rewrite status:** Attention.

### 7.10 Use database enums and length constraints for closed sets and fixed-size values
- **What happened (shown):** Enum-like text columns were converted to Postgres enums in March; the RNG seed column got a fixed length and a check constraint in January.
- **Commits:** `641f7702` (2026-01-18), `073b24fc` (2026-03-09).
- **Rewrite status:** Attention (schema design).

---

## 8. Layout, responsiveness and browser quirks

### 8.1 Do not measure a container whose size depends on the thing being laid out
- **What happened (shown):** The hand of cards computed overlap from its container width using a `ResizeObserver`; at mobile widths this formed a feedback loop ("rapid jittering/bouncing between states"), with a horizontal scrollbar appearing and disappearing, which in turn changed the width. The fix computed overlap from the viewport width, used absolute positioning, and suppressed scrollbars. Earlier fixes for flicker during measurement and card clipping preceded it.
- **Commits:** `ae934987` (2025-11-19), `b64bfb11`, `c4a79efa`, `0abae3f5` (2025-11-20), `58ae45e4`, `6a021e0d` (2025-12-16).
- **Rewrite status:** Attention, high priority. Compute card layout as a pure function of viewport width and card count; never let the result change the measured input; avoid layouts where a scrollbar can toggle.

### 8.2 The hand must fit without scrolling, and the layout must be deterministic and stable between renders
- **What happened (shown):** Horizontal scrolling was replaced by a two-row fallback with scaling (minimum scale 0.75); then a suit-aware split that keeps suits together, prefers balanced rows and keeps the previous arrangement unless it can improve; then performance fixes (the layout was computed three times per render); then a full rewrite as a "deterministic decision tree"; then fixes so legal cards are never hidden and same-colour suits are not adjacent when one suit is void. About 42 commits touch the hand component.
- **Commits:** `a52a6fbf` (2025-12-17), `acfeb54a` (2025-12-21), `15c393a0` (2025-12-29), `9e697048` (2026-01-15), `cf939667` (2026-01-16), `10be6ffd` (2026-01-18).
- **Rewrite status:** Attention. Port the final decision-tree algorithm and its unit tests rather than starting from a simple overlap formula.

### 8.3 Fix the height of areas whose content count changes
- **What happened (shown):** The trick area used `minHeight` and grew as cards were added, shifting everything below it. Changed to a fixed height computed from card dimensions.
- **Commits:** `c97bf1c6` (2025-12-21).
- **Rewrite status:** Attention.

### 8.4 Dim overlapping cards with filters, not opacity
- **What happened (shown):** Opacity-based dimming let the card underneath show through; replaced with grayscale/brightness filters.
- **Commits:** `ae934987` (2025-11-19).
- **Rewrite status:** Attention.

### 8.5 Scale the trick area and the hand together
- **What happened (shown):** Cards in the trick area and the hand scaled at different rates; a shared scale derived from the hand's viewport width was introduced. The trick area switches between a diamond layout above 640px and a row layout below.
- **Commits:** `c78bb808` (2025-12-17), `d6117bf0` (2025-12-18), `1950a96f` (2025-12-30).
- **Rewrite status:** Attention.

### 8.6 Progressive disclosure breakpoints were found by trial
- **What happened (shown):** Play-area grid collapses at 640px rather than 1024px; trick area minimum width 260px; grid columns need `minmax(0, 1fr)` rather than a minimum pixel width; hand title hidden below 400px (but always shown when it carries the "waiting for" message); legal-play hint hidden below 320px; header button reduces to an icon below 275px; minimum supported width 220px; seat cards lose badges below 640px; long labels have short forms for mobile.
- **Commits:** `96f40477`, `c3c4d524` (2025-12-16), `faa1c340`, `89ed1979`, `8f3cdfa1` (2025-12-17), `bd43f99f` (2025-12-18), `b80432e2` (2025-12-30).
- **Rewrite status:** Attention (carry the numbers over as a starting point).

### 8.7 Conditional elements in a header cause layout shifts that defeat media-query listeners
- **What happened (shown):** Swapping a button for a badge depending on a setting caused constant re-renders with subscribe/unsubscribe cycles, and in the production build media queries stopped responding to viewport changes. The element was removed rather than swapped.
- **Commits:** `fe1c45ab` (2025-12-29).
- **Rewrite status:** Attention. Subscribe to `matchMedia` through a stable external-store hook; prefer CSS media queries over JS where possible.

### 8.8 Hydration mismatches from reading the viewport or theme during first render
- **What happened (shown):** `useMediaQuery` read `matchMedia` in its initial state, mismatching server HTML; replaced with `useSyncExternalStore` returning false on the server. Theme needed an inline boot script placed outside the framework's script handling so it runs before first paint.
- **Commits:** `670637f7` (2025-12-18), `bc90b5f6` (2026-01-12).
- **Rewrite status:** Avoided for hydration (Vite SPA, no SSR). The flash-of-wrong-theme still applies: set the theme class from an inline script in `index.html` before the bundle loads.

### 8.9 Theme state has two axes and one authority
- **What happened (shown):** "Theme name" and "colour scheme" (light/dark/system) were conflated and then separated; the server was made the source of truth with local storage as a cache; cross-tab sync uses storage events; OS-level scheme changes are observed. About 36 commits mention theme or appearance. Tailwind v4 was attempted, rolled back to v3 "for compatibility", then migrated properly four weeks later, with the dark selector changed from a data attribute to a class.
- **Commits:** `e4cea12d` (2025-11-20), `f3c1063a` (2025-11-28), `defd3b39` (2025-12-22), `700ff365` (2025-12-25), `e4e14ecb` (2026-01-09), `37c37cbe`, `28866f47`, `7d2646f8`, `63aeaf6b` (2026-01-11 to 01-13).
- **Rewrite status:** Attention. Name the two axes separately from the start and choose the dark-mode selector mechanism once.

### 8.10 Development effects run twice
- **What happened (shown):** StrictMode double-mounting produced duplicate sockets (4.2) and duplicate logging; several components were adjusted for React 19 effect rules.
- **Commits:** `f3c1063a` (2025-11-28), `465b2221` (2025-12-18), `22bd079d` (2026-01-05).
- **Rewrite status:** Attention. Applies unchanged to a Vite React SPA.

### 8.11 Testing on a physical phone needs the dev server reachable
- **What happened (shown):** The dev frontend was bound to `0.0.0.0` so `adb reverse` works.
- **Commits:** `0dff1ec5` (2026-02-16), the same day as the first backgrounding fix.
- **Inferred:** Real-device testing began around this date, which is when the backgrounding bugs (4.1) were found.
- **Rewrite status:** Attention. Set up real-device testing early; the OAuth redirect and cookie `Secure` flag need a plan for non-localhost dev hosts.

---

## 9. Internationalisation

### 9.1 Retrofitting i18n touched every component; error text must come from codes
- **What happened (shown):** i18n was added four months in across about 20 commits in two days. User-facing errors were centralised to derive from backend error codes; a check script verifies every known code has a translation in every locale, and unknown codes are logged at runtime.
- **Commits:** `759ee9bd`, `d0a19c79`, `d41dd0e8`, `517581ab` (2025-12-21), `38288502`, `932a4de2`, `e58cbd2a` (2025-12-22).
- **Rewrite status:** Attention. Start with message catalogues and stable error codes (Connect error details); the server sends codes, never display text.

### 9.2 Namespaced message loading silently drops keys
- **What happened (shown):** Nested providers replaced rather than merged parent messages, so child layouts lost `errors` and `toasts`; three fixes followed.
- **Commits:** `7daeec84`, `b885b020` (2025-12-21), `b0777598` (2025-12-22).
- **Rewrite status:** Avoided if a single provider loads all namespaces (the app is small enough).

### 9.3 Automated missing/unused key checks need allowances
- **What happened (shown):** The check script was fixed for false positives and negatives, and taught that card symbols, ranks and some direction names are legitimately identical across languages.
- **Commits:** `e1c94bc0` (2025-12-24), `4fe38eaa` (2025-12-24), `311e8f96` (2025-12-22).
- **Rewrite status:** Attention.

### 9.4 "Use browser default" needs a three-state preference
- **What happened (shown):** The locale preference had to distinguish "not sent", "explicitly cleared" and "set"; a cookie is kept in sync so the choice applies before the user record loads.
- **Commits:** `ac2742fa`, `05e63578` (2025-12-21).
- **Rewrite status:** Attention. In protobuf, model this with `optional` plus a field mask or an explicit "clear" flag.

### 9.5 Dates and numbers are locale-formatted; terminology was settled
- **What happened (shown):** Formatting helpers using `Intl` were introduced. English copy uses "trumps" as the noun, "trump suit" and "trump cards" as compounds, and a British tone.
- **Commits:** `7d4e07f2` (2025-11-18), `59ef2d98` (2025-12-22), `c0c33d34` (2025-12-31).
- **Rewrite status:** Attention (carry the glossary over).

---

## 10. Deployment, TLS and Caddy

### 10.1 Path namespaces shared between frontend and backend collide
- **What happened (shown):** Under one origin, `/ws/*` went to the frontend; `/api/ws-token` had to go to the frontend while `/api/ws/token` went to the backend; `/api/auth/check-allowlist` was intercepted by NextAuth's `/api/auth/*`; internal readiness paths had to be excluded from the public site.
- **Commits:** `c44a988f` (2025-12-09), `767480c8` (2025-12-28), `8ea778a3` (2026-03-01).
- **Rewrite status:** Partly. Connect paths are `/package.Service/Method`, which do not collide with SPA routes, but the OAuth callback, health endpoints and static assets still need an explicit routing table, and internal endpoints must not be exposed through the proxy.

### 10.2 Use the proxy's native environment substitution
- **What happened (shown):** A templated Caddyfile with a shell entrypoint was built and replaced two days later by Caddy's `{$VAR}` syntax.
- **Commits:** `8c9faee5` (2025-12-26), `767480c8` (2025-12-28), `5d1b0457` (2026-01-06).
- **Rewrite status:** Attention (minor).

### 10.3 Postgres TLS certificates: persistence, cache invalidation and file ownership
- **What happened (shown):** Certificates generated at image build were lost when the container was recreated until moved to a dedicated volume; changing the CA did not invalidate the Docker cache; the CA had to be installed before switching to a non-root user; expiry warnings were added at startup. About ten commits over nine days.
- **Commits:** `9e894ebc`, `06889a08` (2025-12-02), `1c304b99` (2025-12-03), `041ac6b3` (2025-12-09), `70a5ad4d` (2025-12-10), `eb444ab3`, `cb31dabd` (2025-12-11).
- **Rewrite status:** Attention if database TLS is kept. If the database is on the same host or private network, consider whether `verify-full` with a private CA is worth this cost.

### 10.4 Environment variable handling changed five times
- **What happened (shown):** dotenvx, then script-built URLs, then runtime-only environment (no dotenv in the binary), then compose `env_file` precedence over shell, then a single canonical base URL from which public URL and CSP are derived, then split again into browser-facing and internal URLs. A compose variable written as a literal string rather than a substitution went unnoticed for a time.
- **Commits:** `afef422d` (2025-08-27), `42307afa` (2025-09-04), `718b0982` (2025-11-27), `1fd70a84` (2025-11-28), `d16fd2da` (2026-01-03), `6c8fbf19` (2026-01-18), `50eef42e` (2026-02-21).
- **Rewrite status:** Partly. A same-origin SPA needs no build-time backend URL. Validate required configuration at startup and fail fast.

### 10.5 Container hygiene arrived late
- **What happened (shown):** Non-root users, pinned base images, image tags, unified build contexts, and replacement of hand-written dependency caching ("flakey ... cache poisoning") with a standard tool. The migration CLI had to be added to the backend image.
- **Commits:** `c10171c8` (2025-12-01), `a16fb522` (2025-12-23), `58b77039` (2026-01-14), `31993f60`, `81e1563f` (2026-02-24).
- **Rewrite status:** Attention.

---

## 11. Test flakiness and time handling

### 11.1 Timer-driven logic needs an injectable scheduler; fake timers and sleeps were banned
- **What happened (shown):** Flaky tests were fixed in November (twice) and January by mixing real and fake timers. In March a rule was written prohibiting global fake timers, sleeps, long `waitFor` timeouts and test-only interval reductions, and requiring a scheduler abstraction with a manual test driver; the socket provider and readiness provider were refactored to take one, and a test-only branch (`IS_TEST`) was removed from production code.
- **Commits:** `cb26ea19` (2025-11-13), `d955b532` (2025-11-28), `7cd6ca13` (2026-01-07), `1eb1acbe` (2026-03-06), `3e0b413a` (2026-03-07).
- **Rewrite status:** Attention. Inject clocks and schedulers into reconnect, backoff, trick-pause and AI-pacing code on both client and server from the start.

### 11.2 One transaction per test, rolled back, gives isolation and parallelism; mock databases were abandoned
- **What happened (shown):** A mock-database registry and a "mock strict" feature were built and removed within a week ("we can achieve the same end without that extra complexity"). Tests moved to a real database with a shared transaction rolled back at the end; serial markers were removed. Tests that need real commits (concurrency) are a separate category and must clean up. Long-lived connection tests needed the shared transaction passed into the session.
- **Commits:** `25d308ef`, `4dd4ec4d` (2025-09-10/11), `74e3dd58`, `a4825290` (2025-09-13), `e06e5ad5` (2025-09-17), `a24ef3a1` (2025-09-26), `3b5421d1` (2025-10-08), `235e0620` (2025-10-09), `c14f6d97` (2025-10-10), `9b2f59a5` (2025-12-19).
- **Rewrite status:** Attention. Note the trap in 7.1: code that reads outside the transaction passes in production and fails under this harness (or the reverse). Per-AI-move transactions will need real commits in tests.

### 11.3 Global mutable test state breaks parallel runs
- **What happened (shown):** A module-level query client shared between tests caused races; replaced by one client per test. Mock implementation queues leaked between tests until reset explicitly. The HTTP mocking layer had to be told to ignore WebSocket URLs.
- **Commits:** `d955b532` (2025-11-28), `142e0e12` (2025-12-20), `1eab1335` (2025-12-28).
- **Rewrite status:** Attention.

### 11.4 Keep long and statistical tests out of the default run
- **What happened (shown):** Slow tests, regression tests and performance tests were split into separate suites; property tests were capped at 8 cases by default; a 26-round test was shortened by constructing late-game state directly; integration tests were grouped into fewer binaries to cut compile time.
- **Commits:** `4621387b` (2025-10-10), `fa546e6e`, `3c9bb80c`, `27810e87` (2025-10-13/14), `7f954683` (2025-10-18), `f2d24477` (2025-11-02).
- **Rewrite status:** Attention. Provide test helpers that build a game at an arbitrary phase.

### 11.5 Refuse to run tests against a non-test database
- **What happened (shown):** A guard requiring the test database name to end in `_test` was added.
- **Commits:** `1f2871ed` (2026-03-10).
- **Rewrite status:** Attention.

---

## 12. Readiness and degraded mode

### 12.1 A full readiness subsystem cost more than any single feature
- **What happened (shown):** See reversal R6. The individual bugs are instructive: a lost wakeup in the monitor; "ready" reported while the pub/sub subscriber was still down; a dead subscriber never resurrected; flapping when only the publisher failed; a gate error code that marked the database down when only Redis was; retries of persistent failures adding a 5-second delay before detection; duplicate recovery events; and sign-out on outage (6.3).
- **Commits:** `fab79c49` (2026-02-26) through `8dd849e6` (2026-03-08); key fixes `4e6c631e`, `a4f29aef`, `63c8ba76`, `bdc6a618`, `2429fbbc`, `9d473da7`, `a161a488`.
- **Rewrite status:** Partly. With Postgres as the only dependency the state space collapses to "database reachable or not". Keep it to: a liveness endpoint, a readiness endpoint that pings the database, one public error code for "unavailable" with `Retry-After`, and a client banner driven by the stream being down plus a failing probe. Do not retry requests that failed with "unavailable"; do not log expected outage errors as errors.

### 12.2 After recovery, refetch once
- **What happened (shown):** The client marks "needs reconcile" on outage and refetches once when a recovery generation counter increments, rather than on every failed attempt.
- **Commits:** `38560ade` (2026-03-04), `93075b53` (2026-03-06).
- **Rewrite status:** Covered by "send full state on stream open" (4.1).

---

## Big reversals

### R1. SQLite added, then removed
- **Tried (shown):** SQLite support (file and in-memory) was added on 2025-10-15 alongside Postgres, documented as "SQLite (testing/local dev)". It required backend-branching migrations, a database-kind parameter through configuration, pools and tests, file locks for bootstrap, a shared-pool cache, SQLite-specific error codes and translations, and tests gated or skipped per backend (for example tests needing persistence were skipped on in-memory SQLite).
- **Abandoned (shown):** Removed on 2026-03-10 with the message "simplify Postgres-only design", one day after a commit that added Postgres enums "with SQLite fallback". The removal deleted 1,687 lines across 42 files.
- **Why (inferred):** The enum work the day before needed a second code path for every enum column; that appears to have been the point at which the dual-backend cost outweighed faster tests. No commit states the reason beyond "simplify".
- **Cost:** about 17 commits name it in the subject; about 44 commits touch SQLite-related text; five months of carrying two code paths.
- **Rewrite:** Avoided (Postgres only).

### R2. JWT replaced by Redis-backed opaque sessions
- **Tried (shown):** From 2025-08-31 the backend issued its own JWT at login, held by the frontend alongside the NextAuth session. Lifetime, refresh, storage location (NextAuth token, then a separate HTTP-only cookie), and context-specific refresh wrappers were all reworked (see 6.1).
- **Abandoned (shown):** On 2026-03-20 a single squashed change replaced JWTs with opaque tokens in Redis with a sliding 24-hour TTL, a 90-second single-purpose WebSocket token, immediate revocation on logout, and "no client-side refresh". It deleted 2,454 lines across 78 files. The accompanying notes say they record "gotchas from a previous implementation attempt".
- **Why (inferred):** The design doc lists the properties gained (server-side expiry, revocation, no refresh logic) but does not state a motive; the long tail of refresh and stale-token fixes is the likely driver. The notes show at least one earlier attempt at this migration was discarded.
- **Cost:** 38 commits name JWT in the subject; about 160 commits touch JWT-related text.
- **Rewrite:** Avoided in substance (backend cookie sessions in Postgres). Carry over: sliding expiry, immediate revocation, allowlist only at registration (6.4), and a decision on how the stream authenticates (a same-origin cookie works for fetch-based streaming, so no separate stream token should be needed).

### R3. Polling replaced by WebSockets
- **Tried (shown):** From early November 2025 the game room polled the snapshot endpoint (every 3 seconds per the flicker fix) with ETag conditional GETs, plus a refresh after each action. Problems recorded: indicator flicker on every poll, actions blocked during polls, manual refresh racing automatic polls, flaky timer-based tests.
- **Abandoned (shown):** A WebSocket design doc was written on 2025-11-29 and the implementation landed on 2025-12-04 with Redis pub/sub for multi-instance fan-out; polling code and the `isPolling` flag were removed the same day.
- **Why (shown/inferred):** The commits show the UX and test problems; that these motivated the switch is inferred.
- **Cost:** about 4 weeks and roughly 14 commits on polling behaviour; the ETag machinery outlived it and needed further fixes (4.13).
- **Rewrite:** Avoided (server-streaming from the start).

### R4. Sync model rework
- **Tried (shown):** (a) 2025-12-04: per-game socket, hook-owned, full snapshots pushed. A prototype a few days earlier published only the version over Redis. (b) 2025-12-19: socket writes into the query cache as the single source of truth. (c) 2026-01-26: single user-scoped endpoint, handshake, topic subscriptions, all mutations centralised behind one service that is the sole publisher, "monotonic game/version semantics across WS and HTTP paths", "replay-safe, reconnect-safe". (d) 2026-01-29: app-wide connection provider. (e) 2026-02-13: single client state model, endpoint renamed from snapshot to state.
- **Why (shown):** The (c) message lists removal of "legacy snapshot-style publishing and ad-hoc side effects"; the preceding weeks show missed broadcasts (2.3), version races (4.3), duplicate refreshes (4.4) and the need for cross-game turn notifications (R7).
- **Cost:** (c) alone rewrote the routes file (about 1,200 lines removed) and touched the domain; (d) replaced about 1,380 lines of frontend; (e) touched 53 files. Roughly 87 commits name WebSocket or realtime in the subject.
- **Rewrite:** Attention. The end state is the design to copy: one mutation path that commits then publishes; versioned full-state messages; one client model; a user-level channel for cross-game events.

### R5. Optimistic locking: DTO field, then If-Match, then body field, then renamed
- **Tried (shown):** 2025-10-10: optimistic locking with an expected version in the request DTO, replaced the same day by ETag/If-Match headers. 2025-11-13: If-Match extended to all mutations. 2025-11-27: ETag parsing had to handle suffixes such as `-gzip` and multiple values; the same day locking was separated from HTTP caching and moved back to a `lock_version` body field. 2025-12-15/16: a parameter was renamed "expected" to "current" and back on consecutive days. 2025-12-26: `lock_version` renamed to `version` across 70 files, since the same number now also ordered realtime messages.
- **Why (shown/inferred):** The ETag parsing fix shows intermediaries altering the header; the rules doc afterwards says mutations take the version in the body and ETags are for conditional GET only. That proxy mangling was the motive is inferred.
- **Cost:** about 37 commits.
- **Rewrite:** Attention. One integer `version` on the game, carried in every state message and (where needed) in mutation requests; no HTTP header semantics. See 5.1 on whether moves need it at all.

### R6. Readiness subsystem
- **Tried (shown):** Before 2026-02-26, backend-down handling was ad hoc ("startup window" suppression, per-route handling). A readiness manager (dependency states, monitor task, gate middleware, `livez`/`readyz`) and a frontend degraded mode (provider, banner, query observer, recovery polling) were introduced in one 74-file commit and then reworked almost daily for eleven days: notify-driven monitor, lost-wakeup fix, lock-poisoning handling added then removed by switching lock type, endpoint paths moved, optimistic "assume ready" frontend, permanent versus transient failure classification, a 39-file "service monitor" pass adding suspect/degraded modes, error-code normalisation to a single public code, and four fixes for Redis pub/sub health specifically.
- **Why (shown):** Commit messages cite flapping, stuck "recovering", sign-out on outage, and "ready" reported while pub/sub was down.
- **Cost:** roughly 40 commits in eleven days.
- **Rewrite:** Mostly avoided by having one dependency. See 12.1 for the minimal version worth keeping.

### R7. "Last game" to "longest waiting"
- **Tried (shown):** 2025-11-12: header button for the most recently active game. 2026-01-05: changed to the game that has waited longest for the user's turn, ordered by `updated_at`, with fallback to most recent; every mutation invalidated the query. 2026-01-18: exclude the current game so the button always goes somewhere. 2026-01-19: prioritise games with other humans. 2026-01-30 to 02-01: server pushes a `long_wait_invalidated` message on game start/stop and leave/rejoin. 2026-02-03: dedicated `waiting_since` column replaces `updated_at`. 2026-02-09: fallback removed; invalidation published per user; client cache becomes a documented state machine over a pool of up to five game ids with coalesced refetches. 2026-02-13: lobby shows "your turn" markers.
- **Why (inferred):** `updated_at` moved on any mutation, so it did not measure waiting time; per-mutation invalidation caused refetch loops during play (the cache doc lists "refetch loops are avoided" as a constraint).
- **Cost:** roughly 15 to 20 commits; the final cache commit alone was 1,225 lines.
- **Rewrite:** Attention. If the feature is kept: store `waiting_since` per game (or per seat), let the server own ordering, and push a small "your turn list changed" event on the user-level stream rather than building a client state machine.

### Smaller reversals worth knowing
- **Mock database for tests** built and removed in a week (11.2).
- **Join codes** built then replaced by invite links (2.5).
- **Auto-join on snapshot GET** removed (2.4).
- **AI players as users** replaced by profiles (3.1).
- **Scrolling hand** replaced by no-scroll scaling layout, then rewritten again (8.2).
- **Tailwind v4** attempted, rolled back, redone a month later (8.9).
- **Caddyfile template** replaced by native substitution after two days (10.2).
- **Allowlist enforcement point** moved from every request to registration only (6.4).
- **Route parameter handling** was "fixed" to synchronous and reverted the same day when it broke game loading (2.10).
- **Dynamic-dispatch repositories** replaced by generics, and several error enums consolidated into one, during September and October 2025 (Rust-specific; not relevant to Go).

---

## Top ten lessons most likely to bite a from-scratch rewrite

1. **Backgrounded mobile tabs kill the stream silently.** On return to foreground, assume it is dead, reconnect, and get full state; never run retry timers while hidden; send full state as the first message of every stream. (4.1; found only after real-device testing began, six months in.)
2. **Exactly one owner for the stream, outside React's lifecycle, with a generation counter.** Duplicate connections arose four separate ways, including StrictMode and resume listeners. (4.2)
3. **Versioned, monotonic, full-state messages; drop anything not newer; one writer to the client cache per event.** (4.3, 4.4, 5.4)
4. **Every mutation goes through one path that validates the expected version first, commits, then publishes.** Lobby actions forgot to broadcast three times; cascades re-used stale versions three times. (2.2, 2.3, 7.1)
5. **Card layout must be a pure function of viewport and card count.** Measuring a container that the layout itself resizes produced jitter and toggling scrollbars on phones. Fix heights of areas whose content count changes. (8.1, 8.3)
6. **A completed trick needs deliberate pacing and a rule for who may act during it.** With per-move AI transactions this becomes a pacing design question, not just a client timer. (4.9, 3.2)
7. **Optimistic updates: read the version at send time, do not let stale echoes overwrite pending local state, and update every affected piece (trick and hand).** (5.1 to 5.3)
8. **Unavailable is not unauthenticated.** Only an explicit 401 clears the session, once; network errors and 5xx never sign the user out or trigger retry storms. (6.2, 6.3, 12.1)
9. **Inject time.** Reconnect backoff, trick pause, AI pacing and probes need a controllable scheduler or the tests will be flaky; this was learned three times before a rule was written. (11.1)
10. **Derive, do not store or default.** Turn, leader, hand size and dealer are derivable; a missing seat or id must never read as 0 (a real hazard with proto3 scalar defaults). (1.2, 1.9, 2.10)

Close runners-up: seeded standard RNG with no modulo and no first-of-equal tie-breaks (1.7); `waiting_since` rather than `updated_at` for anything user-visible (7.9); allowlist at registration only (6.4); upserts for first login (6.6); the AI driver must survive restarts and not double-play (3.2).
