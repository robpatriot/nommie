# 01 — Audit of nommie-v2: findings and recommendations

**Status of this document:** draft for review. Nothing in it has been agreed yet.
**Written:** 2026-12-02.
**Subject:** the nommie-v2 codebase, checked out alongside this repo at `../nommie-v2` (last commit 2026-04-10). All file paths below are relative to that repo root unless stated otherwise.

## How this document fits in

This repo (`nommie`) will be a ground-up rewrite of nommie-v2.

- **`decisions.md` is the canonical record of what has been decided. Read it first.** Where it conflicts with a recommendation here, it wins. Several recommendations below have already been replaced or withdrawn there (for example, the backend will be written in Go, not Rust, and storage will be normalised tables, not a snapshot).
- This document is the audit of v2: the source of the findings (`F-nn`) and recommendations (`R-nn`) that the decisions refer to. It has not been edited to reflect later decisions.

**Every recommendation in this document is to be reviewed individually, and those not accepted discarded.** Until a recommendation is marked agreed, treat it as a proposal, not a decision. Do not start implementing from this document.

## How to read it

- **Part 1** describes v2 as it is (facts).
- **Part 2** lists what is worth keeping (`K-nn`).
- **Part 3** lists the problems found (`F-nn`), each with evidence and why it matters.
- **Part 4** lists recommendations for the rewrite (`R-nn`). Each names the findings it addresses, gives the reasoning and trade-offs, and has a **Decision** line to be filled in on review: `Open`, `Agreed`, `Rejected`, `Amended` or `Deferred`.
- **Part 5** is an appendix of reference detail (endpoints, schema, minor issues).

## Method and confidence

- The audit was done by reading code. **Nothing was built, run, tested or measured.** All performance statements are inferences from the code, and any numbers are estimates.
- Five parallel reviews covered: backend core (domain, services, persistence), backend edge (routes, auth, WebSocket, errors), AI players and simulator, frontend, and everything around the code (infra, tests, docs, git history).
- The headline claims were then spot-checked directly against the source. Items checked this way are marked **[checked]**. Unmarked items rest on a reviewer's reading alone and are probably right but less certain.
- Items marked *(impression)* are judgements, not facts.

---

# Part 1 — v2 as it is

## 1.1 Size and history

- About 110k lines across 690 tracked files; 1,197 commits from 2025-08-22 to 2026-04-10; one branch (`main`), no tags, commits straight to main.
- Solo developer working with AI agents (Cursor, Claude).
- Commit cadence peaked at 334 commits in December 2025 and tailed off to 8 in April 2026.
- 220k lines inserted against 97k deleted, so roughly 45% of everything written was later removed.
- Most-changed files: `apps/backend/src/routes/games.rs` (85 changes), `game-room-view.tsx` (78), `game-room-client.tsx` (53), `apps/backend/src/error.rs` (47).
- Mid-project reversals visible in history: SQLite support added then removed; `lock_version` renamed to `version`; JWT auth replaced by Redis sessions; the WebSocket/TanStack sync model reworked.
- Version numbers disagree: root `package.json` 1.1.0, Cargo workspace 1.3.0, frontend 1.0.0.

## 1.2 Stack

| Layer | Choice |
|---|---|
| Backend | Rust, Actix Web 4, `actix` + `actix-web-actors` (WebSockets), SeaORM 1.1, sqlx |
| Data | PostgreSQL 16 (custom image with private-CA TLS), Redis 8 (sessions and pub/sub) |
| Frontend | Next.js 16 App Router, React 19, NextAuth 5.0.0-beta.30 (Google), TanStack Query 5, next-intl 4 (5 locales), Tailwind 4 |
| Tests | cargo-nextest, proptest, Vitest, Testing Library, MSW. No browser/e2e tests |
| Deploy | Docker Compose on a single self-managed host; Caddy (built with the Cloudflare DNS plugin) as the single origin in front of frontend and backend |
| Repo | Cargo workspace of 6 crates (`apps/backend`, `apps/migration-cli`, `packages/{migration,db-infra,backend-test-support,ai-simulator}`) plus a pnpm workspace whose only real member is `apps/frontend` |

## 1.3 Game rules implemented

Nomination Whist with fixed house rules, specified in `docs/game-rules.md`:

- Exactly 4 players, clockwise.
- 26 rounds with hand sizes 13 down to 3, then 2, 2, 2, 2, then 3 up to 13. Fresh shuffled deck each round; dealer rotates.
- Each player bids 0..hand_size once. Dealer bids last and may not make the bids sum to the hand size. A player may not bid 0 more than three rounds in a row.
- Highest bid chooses trump (earliest bidder wins ties). Choices: four suits or No Trumps.
- Player left of dealer leads; follow suit if able; highest trump wins, otherwise highest of lead suit; winner leads next.
- Scoring: 1 point per trick, plus 10 for making the bid exactly (including a bid of 0). No negative scores.
- After round 26 the highest total wins; ties are joint winners.

## 1.4 Feature scope

- **Lobby and seating:** create game, list joinable / in-progress games, join, leave, rejoin, ready-up with auto-start, spectate.
- **AI:** add/update/remove AI seats; a human who leaves mid-game is converted to an AI; AI profiles with per-game overrides and a 0–100 "memory level"; five registered AIs (Random, Heuristic, Strategic, Reckoner, Tactician — Tactician is the production default).
- **Play:** the full 26-round game, per-viewer state, round history, last-trick display, optional card-play confirmation, configurable trick display pause.
- **Around the game:** "longest waiting game" navigation (jump to the game that has been waiting on you longest), user settings (theme, colour scheme, locale, card confirmation, trick pause), a rules/guide page, five locales (en-GB, fr-FR, de-DE, es-ES, it-IT), themes.
- **Access and admin:** Google sign-in, email allowlist (glob patterns), admin role with user search and grant/revoke, audit log.
- **Tooling:** an in-memory AI simulator (`packages/ai-simulator`) with a Python analysis script.
- **Not present:** stats or leaderboards; PWA support; private games (the code has visibility branches but every game is created Public **[checked]**); the Expo mobile app that `docs/project-milestones.md` marks complete never existed in git history.

## 1.5 Backend architecture

- **Layering:** `entities` (SeaORM models) → `adapters/*_sea` → `repos` → `services` → `routes`, with a `domain` module intended to be pure game logic. Transactions are opened by a `with_txn` helper (`apps/backend/src/db/txn.rs`).
- **Domain:** one mutable `GameState` struct representing a single round (`domain/state.rs:73-97`), mutated by `place_bid`, `set_trump`, `play_card`, `apply_round_scoring`. About 3k lines plus about 5k lines of tests.
- **Persistence:** fully normalised. 14 tables: `games`, `game_players`, `game_rounds`, `round_hands`, `round_bids`, `round_tricks`, `trick_plays`, `round_scores`, plus users, auth identities, options, AI profiles/overrides and admin audit. Hands and played cards are JSONB. No snapshot column and no event log.
- **Per action:** `load_game_state` rebuilds `GameState` from rows (`services/games.rs:32-376`); the domain function runs; the service hand-writes the row changes and bumps `games.version` (`services/game_flow/player_actions.rs`).
- **Concurrency control:** optimistic locking with `UPDATE … WHERE version = expected` (`adapters/games_sea/mod.rs:25-70`), backed by unique indexes on (round, seat), (round, order), (trick, seat), (trick, order).
- **AI turns:** after a human action, `process_game_state` loops AI turns inside the same request and the same database transaction, capped at 2,000 iterations (`services/game_flow/orchestration.rs:198-305`) **[checked]**.
- **Migrations:** a single 2,000-line init migration (`packages/migration/src/m20250823_000001_init.rs`), run at startup under a Postgres advisory lock using an owner role; the app runs as a separate restricted role.

## 1.6 Auth

- NextAuth (frontend) obtains a Google ID token and posts it server-side to the backend's `POST /api/auth/login`.
- The backend verifies it with the `openidconnect` crate (discovery, key rotation, `email_verified`), applies the email allowlist, and creates an opaque UUID session token stored in Redis with a 24-hour sliding expiry (`apps/backend/src/auth/session.rs`).
- Next sets that token as an httpOnly, SameSite=Lax `backend_session` cookie. Because Caddy serves both apps on one origin, the browser also sends it directly to `/api/*` and `/ws`.
- **There is no JWT any more.** It was replaced by Redis sessions, but the README, CONTRIBUTING, env examples and several frontend filenames (`backend-jwt-*`) still describe JWT. No Rust source references `BACKEND_JWT_SECRET` **[checked]**.
- Admin access: database role → capability → an `AdminPrincipal` extractor.

## 1.7 Realtime

- Client messages: `hello{protocol}`, `subscribe{topic}`, `unsubscribe{topic}`.
- Server messages: `hello_ack`, `ack`, `game_state`, `your_turn`, `long_wait_invalidated`, `error`.
- `game_state` is a full snapshot for that viewer: a public `game` part, a `viewer` part (`seat`, `hand`, `bid_constraints`) and a `version`. `GET /api/games/{id}/state` returns the same envelope.
- Flow: commit → publish `{game_id, version}` to Redis → the same process receives it via pattern-subscribe → a DashMap registry finds the sessions → each session actor rebuilds its own snapshot from the database and pushes it. The shared (public) part is cached by (game, version).
- Heartbeat: ping every 20s, timeout at 40s.
- Game mutations go over HTTP, not the WebSocket. They carry `version` in the JSON body and return 204 with an ETag.

## 1.8 Frontend architecture

- Routes: `/` (landing, sign-in), `/lobby`, `/game/[gameId]` (setup, play, game over, spectate), `/settings`, `/guide`, `/admin/users`, plus `/api/ws-token`, sign-out routes and health routes.
- Each page is a thin Server Component that checks auth, fetches one snapshot and hands it to a single large client component tree.
- **Every HTTP call from the browser to the backend goes through Next.** The client calls a Server Action, which calls `fetchWithAuth`, which calls Rust. This includes card plays, state refreshes and a 5-second lobby poll. Only the WebSocket connects directly.
- Game state flow: server-rendered snapshot → TanStack Query cache → WebSocket `game_state` snapshots applied if their version is newer (`hooks/useGameSync.ts:88-106`). Bids, trump and plays are applied optimistically and rolled back on error.
- 42 client files; 37 test files with 256 tests; 5 locales × 9 namespaces.

## 1.9 Tests, tooling, deployment

- **Backend tests:** about 20.8k lines in `apps/backend/tests` (114 files) plus about 4.8k lines of in-source tests, against about 31.6k lines of non-test source. Organised as suites (`adapters`, `auth`, `authz`, `db_txn`, `performance`, `routes`, `services`, `websocket`). One shared `*_test` database; each test runs in a transaction that is rolled back; the database name must end `_test`. Almost no serial tests.
- **Frontend tests:** about 12.3k of 30.8k TypeScript lines are tests or test support.
- **Quality gates:** a pre-commit hook (clippy with warnings as errors, eslint, prettier, nightly rustfmt, i18n checks) and `scripts/guardrails.sh` (layering rules enforced with ripgrep). The hook does not run tests.
- **CI:** none. There is no `.github/`, `.gitlab-ci.yml` or equivalent **[checked]**.
- **Task running:** root `package.json` scripts, several of them long inline shell one-liners with pid files and port checks.
- **Environment:** no dotenv loader; variables must be sourced manually in each shell; the database URL is assembled from about 10 separate variables.
- **Deployment:** `docker/prod/compose.yaml` builds five images on the host (Postgres with TLS, backend, frontend, Redis, Caddy), tagged only `:latest`. Secrets are gitignored env files. No deploy script. No backup mechanism anywhere.
- **Observability:** structured logs with a per-request trace id and PII redaction; `/api/livez`, `/api/readyz`. No metrics, error tracking or alerting.
- **Docs:** 21 files in `docs/` (about 3.5k lines), a 449-line README, a 358-line CONTRIBUTING, and an `agent/` directory of 13 short rule files reached through `AGENTS.md`.

---

# Part 2 — Worth keeping

Each of these is something v2 got right and the rewrite should preserve in some form. They are also subject to review.

**K-01 — The rules, as verified behaviour.** Every rule spot-checked in the code matches `docs/game-rules.md`: hand-size schedule (`domain/rules.rs:8-23`), dealer bid restriction (`domain/bidding.rs:86-102`), tie-break by earliest bidder (`:114-150`), three-consecutive-zero rule (`:199-236`), trick resolution (`domain/tricks.rs:163-185`), scoring (`domain/scoring.rs:43-51`), dealer rotation (`domain/state.rs:142`). `docs/game-rules.md` itself is a clear, short spec.

**K-02 — The property-test suite.** `apps/backend/src/domain/tests_props_*.rs` (about 2k lines, with a committed regressions file) checks invariants across generated games. It can act as the executable specification for a new engine.

**K-03 — Deterministic dealing.** A 32-byte seed per game, with a per-round ChaCha20 seed derived from it (`domain/dealing.rs`, `domain/seed_derivation.rs`). Hands can always be re-derived from the seed, which helps testing, replay and debugging.

**K-04 — Optimistic versioning of game state.** A version number on the game that every mutation must match makes double-plays and races structurally safe.

**K-05 — The snapshot wire design.** Full per-viewer snapshots carrying a version, split into a public `game` part and a private `viewer` part; a WebSocket event means "there is a new version", and resync after a disconnect is just a re-subscribe. It is idempotent and self-healing. The reviews found no path that leaks another player's hand to a player, spectator or non-member.

**K-06 — Opaque server-side sessions with backend verification of Google ID tokens.** The backend never trusts client-posted identity fields. Internal `users.id` is the canonical identity, with provider identities in a separate table.

**K-07 — The AI decision interface.** A narrow, synchronous trait with three methods (`choose_bid`, `choose_play`, `choose_trump`) that receives only the AI's own hand plus public state (`apps/backend/src/ai/trait_def.rs:147-286`, `domain/player_view.rs:80-158`). The AIs import only domain types.

**K-08 — AI conformance tests and engine-owned legality helpers.** `apps/backend/tests/ai_conformance.rs` runs every registered AI through the same checks; `legal_plays` and `legal_bids` belong to the engine.

**K-09 — The imperfect-recall idea.** Completed tricks reach an AI through a memory that degrades each card to exact / suit only / rank category / forgotten according to a 0–100 level, seeded deterministically (`apps/backend/src/ai/memory.rs:135-248`). It is a good difficulty lever that feels human.

**K-10 — An in-memory simulator that reuses the real engine.** `packages/ai-simulator` plays games with no database (about 8 ms per game, per the reviewer) using the real domain functions, with JSONL output.

**K-11 — Test isolation by rolled-back transactions.** One `_test`-guarded database, each test in its own rolled-back transaction, runs in parallel under nextest. (The way it is wired into production code is a problem — see F-21 — but the idea is good.)

**K-12 — Mechanical guardrails.** Strict clippy, the layering script, the i18n key-parity scripts, strict TypeScript with zero `any` and zero `ts-ignore` in non-test code, eslint with zero warnings allowed. These are the only rules that demonstrably held; prose rules rotted (F-27).

**K-13 — Code hygiene.** Zero TODO/FIXME/HACK markers and no `unwrap`/`expect`/`panic` in non-test backend code in the areas reviewed.

**K-14 — Typed error codes with Problem Details.** An `ErrorCode` enum with a uniqueness test, RFC 7807 response bodies carrying `code` and `trace_id`, and infrastructure detail sanitised on 503 responses.

**K-15 — Database role separation.** An owner role for migrations and a restricted app role for runtime (`docker/postgres-tls/init.sh:56-63`).

**K-16 — Frontend assets worth porting.**
- WebSocket lifecycle handling for mobile browsers: generation counter, handshake timeout, backoff, resume on page freeze/visibility/online (`apps/frontend/lib/providers/web-socket-provider.tsx:22-45, 380-487`). Hard-won knowledge; the logic is worth porting even if the React wrapper is not.
- Pure, tested logic: `layout-engine.ts`, `game-stats.ts`, selectors and phase guards.
- CSS-only playing cards (`PlayingCard.tsx`) with localised aria-labels; no image assets.
- The semantic-token theme system in `globals.css`.
- A lean dependency list (6 runtime dependencies, no UI library).
- Complete translations in 5 locales.

**K-17 — The agent-docs shape.** A short canonical `AGENTS.md` with pointer files for each tool and terse topic rules. `agent/testing.md` (no sleeps or fake timers) is good.

**K-18 — Structured logs with a per-request trace id**, returned to the client in error bodies.

---

# Part 3 — Findings

Ordered by area. Severity is a judgement: **High** (shapes the rewrite), **Medium** (should be fixed by design), **Low** (worth knowing).

## Game engine and domain

### F-01 — Game rules and derived state are implemented several times (High)

There is no single place that answers "whose turn is it", "who won the bidding", "what may this seat legally do" or "what is the score".

- Whose turn: `services/games.rs:294-353`, `services/game_flow/ai_coordinator.rs:339-466`, `domain/game_context.rs`, `domain/player_view.rs`.
- Winning bidder: `domain/bidding.rs:114`, `repos/player_view.rs:264`, and again as SQL ordering in `adapters/bids_sea/mod.rs:38`.
- Scoring: `domain/scoring.rs`, and again by hand in `services/game_flow/round_lifecycle.rs:181-196`, which forces `state.phase = Scoring` (`:146`) to get the domain function to cooperate.
- Follow-suit: `domain/tricks.rs:23` and `domain/player_view.rs`.
- Round view assembly: `load_game_state`, `repos/player_view.rs:15-167` and `services/round_cache.rs:166-285` are near-copies.
- The three-consecutive-zero-bid rule sits outside `place_bid`, so the service has to remember to call it (`player_actions.rs:95`). `domain::bidding::legal_bids` (`:35`) ignores both the dealer rule and the zero rule.
- The frontend re-implements bid rules as well (`apps/frontend/app/game/[gameId]/_components/game-room/BiddingPanel.tsx:142-168`).

**Why it matters:** every copy is a place for the rules to diverge, and every rule change must be made in several places. It has already produced a latent bug: `determine_trick_leader` treats `trick_no == 0` as the first trick (`domain/player_view.rs:17-29`) **[checked]**, but tricks are numbered from 1, so the leader is `None` on the first trick. It is masked only because `legal_plays` skips the turn check when no cards have been played.

### F-02 — The domain state type allows illegal states (Medium)

- `GameState` is a struct of `Option` fields plus a phase enum, so combinations that should be impossible can be constructed. Six `require_*` runtime helpers (`domain/state.rs:164-198`) exist to detect them.
- `PlayerId` and `Seat` are both bare `u8`.
- `apply_round_scoring` silently does nothing when its invariants are violated (`domain/scoring.rs:21-39`).
- There are three `Card` types (domain, `repos::hands`, `repos::plays`) and three phase enums (domain `Phase`, database `GameState`, `PhaseSnapshot`).

**Why it matters:** correctness depends on runtime checks that callers must remember, and conversions between parallel types are a steady source of boilerplate and bugs.

### F-03 — The domain is not actually pure (Low)

`domain/game_transition.rs:4` imports the SeaORM entity `entities::games::GameState`; `domain/round_memory.rs:8` imports `crate::ai`; `GameContext` carries a database `game_id`. The simulator depends on the entire `backend` crate (Actix, SeaORM) just to reach `domain` and `ai`.

**Why it matters:** the engine cannot be compiled, tested or reused on its own.

## Persistence

### F-04 — State is rebuilt from normalised rows on every action (High; performance)

- `run_mutation` loads full state before and after the mutation (`services/game_flow/mutation.rs:41,58`), and the mutation itself loads it a third time.
- `load_game_state` issues one query per trick for plays (`services/games.rs:200-201`); `require_game` is called repeatedly.
- Reviewer's estimate (not measured): **50–80 queries per card played**, before any AI moves. Cost grows with tricks already played in the round, so the 13-card rounds are worst.
- Two caches exist only to recover this cost: `RoundCache` and a history cache in `orchestration.rs:209-273`. `build_current_round_info` still has the per-trick query (`round_cache.rs:203`).

**Why it matters:** per-move latency, and a large amount of code (loaders, caches, cache invalidation) whose only job is to work around the storage model.

### F-05 — The schema has almost no integrity checks, and uses sentinels (Medium)

- The only CHECK constraint is on seed length (`packages/migration/src/m20250823_000001_init.rs:866`). Nothing constrains seats to 0–3, bids to the hand size, or trick numbers.
- `round_tricks.winner_seat` is NOT NULL and holds the sentinel 255 while a trick is in progress (`services/game_flow/player_actions.rs:332`) **[checked]**; four readers special-case it.
- Cards are stored as `format!("{:?}").to_uppercase()` strings in JSONB (`player_actions.rs:340`, `round_lifecycle.rs:91`), tying the stored format to Rust's Debug output.
- A corrupt stored hand silently deserialises to an empty hand (`repos/hands.rs:74-75`).
- Dead or vestigial schema: `games.current_round_id` is unused by any logic; the `Abandoned` state is never written; the `Scoring` state is transient and never persists; `starting_dealer_pos` is hard-coded to 0 (`round_lifecycle.rs:53`).

### F-06 — The adapter/repo/entity layering is mostly boilerplate (Medium)

- Together these layers are about 5.5k lines. Most repo functions are one-line pass-throughs with a struct that copies `i16` to `u8` (`repos/bids.rs:41-65` is typical).
- The abstraction leaks anyway: services call SeaORM entities directly (`services/games.rs:443-658`, `ai_coordinator.rs:120`).
- Errors are smuggled through as strings: `DbErr::Custom("OPTIMISTIC_LOCK:{json}")` at `adapters/games_sea/mod.rs:56-62`, re-parsed in `infra/db_errors.rs:63`; the HTTP 409 handler then recovers expected/actual versions by parsing the detail string (`error.rs:439`).
- `run_mutation` needs a `Pin<Box<dyn Future>>` closure for what is a before/after comparison.

### F-07 — Migrations have never been exercised as migrations (High for a live system)

The single init migration has been edited in place across 32 commits, and the agent rules forbid adding sequential migrations. It still carries `if_not_exists` guards. A schema change against a database with real data has therefore never been done; it would need a wipe or hand-applied SQL.

### F-08 — Lobby queries scale with the number of games (Low today; performance)

The game list runs one membership query per game (`services/games.rs:451-455`), and "longest waiting" reconstructs whose turn it is for each candidate game (`:676`). Every lobby client polls every 5 seconds through Next (`apps/frontend/components/LobbyClient.tsx:64`).

## AI

### F-09 — AI turns run inside the human's request and transaction (High; performance and UX)

- After a human acts, all following AI moves — plus scoring and the next deal — run synchronously in the same HTTP request and the same database transaction (`services/game_flow/player_actions.rs:36`, `orchestration.rs:198-305`).
- The loop cap is 2,000 iterations **[checked]**, sized so that an all-AI table can play an entire game in one transaction. That can happen when the last seat is filled by an AI (`services/ai.rs:113`) or when humans leave and are converted (`services/game_flow/seats.rs:794`).
- Other clients see only the end state: one WebSocket publish for the whole chain. Individual AI moves cannot be paced or animated; there is no "thinking delay" anywhere in the backend.
- The human's response time includes every AI move that follows.
- A long transaction holds a database connection and row locks throughout.

### F-10 — An AI failure fails the human's move (High)

- AI decisions are called with `?` (`services/game_flow/ai_coordinator.rs:278,285,292`) **[checked]**, so any AI error exits immediately and the whole transaction, including the human's own move, rolls back.
- There is no fallback to a random legal move and no panic containment. `ai/reckoner.rs:529` does `return state.hand[0]` when there are no legal plays **[checked]**, which panics on an empty hand and otherwise returns an illegal card.
- The "3 retries" loop (`ai_coordinator.rs:190-323`) is largely illusory: it only re-runs after a mutation failure, the AIs are deterministic so they would repeat the same move, and there are no savepoints, so a failed statement has already aborted the Postgres transaction.
- `AiError::Timeout` exists but nothing enforces a time budget and nothing uses `spawn_blocking`. Tolerable today because the heuristics take microseconds; it would block the async runtime if a search-based AI were added.

### F-11 — There is no evidence of which AI is strongest (Medium)

- `simulation-results/` holds a single game with Strategic in all four seats.
- The production default is Tactician; the simulator default is Strategic. Tactician's "calibration data" comments (`ai/tactician.rs:88,157`) cannot be reproduced.
- The simulator has fixed seats with no rotation; dealer is `(round_no-1)%4` (`packages/ai-simulator/src/simulator.rs:163`), so seats deal unequally over 26 rounds; it always uses full memory (`:439`), so partial memory is never evaluated.

### F-12 — AI code is duplicated, untested where it matters, and full of inline constants (Medium)

- About 7.5k lines in `apps/backend/src/ai/`; the reviewer estimates 2.5–3k lines of unique logic after removing duplication and in-file tests.
- All five AIs are hand-tuned heuristics. None uses search, sampling or Monte Carlo.
- Strategic and Reckoner carry near-identical copies of `detect_opponent_voids`, `win_certainty`, `accidental_win_risk`, `safe_to_run_suit_factor`, `stopper_strength`, `prefer_no_trump` and `adjust_for_history`. There are three separate hand evaluators.
- Coefficients are inline with comments such as "Reduced from 0.45" (`ai/strategic.rs:239-312, 1131-1175`).
- Test counts: Strategic 14, Reckoner 22, **Tactician (the production default) 0**, Heuristic 0.

### F-13 — AI memory loading is database-coupled and chatty (Medium; performance)

`ai/memory.rs:82-121` takes a SeaORM connection and issues N+1 queries on every AI decision; `build_current_round_info` re-queries every trick as well (`services/round_cache.rs:196-203`). The simulator rebuilds its own `CurrentRoundInfo` (`simulator.rs:342-403`) in parallel to the production builder, which is a drift risk. *Likely but not verified:* with `memory_recency` on, RNG draw counts shift between decisions, so recall of older cards can flicker (`memory.rs:177-235`).

### F-14 — AI configuration loose ends (Low)

`registry_version` is stored but never used for dispatch; the factory receives only the seed so `AiConfig.custom` is dead (`ai/mod.rs:107-110`); a fresh AI is built per decision so a fixed seed restarts the RNG each time; memory levels are assigned to Random and Heuristic, which ignore memory.

## Backend edge: API, auth, realtime

### F-15 — Authorisation is inconsistent between HTTP and WebSocket (Medium; security)

`GET /api/games/{id}/state` and `/players/{seat}/display_name` require only a logged-in user, not game membership (`routes/games.rs:355-360` **[checked]**, `503-507`), while WebSocket subscribe does require membership (`ws/game.rs:17`). Game ids are sequential integers. Any logged-in user can read any game's public state and seat user ids. Impact is low today because every game is public and hands are not exposed, but the policy was never decided in one place.

### F-16 — The WebSocket ticket is a reusable bearer token for the whole API (Medium; security)

- `get_ws_token` reads the token but never deletes it (`auth/session.rs:110`), so it is reusable for its 90-second life.
- The session middleware accepts `?token=` on every scope, including games and admin routes (`middleware/session_extract.rs:59-65`) **[checked]**. URLs end up in logs and histories.
- On the same origin the cookie takes precedence anyway, so the ticket is redundant.
- There is no Origin check on WebSocket upgrade; SameSite=Lax is the only defence against cross-site WebSocket hijacking.

### F-17 — Sessions never truly expire or revoke, and the two session layers drift (Medium)

- Backend: sliding 24-hour expiry with no absolute cap; removing someone from the allowlist or changing their role does not end their session; no "log out everywhere".
- Frontend: the NextAuth session lasts 14 days (`apps/frontend/auth.ts:43`) **[checked]** while the backend cookie is set once at login with a 24-hour `maxAge` (`lib/auth/backend-jwt-cookie.server.ts`) **[checked]**. The backend slides its expiry but the browser cookie does not, so users are in effect forced to sign in again every 24 hours.
- `signOutAction` (`apps/frontend/app/actions/auth-actions.ts`) calls only NextAuth's `signOut` **[checked]**; it neither deletes `backend_session` nor calls backend logout, so the backend token stays valid after sign-out.
- `clearBackendSessionClient` tries to clear an httpOnly cookie from JavaScript, which cannot work (`lib/auth/clear-session-client.ts:9`).

### F-18 — Rate limiting is mis-keyed (Medium)

- Limiters are constructed inside the Actix worker factory (`apps/backend/src/main.rs:91-101`), so limits are per worker and multiply by core count.
- The key is the client IP, and Next's server-side calls send no forwarded header, so all traffic that comes through Next shares one bucket. Login is capped at 5 per minute per worker for the whole user base.
- `/ws` has no limiter (`main.rs:168`).

### F-19 — Redis pub/sub is unjustified for a single instance (Medium)

- `apps/backend/src/ws/broker.rs` is 564 lines of reconnect, backoff and string-matched "transient error" handling in order to deliver events to the same process that published them.
- Because sessions also live in Redis, a Redis outage is a total auth outage.
- Redis runs with persistence off (`--save ""`), so a Redis restart logs everyone out.
- Multi-instance scaling is not actually available anyway: the snapshot cache, the connection registry and the rate limiters are all per-process.

### F-20 — Realtime delivery has gaps (Medium; performance)

- A snapshot rebuild is spawned per event per viewer, with no "skip if version ≤ last sent" guard, so out-of-order delivery is possible and correctness rests on the client's version check.
- No coalescing or backpressure.
- The snapshot cache is an unbounded map (`snapshot_cache.rs`); eviction removes only `version-1` (`routes/games.rs:1723`), so entries leak on multi-step AI runs and on deleted games. The "dedup" lock in `get_or_insert` does nothing because the value is built before the call.
- Membership is not re-checked after subscribe; `delete_game` publishes nothing to subscribers.
- The raw database-unavailable reason is sent to WebSocket clients (`ws/session.rs:316, 463`), contradicting the sanitisation done for HTTP.
- Per-request query fan-out: the `GameId` extractor runs an exists query, `CurrentUser` loads the user, `GameMembership` loads the user again plus the membership, and the snapshot build has per-seat user/profile lookups (`routes/games.rs:98, 118`) across two separate transactions (`:224, 249`).

### F-21 — Over-built infrastructure code (Medium)

- **Readiness:** about 525 lines of state machine (`readiness/manager.rs`) with Startup/Healthy/Recovering/Failed states and hysteresis, plus a monitor, a gate middleware and a reporter middleware. It forces hot-swappable `RwLock<Option<…>>` handles for the database, Redis and registry in `AppState` and a `require_db` call everywhere. The frontend mirrors it with its own status machinery (F-23).
- **Migration locking:** about 1,100 lines in `packages/db-infra` for the lock, counters, cancellation and timeouts.
- **Pool cache:** `db/shared_pool_cache.rs` uses moka, DashMap and xxhash to cache what is one pool.
- **Test plumbing in production paths:** a global `TxnPolicy::RollbackOnOk` and `SharedTxn::from_req` are threaded through extractors, WebSocket sessions and `with_txn(Some(&http_req), …)` (`db/txn.rs:43-135`).
- **Error module:** `error.rs` is about 810 non-test lines for 14 variants, with `Sentinel` fake error sources, parallel `DomainError` → `AppError` → `ErrorCode` layers with a long hand-written mapping, and a separate WebSocket error-code enum. `Internal`/`Db`/`Config` detail is returned to clients (`error.rs:215-216`).
- **Postgres TLS:** a private CA, build-time secrets, certificate-expiry logic, a 153-line entrypoint and a 671-line scenario test script (`scripts/test-ssl-scenarios.sh`), for a database reachable only on a private Docker network *(impression that this is disproportionate)*.

### F-22 — The route layer is large and repetitive, and the framework adds friction (Medium)

- `routes/games.rs` is 1,876 lines. The If-None-Match block is pasted three times; mutation handlers are near-identical (transaction → publish → 204 + ETag); snapshot assembly and publish orchestration live in the route file, and the `ws` module imports from `routes`.
- A post-commit `require_db` failure can turn a successful mutation into an error response (`:1758`).
- API style is inconsistent: RPC-style verbs, DELETE with a body, `ai/remove` as POST, GET and POST both accepted on `ws/token`, mixed 204 and JSON responses, no version prefix. `If-Match` is allowed by CORS but never read; the version travels in the body. Caddy still routes `/api/auth/refresh` and `/api/auth/check-allowlist`, which no longer exist.
- Framework friction *(impression)*: each Actix middleware is 70–120 lines of Transform/Service boilerplate; extractors hand-box futures; the actor model's `!Send` constraint forces workarounds (comment at `routes/games.rs:844`) and duplicated WebSocket error handling (`ws/session.rs:240-331` vs `407-479`). `actix` actors and `actix-web-actors` are the legacy WebSocket stack.

## Frontend

### F-23 — Next.js is a mandatory middle hop that buys little (High)

- Every browser-to-backend HTTP call is browser → Server Action → Rust (`apps/frontend/app/actions/game-room-actions.ts`, `lib/api.ts:44`). Every move pays an extra hop. Server Actions are dispatched one at a time per client (framework behaviour, not measured here), so a card play can queue behind the lobby poll or a longest-waiting refetch.
- Server rendering buys almost nothing: every page is behind auth, there is no search-engine surface beyond `/`, and the game room is entirely client-rendered. The real benefits are no flash of wrong theme/locale and the httpOnly cookie, both achievable without Next.
- Two health state machines exist only because of the hop: module-level mutable state in the Next process (`lib/server/backend-status.ts`) and a 329-line client provider with healthy/suspect/degraded states, bridged by a component that ships `process.pid` to the browser (`app/game/[gameId]/page.tsx:109`).
- It is also the cause of the dual-session problem in F-17.
- NextAuth is pinned to a beta (`5.0.0-beta.30`) and is used for what amounts to a single OAuth exchange.

### F-24 — Types are hand-duplicated across the wire with no runtime validation (Medium)

`lib/game-room/types.ts` and `lib/types.ts` mirror the Rust DTOs by hand. There is no schema validation; type guards check only the `type` field (`protocol/types.ts:115-125`). Drift is already visible: `your_turn` is handled via a cast but is missing from the `ServerMsg` type (`web-socket-provider.tsx:434`), and payloads mix snake_case with camelCase (`viewer.bidConstraints.zeroBidLocked`). On the Rust side, enum-to-string helpers are hand-written.

### F-25 — Client state management carries accidental complexity (Medium)

- The TanStack Query cache is used as a general-purpose store: `lw-cache.ts` (262 lines) hand-rolls in-flight, dirty and request-id flags plus pending-action latches inside query data; `useGameSync` infers "your turn" transitions from successive snapshots (`useGameSync.ts:183-195`).
- The same data is seeded twice (`hooks/queries/useGameRoomState.ts:26-42`); `hasMarkedReady` mirrors `seating[].is_ready`.
- Optimistic rollback unconditionally restores the previous state (`useGameRoomMutations.ts:182-189`), which could overwrite a newer WebSocket state that arrived mid-flight *(race not reproduced)*.
- Presentation events are reconstructed by diffing snapshots inside components: the trick-complete pause is a 120-line effect (`TrickArea.tsx:274-391`), lifted back up through a callback.
- `TrickArea` is mounted twice, in desktop and mobile wrappers that are only hidden with CSS (`game-room-view.tsx:871, 885`) **[checked]**, so its timers and callbacks run twice.

### F-26 — Component and accessibility issues (Low–Medium)

- `game-room-view.tsx` (991 lines) holds three screens; the leave button is copy-pasted three times (`:642, 786, 937`).
- Across non-test code: 89 `useMemo`/`useCallback`, 48 effects, 49 refs.
- Breakpoints are split between JavaScript media queries and Tailwind classes, with pixel-math layout; hover is done by direct DOM style mutation (`PlayerHand.tsx:612-623`).
- No `prefers-reduced-motion` handling anywhere; cards are focusable buttons but there is no arrow-key or shortcut play; `window.confirm` is used for leave.
- **Error messages are not localised in practice:** toasts show the backend's English `detail` (`lib/api/error-parsing.ts`, `useGameRoomActions.ts:90-91`). `errors.codes.*` is translated into 5 locales but used only for `UNAUTHORIZED`; the unused-key script whitelists that prefix, hiding the dead keys. The `guide` namespace is excluded from all three i18n scripts. A few strings are hard-coded English.
- **Tests are broad but coupled to implementation:** 67 `vi.mock` calls; Server Actions are globally mocked and mutation hooks are mocked inside "client" tests; MSW has only 2 handlers; no tests for the lobby, header, settings, Server Actions or `fetchWithAuth`; no browser tests.
- **Minor security:** the CSP includes `'unsafe-inline' 'unsafe-eval'` for scripts (`next.config.js:87-88`; the reviewer reports this applies in production, the code comment says eval is for dev — not independently confirmed); sign-out is reachable by GET; `'use server'` is used as a "server-only" marker (`lib/api.ts:1-3`), which registers `fetchWithAuth` as a callable Server Action.

## Process, infrastructure and docs

### F-27 — No CI; the pre-commit hook is the only gate and does not run tests (High)

`test:ci` exists in `package.json` but nothing invokes it; `scripts/guardrails.sh` says "CI runs the full version"; a CI pipeline is listed in the milestones as planned. With agents writing most of the code and commits going straight to main, this is the biggest process gap.

### F-28 — No backups and no reproducible deployment (High for a live system)

- Postgres lives in a single named Docker volume; there is no `pg_dump` or backup of any kind.
- Images are built on the production host and tagged `:latest`, so there is no artefact to roll back to.
- Migrations run implicitly at app start.
- The compose healthcheck uses `interval: 100ms, retries: 1`, and `depends_on` waits only for `service_started`.

### F-29 — Documentation has drifted badly (Medium)

- `AGENTS.md` sends agents to `docs/testing.md` and `agents/docs.md`; neither exists (the real files are `agent/testing.md` and `agent/docs.md`).
- `agent/backend/migrations.md` and `guardrails.sh` point at `apps/backend/migration`; the real path is `packages/migration`.
- The README says frontend tests are "pending" while 37 test files exist, and still documents the JWT login/refresh flow and `BACKEND_JWT_SECRET`.
- CONTRIBUTING cites scripts, files and variables that do not exist.
- `docs/project-milestones.md` marks an Expo mobile app complete; it never existed.
- `agent/frontend/index.md` tells agents to use shared TypeScript packages in `packages/`, which contains only Rust.
- `docs/game-state-unification-plan.md` is a 387-line plan, which the repo's own doc rules forbid.

**Why it matters:** agents follow docs. Wrong docs produce wrong work, and prose rules were not enough to keep them accurate.

### F-30 — Tooling friction (Low–Medium)

- `package.json` is the task runner and has been changed 56 times; its dev scripts are long shell one-liners with pid files, `lsof` checks and symlinking.
- No `rust-toolchain.toml`, `.nvmrc` or `engines`; formatting needs nightly rustfmt.
- Manual env sourcing in every shell and a database URL assembled from about 10 parts add friction for people and agents.
- About 1,400 lines of untested bash in total.

### F-31 — Dependency hygiene (Low)

- Overlapping crates: dashmap + moka + parking_lot + once_cell; blake3 + xxhash; ulid + uuid; regex + lazy-regex; futures + futures-util.
- Apparently unused in `apps/backend` (by grep): `fs4`, `tokio-util`, `num_cpus`, `tempfile`, `tracing-timing`.
- The frontend Dockerfile uses `node:20` (end-of-life since April 2026); the backend runtime image is a full `rust:…-slim` image where a plain Debian slim would do.
- Lockfiles were last touched in March 2026.
- `ctor` appears in 79 files.

### F-32 — Minor hygiene (Low)

Stray files on disk (`.swp`, `.__cursor_dummy__.ipynb`, `__pycache__`); a boilerplate-heavy `.gitignore`; `docker/postgres-tls/ca.crt` is in git history despite docs saying never to commit it (it is a public certificate, so low risk). No real secrets are tracked.

---

# Part 4 — Recommendations for the rewrite

Each recommendation is a proposal to accept, reject or amend. They are grouped by area and are largely independent, except where a dependency is noted.

## Engine

### R-01 — One pure engine crate with a single reducer

**Proposal:** put all game rules in a crate with no database, web or async dependencies. Its core is one function, `apply(state, seat, action) -> Result<(State, Vec<Event>), RuleError>`, and everything derived comes from the same state: `to_act()`, `legal_actions(seat)`, `view_for(seat)`, scores. The zero-bid history lives in the state so that no rule lives in a service. The server, the AIs, the simulator and snapshot building all call these and nothing else.

**Addresses:** F-01, F-03.
**Reasoning:** the root cause of most backend complexity in v2 is that no single component owns "what is true about this game". A reducer makes the rules testable in isolation, makes the simulator trivial, and removes the class of bug in F-01.
**Trade-offs:** needs discipline to keep convenience logic out of services; the frontend should take legal actions from the server rather than recomputing them.
**Decision:** Open

### R-02 — Model phases as an enum that carries its own data

**Proposal:** `Lobby | Bidding{…} | TrumpSelect{…} | Playing{…} | Finished{…}`, with newtypes for `Seat` and player ids and no `Option` fields for things a phase always has. Scoring and dealing are internal transitions, not persisted phases. One `Card` type and one phase type across the codebase.

**Addresses:** F-02.
**Reasoning:** makes illegal states unrepresentable, so the runtime `require_*` checks and silent no-ops disappear.
**Trade-offs:** slightly more verbose pattern matching.
**Decision:** Open

### R-03 — Port the property tests and rules doc as the engine's specification

**Proposal:** carry `docs/game-rules.md` over and port the proptest suite to the new engine's API first, before building anything on top.

**Addresses:** preserves K-01, K-02.
**Reasoning:** the rules are the one part of v2 known to be correct; the tests are the cheapest way to prove the new engine matches.
**Decision:** Open

### R-04 — Keep seed-derived deterministic dealing

**Proposal:** keep the per-game seed and per-round derived seed, so hands never need to be stored and any game can be replayed.

**Addresses:** preserves K-03; supports R-05.
**Decision:** Open

## Persistence

### R-05 — Store each game as a versioned snapshot plus an append-only action log

**Proposal:** one row per game holding the engine state as JSONB and a version number, updated with `UPDATE … WHERE version = $n`; plus an append-only table of actions (seat, action, resulting version, timestamp). Relational tables only for what needs querying across games: users, memberships/seating, lobby listing, and later stats.

**Addresses:** F-04, F-05, F-06, F-08 (partly), F-13.
**Reasoning:** one read and one or two writes per action in place of dozens of queries. The log gives history, replay, AI memory and future stats without extra tables. It removes most of the adapter/repo layers, both caches, the sentinel values and the per-trick queries.
**Trade-offs:** the stored state format needs versioning so old games can still be read after engine changes; ad-hoc SQL over in-game details becomes harder (the action log mitigates this); it is a bigger departure from v2 than any other recommendation. The alternative is to keep normalised tables and fix the query count, which preserves SQL visibility but keeps most of the mapping code.
**Decision:** Open

### R-06 — Real incremental migrations from the first commit

**Proposal:** numbered, append-only migrations (for example sqlx's migrator or refinery), never edited after they ship; run as an explicit deployment step with the owner role. Shrink the lock machinery to a single advisory lock.

**Addresses:** F-07, F-21 (migration locking).
**Reasoning:** once real users have data, schema changes must be migrations. Practising from the start means the first production change is not the first test.
**Trade-offs:** slightly more ceremony during early development when the schema is churning.
**Decision:** Open

### R-07 — Use CHECK constraints, real nullability and a canonical card encoding for anything that stays relational

**Addresses:** F-05.
**Decision:** Open

### R-08 — A thin store module instead of adapter + repo + entity layers; typed errors end to end

**Proposal:** one module per aggregate that talks to the database directly and returns domain types and typed errors (for example a `Conflict{expected, actual}` variant). No string-encoded errors. Whether to keep SeaORM or use sqlx directly is an open sub-question; with R-05 the query surface is small enough that plain sqlx is attractive.

**Addresses:** F-06.
**Decision:** Open

## AI

### R-09 — Run each AI move as its own transaction, outside the human's request

**Proposal:** commit the human's move and respond. Then a per-game driver (a task or actor) plays one AI move per transaction and broadcasts after each, with a configurable server-side "thinking delay". Use `spawn_blocking` and a deadline if a search-based AI is ever added.

**Addresses:** F-09, F-10 (partly).
**Reasoning:** makes human responses fast, lets every client see each AI move as it happens, allows pacing and animation, and removes the long transaction. The version check already makes concurrent moves safe.
**Trade-offs:** needs a driver that survives restarts (on startup, find games waiting on an AI and resume them); tests of AI flows become asynchronous.
**Decision:** Open

### R-10 — The engine validates every AI output and substitutes a legal fallback

**Proposal:** treat the AI as untrusted. On error, illegal move, panic or timeout: log it and play a legal fallback move. An AI fault must never fail a user's request or stall a game.

**Addresses:** F-10.
**Decision:** Open

### R-11 — Port one heuristic AI, chosen by tournament, with a shared toolkit

**Proposal:** before porting, run seat-rotated, seeded, multi-thousand-game matches (including partial-memory settings) to find the strongest of Strategic, Reckoner and Tactician. Port that one. Extract shared helpers (void tracking, cards outstanding, win certainty) and put the weights in a named parameter struct. Keep Random as a baseline; drop Heuristic.

**Addresses:** F-11, F-12, F-14.
**Reasoning:** three overlapping players cost three times the maintenance with no evidence that any is better. Difficulty levels can come from the memory level (K-09) rather than from separate implementations.
**Trade-offs:** if distinct AI "personalities" are a wanted feature, one implementation with different parameter sets may serve; that is a product question.
**Decision:** Open

### R-12 — Make AI memory a pure function over in-memory tricks; one shared view builder

**Proposal:** memory degradation takes the engine's trick history and a seed and returns the degraded view, with no database access. The server and the simulator use the same `view_for(seat)` from R-01.

**Addresses:** F-13.
**Decision:** Open

### R-13 — Consider a determinised Monte Carlo AI for card play (optional, later)

**Proposal:** sample plausible opponent hands consistent with what has been seen, play them out with the fast engine, and pick the best average. Bidding could stay heuristic.

**Addresses:** F-12 (would replace most of the play heuristics).
**Reasoning:** the engine is fast enough, and this approach is usually stronger and far less code than hand-tuned play heuristics.
**Trade-offs:** needs a time budget and off-thread execution; strength must be tunable downward so it stays fun; this is new work, not a port. Not required for the rewrite.
**Decision:** Open

## Backend edge

### R-14 — Use axum + tokio; one task per socket; in-process broadcast per game

**Proposal:** replace Actix and its actor-based WebSockets with axum and tower. Each socket is a tokio task; each live game has a `tokio::sync::watch` or `broadcast` channel carrying the latest version (a `watch` channel gives "latest version wins" coalescing for free).

**Addresses:** F-19, F-20, F-22.
**Reasoning:** less boilerplate for middleware and extractors, a simpler WebSocket model, and the ecosystem most new Rust web code targets.
**Trade-offs:** v2 is built on Actix, so this is a framework change. Actix Web itself is fine — the legacy part is the actor WebSocket stack — so "stay on Actix Web but drop the actors" is a viable alternative.
**Decision:** Open

### R-15 — Drop Redis

**Proposal:** in-process fan-out (R-14) replaces pub/sub; sessions move to Postgres.

**Addresses:** F-19.
**Reasoning:** one fewer service to run, secure and keep alive, and a Redis restart no longer logs everyone out. A single Rust process can serve far more concurrent card games than this project needs.
**Trade-offs:** gives up the (currently unrealised) option of running multiple backend instances. If that is ever needed, Postgres LISTEN/NOTIFY or Redis can be added then.
**Decision:** Open

### R-16 — Do not design for horizontal scaling; keep live games in memory behind a per-game task

**Proposal:** treat the backend as a single process. Optionally hold each active game's state in memory behind its per-game task (which also serialises actions and drives AI turns, R-09), with Postgres as the durable copy written on every action.

**Addresses:** F-04, F-20; supports R-09.
**Reasoning:** v2 pays the complexity cost of multi-instance design (Redis, readiness machinery) without being able to scale out anyway.
**Trade-offs:** in-memory game state is an optimisation on top of R-05, not a requirement; it can be left out at first.
**Decision:** Open

### R-17 — Sessions: opaque, in Postgres, with absolute expiry and revocation

**Proposal:** keep opaque tokens in an httpOnly cookie; add an absolute lifetime alongside the sliding one; revoke on allowlist removal, role change and sign-out; support "sign out everywhere".

**Addresses:** F-17.
**Decision:** Open

### R-18 — One `GameAccess` check shared by HTTP and WebSocket

**Proposal:** a single extractor/function that loads game and membership in one query and yields `Player{seat} | Spectator | Host | None`, used everywhere. Decide the visibility and spectating policy once (who may see a game they are not in).

**Addresses:** F-15, F-20 (query fan-out).
**Decision:** Open

### R-19 — WebSocket auth by cookie plus Origin check; never accept tokens in query strings on the API

**Proposal:** on a same-site deployment the session cookie authenticates the upgrade; check the Origin header. If a ticket is ever needed, make it single-use and valid only on `/ws`.

**Addresses:** F-16.
**Decision:** Open

### R-20 — Rate limiting at Caddy, or keyed by session in one shared store

**Addresses:** F-18.
**Decision:** Open

### R-21 — Keep versioned full snapshots; add server-side ordering

**Proposal:** keep the `{game, viewer, version}` snapshot shape. The server tracks the last version sent to each socket and never sends an older one; the client states its last-seen version on subscribe.

**Addresses:** F-20; preserves K-05.
**Decision:** Open

### R-22 — Have the server emit events alongside snapshots

**Proposal:** the reducer already returns events (R-01). Send them (for example `trick_completed`, `round_scored`, `your_turn`) with each snapshot so the UI can animate from facts and stops diffing snapshots.

**Addresses:** F-25.
**Trade-offs:** events are for presentation only; the snapshot stays the source of truth so a missed event is harmless.
**Decision:** Open

### R-23 — Send game commands over one consistent channel with one concurrency mechanism

**Proposal:** pick either the WebSocket or direct REST for bid/trump/play/ready, with the expected version included, and return the new version (or an error with `{code, params}`). One generic "apply command" path on the server. Pick either `If-Match` or a body version, not both.

**Addresses:** F-22, F-23.
**Trade-offs:** commands over the WebSocket give the lowest latency and one connection to reason about, but REST is easier to test and debug. Either is fine; the point is to choose one.
**Decision:** Open

### R-24 — Generate TypeScript types from the Rust types

**Proposal:** use ts-rs, specta or an OpenAPI generator so wire types and error codes are defined once in Rust; validate at the boundary on the client (zod or valibot); one casing convention.

**Addresses:** F-24.
**Decision:** Open

### R-25 — A small error type; never serialise internal detail

**Proposal:** one error enum of about six variants with `thiserror`, the existing error-code enum and problem+json bodies, a typed conflict variant, and internal detail logged but never returned.

**Addresses:** F-21 (error module); preserves K-14.
**Decision:** Open

### R-26 — Replace the readiness state machine with fail-fast startup and a trivial `/readyz`

**Proposal:** exit on startup if the database is unreachable or migrations are missing; `/livez` returns 200; `/readyz` runs `SELECT 1`; let Docker restart the container; rely on the connection pool's own retry.

**Addresses:** F-21 (readiness).
**Decision:** Open

### R-27 — Keep test-only plumbing out of production code paths

**Proposal:** keep rollback-transaction test isolation (K-11) but inject it at the store/pool boundary in test builds, not through request extensions and a global policy in production code.

**Addresses:** F-21 (test plumbing).
**Decision:** Open

## Frontend

### R-28 — A single-page app served same-site with the backend; the backend owns Google OAuth

**Proposal:** Vite + React + TanStack Router/Query, served as static files behind the same origin as the API. The backend performs the Google OAuth flow and sets its own httpOnly session cookie. The browser calls REST and the WebSocket directly.

**Addresses:** F-23, F-17.
**Reasoning:** removes NextAuth, all Server Actions, `/api/ws-token`, both health state machines, the stale-session routes and the dual-session drift — roughly 2.5–3k lines *(impression)* — and removes a hop from every move. It also removes a Node server from production.
**Trade-offs:** loses server-rendered theme and locale without a flash (a small inline script reading a cookie or localStorage covers this); loses server-side rendering of the landing page (minor; it can be static); the Next.js setup is already familiar. **Alternative if Next.js is kept:** let the browser call the backend directly for everything, and use Next only for the page shell.
**Decision:** Open

### R-29 — One small game store; TanStack Query only for lobby, history and settings

**Proposal:** hold game state in a plain `GameConnection` class or a small store (Zustand or a reducer) with one rule: apply a snapshot if its version is greater. Optimistic actions are a separate "pending action" field cleared on the next snapshot or error, not rewrites of cached server state.

**Addresses:** F-25.
**Decision:** Open

### R-30 — Split the game room into Setup, Table and GameOver; one responsive tree

**Proposal:** separate components or routes for the three screens; one component tree laid out with CSS (container queries) so nothing is mounted twice; add `prefers-reduced-motion` support and keyboard play.

**Addresses:** F-26.
**Decision:** Open

### R-31 — Localise errors by code on the client

**Proposal:** errors arrive as `{code, params}`; the client maps every code to a translated message, with the mapping exhaustively type-checked against the generated code enum (R-24). Keep the i18n parity scripts, cover every namespace, and remove the whitelist that hides dead keys.

**Addresses:** F-26.
**Decision:** Open

### R-32 — Test the frontend against a fake server, plus a few browser tests

**Proposal:** replace hook-level mocks with a fake WebSocket/HTTP server driving real components; add a handful of Playwright flows (stubbed login → create game → play a trick with AIs).

**Addresses:** F-26.
**Decision:** Open

### R-33 — Port the proven frontend pieces

**Proposal:** carry over the WebSocket lifecycle logic (as a plain class), the layout engine, game-stats, CSS cards, the theme tokens and the translations.

**Addresses:** preserves K-16.
**Decision:** Open

## Process and operations

### R-34 — CI from the first commit, and pull requests even when solo

**Proposal:** GitHub Actions running format, clippy, tests against a Postgres service, frontend tests and type-check, the guardrail script, and a check that paths mentioned in agent docs exist. Protect `main`; land agent work through pull requests. One Playwright smoke test that plays a full game against AIs.

**Addresses:** F-27, F-29.
**Decision:** Open

### R-35 — Reproducible deployment and backups

**Proposal:** CI builds images tagged with the commit SHA and pushes them to a registry; the host only pulls. Migrations are an explicit step. A nightly `pg_dump` to off-host storage, with one tested restore. Tag each deploy in git; one version number for the project.

**Addresses:** F-28.
**Decision:** Open

### R-36 — Drop private-CA TLS to Postgres unless the database leaves the Docker network

**Addresses:** F-21 (Postgres TLS).
**Trade-offs:** if defence in depth on the host matters, or the database may later move off-host, keep TLS but use a much simpler setup; a managed Postgres is another option.
**Decision:** Open

### R-37 — A real task runner, pinned toolchains, a dotenv loader and a single `DATABASE_URL`

**Proposal:** `just` or `mise` in place of shell in `package.json`; foreground dev processes under a process manager in place of pid files; `rust-toolchain.toml` and `.nvmrc`; `dotenvy` or direnv; one `DATABASE_URL` per role.

**Addresses:** F-30.
**Decision:** Open

### R-38 — Dependency policy

**Proposal:** one crate per concern; no beta libraries in the auth path; `cargo-machete` and `cargo-deny` in CI; Renovate or Dependabot.

**Addresses:** F-31.
**Decision:** Open

### R-39 — Docs for agents: short, canonical, and checked

**Proposal:** keep the `AGENTS.md` + small topic files pattern; verify referenced paths in CI; no milestone or plan documents in the repo (use the issue tracker); one README; generate the env-variable reference from the config struct; wherever a rule can be a lint or guardrail, make it one.

**Addresses:** F-29; preserves K-12, K-17.
**Decision:** Open

### R-40 — Light observability

**Proposal:** JSON logs with a request id (tower-http), an external uptime ping, and error reporting (Sentry or equivalent). Add metrics only if they will be looked at.

**Addresses:** gaps noted in 1.9; preserves K-18.
**Decision:** Open

---

# Part 5 — Appendix

## A. v2 HTTP endpoints (unversioned)

- `POST /api/auth/login`, `POST /api/auth/logout`
- `GET /api/user/me`, `GET /api/user/options` (plus update)
- `GET|POST /api/ws/token`, `GET /ws`
- `GET /api/livez`, `GET /api/readyz`, `GET /api/internal/readyz` (blocked at Caddy)
- `GET /api/admin/users/search`, `POST /api/admin/users/{id}/grant-admin`, `POST /api/admin/users/{id}/revoke-admin`
- `POST /api/games`
- `GET /api/games/joinable`, `/overview`, `/in-progress`, `/waiting-longest`, `/ai/registry`
- `POST /api/games/{id}/join`, `/spectate`, `/rejoin`, `/ready`, `/bid`, `/trump`, `/play`, `/ai/add`, `/ai/update`, `/ai/remove`
- `DELETE /api/games/{id}/leave` (with body), `DELETE /api/games/{id}`
- `GET /api/games/{id}/state`, `/history`, `/players/{seat}/display_name`

## B. v2 WebSocket protocol

- Client → server: `hello{protocol}`, `subscribe{topic}`, `unsubscribe{topic}`
- Server → client: `hello_ack`, `ack`, `game_state{game, viewer{seat, hand, bid_constraints}, version}`, `your_turn`, `long_wait_invalidated`, `error`
- Heartbeat: ping every 20s, timeout 40s

## C. v2 database tables

`games`, `game_players`, `game_rounds`, `round_hands`, `round_bids`, `round_tricks`, `trick_plays`, `round_scores`, plus users, user auth identities, user options, AI profiles, AI overrides, and an admin audit log. Postgres enums are used for game state, suit and trump.

## D. v2 middleware order

CORS → structured logger → trace span → request trace (UUID, `x-trace-id`); then per scope: security headers, readiness gate, database readiness reporter, rate limit, session extract.

## E. Items verified directly against the source

No CI configuration exists; the trick-leader off-by-one (F-01); the 2,000-iteration AI loop (F-09); AI decisions propagated with `?` and Reckoner's `hand[0]` fallback (F-10); the 255 winner sentinel (F-05); every game created Public (1.4); `GET state` without a membership check (F-15); the query-string token accepted by the session middleware (F-16); NextAuth 14-day vs backend-cookie 24-hour lifetimes and the sign-out action (F-17); `TrickArea` rendered in two wrappers (F-25); no Rust reference to `BACKEND_JWT_SECRET` (1.6).

Everything else rests on the five reviewers' reading of the code.
