# Nommie rewrite — decisions

The design decisions for rewriting Nommie in Go, grouped by area. Each decision states what to do and why.

- **This document is the authority on what to build.** Keep it true: a change that contradicts a decision updates the decision in the same change.
- `open-items.md` lists what is still undecided.
- `v2-reference/` describes the Rust version, `nommie-v2`, kept in a separate repository checked out beside this one. It is background, not instruction; where it differs from a decision, the decision wins.
- This document and `v2-reference/` are temporary. Once the rewrite has fully superseded v2, sort this document's content, then delete both:
  - a choice that is costly to reverse, and whose reason the code cannot show, goes to a record in `docs/adr/`, with that reason and the alternatives rejected;
  - how the system behaves goes to the topic documents under `docs/`;
  - the build order, status notes and comparisons with v2 are deleted.
- Until then, do not renumber decisions, and move one out only as a task agreed for that purpose, which moves the citations with it: other documents cite them by number.

**Contents**

- **Scope:** D-01 to D-02
- **Architecture:** D-03 to D-09
- **Accounts and sign-in:** D-10 to D-11
- **Game engine:** D-12 to D-14
- **Storage and transactions:** D-15 to D-17
- **API and connections:** D-18 to D-21
- **Game lifecycle and the lobby:** D-22 to D-29
- **AI players:** D-30 to D-32
- **Frontend:** D-33 to D-37
- **Testing:** D-38 to D-42
- **Process and operations:** D-43 to D-51

---

## Goals and constraints

- **Write the backend in Go**, to a high standard: idiomatic code that makes good use of the language. Improving Go skill is itself a goal of the project.
- **Use one backend language.** Port everything, including the AI players and the simulator.
- **Port by understanding, not by translating.** Read v2, understand it, then implement the good parts again from scratch. This applies everywhere and especially to error handling, which v2 implemented several times in conflicting ways.
- **Rewrite the frontend from scratch if that is cleaner**, but preserve its design and its responsiveness (good behaviour on low-resolution screens and during resizing). That work must not be lost.
- **Support Postgres only.** No other database and no in-memory database. Remove every trace of v2's multi-database handling.
- **Preserve these v2 capabilities:** request tracing with an identifier shown to a user who hits an error; UI responsiveness; internationalisation.
- **Do not migrate v2 data.** The rewrite starts with an empty database. v2 is removed entirely once the rewrite is live: nothing of it keeps running and nothing is brought across.
- **Prefer simulated clocks in tests**, for speed and repeatability. Do not use short real timeouts to make tests fast.
- **Treat scalability as a learning goal.** Expected use is friends and family for an extended period, but the system must be designed so that it can scale out.
- **Treat automatic deployment and updates without downtime as learning goals too.** Both are more than a game for friends and family needs. They are built for the understanding they give, in stages, once the first version is live (D-47, D-51).
- Everything remains open to discussion, including the capabilities listed above.

---

## Scope

### D-01 — Feature scope for the first version

**Keep as in v2**

- Lobby: create a game with a name, list joinable games, list the user's own games; join, leave, rejoin; ready-up, after which the host starts the game (D-22); the host can delete a game.
- Spectating. Any signed-in user may watch any game, since all games are public (D-02).
- The host adds and removes AI seats. A human who leaves mid-game is replaced by an AI and may rejoin.
- The full 26-round game with the current rules; score table and round history; last-trick display.
- Settings: theme (standard, high roller and oldtime, all offered), colour scheme, language, card-play confirmation, trick display pause.
- Five languages. The guide page.
- Admin page: search users, grant and revoke admin, audit log.
- Rate limiting and redaction of personal data from logs, with simpler implementations.
- The AI simulator, as a developer tool for choosing and tuning the AI players.

**Reduce**

- **AI players: one strong player first, then up to three personalities**, down from five. A personality is kept only if it plays differently and comparably well; none is weakened to make it different (D-30). Improve them further later, using the simulator.
- **AI difficulty: three fixed levels per AI seat** — strong, medium and weak — chosen independently of personality. Strong is the default and gives the AI perfect memory of the cards played; medium and weak degrade its memory. A host who changes nothing gets the personality at its best.
- **AI configuration:** drop the free-form per-game configuration overrides and the 0–100 memory level. Personality and difficulty are the only choices.
- **The AI package owns what a personality and a difficulty mean, and which exist.** The engine stores both for a seat as labels it never interprets; the server checks a host's choice against the AI package before it reaches the engine. A stored game may carry a label that has since been renamed or dropped, so the AI package must have a rule for a label it does not recognise.
- **Backend-status banner:** replace the healthy / suspect / degraded machinery with a simple "reconnecting…" indicator driven by the stream.

**Add**

- **Admins may delete any game** (D-24).
- **Close games that have only AI players.** When the last human explicitly leaves a game, end it. Closing the browser is not leaving. Full all-AI games remain possible in the engine and simulator, which have no server or database; server-level tests use a scripted player in a human seat.

**Play patterns to support**

Games are often played in one sitting of 30–60 minutes, and sometimes paused and resumed later. Support both: a game in progress with human players never expires because of inactivity.

**Defer**

- Stats and leaderboards (the bids and plays tables retain the data).
- "It's your turn" notifications by email or push.
- Installing to a phone home screen.
- Private games (D-02).

**Not planned:** in-game chat, sound.

**Clean-up of unstarted games:** a game not yet started is deleted when its last human leaves (D-24). Otherwise, do not remove idle unstarted games automatically. The host or an admin deletes them by hand. Add automatic removal later only if it proves necessary.

**Still open** (`open-items.md`): which three AI personalities, and how each is described to players (O-30); and the memory settings behind the medium and weak levels, which are set by measurement (D-31, O-33).

### D-02 — Private games: out of scope for now

Leave private games out of the first version. They may be added in a later update. All games are visible to every signed-in user, as in v2.

Who may view a game is decided in D-25; revisit it when private games are added.

---

## Architecture

### D-03 — Backend language: Go

Write the entire backend in Go, including the game engine, AI players and simulator.

**Consequence:** Go has no sum types, so making illegal states unrepresentable is harder than in Rust. Compensate with a small engine package with unexported fields, sealed interfaces for phases and actions, an exhaustiveness lint, and property tests.

### D-04 — Go stack

- HTTP: use the standard library `net/http`. No web framework.
- Logging: use the standard library `log/slog`. Attach a request id to every line and return it to the user on errors.
- Tests: use the standard `testing` package, `rapid` for property tests, and `testing/synctest` for simulated time.
- Lint: use `golangci-lint`, including an exhaustiveness check.
- Google sign-in: use the standard `oauth2` and `go-oidc` packages.

### D-05 — No Next.js; a static single-page app

- Build the frontend with React, TypeScript and Vite, rewritten from scratch.
- Serve it as static files. The page loads as an empty shell and fetches its data from the backend. Run no Node server in production.
- Have the browser call the backend directly for everything.
- Treat the v2 frontend as a reference, not a source. **Carry over none of its code, nor its translation files**: the code grew organically and is to be reimplemented cleanly (D-33), and the wording will change with the new interface. **Its look is kept:** the colour values of its themes, the felt of the table and the look of its cards are brought across, reimplemented as this frontend's tokens and styles. Decided on 2026-12-08, correcting an earlier rule that the colours too were left behind. Where a value of the light scheme fails contrast, it is darkened just enough to pass, and a test checks the pairs: a button's text is dark on the light orange accent, and the focus ring and muted text are darker than v2's (decided on 2026-12-09).
- Use `use-intl` for internationalisation. Write the message files for the five locales afresh.
- Tooling: `pnpm` for packages; ESLint with the type-checked rules of `typescript-eslint` for lint; Prettier for formatting; Vitest with Testing Library for tests.
- Keep TypeScript on the newest version `typescript-eslint` supports. That is 6.0 at present: `typescript-eslint` does not yet support TypeScript 7.

### D-06 — Caddy as the single front door

Use Caddy to terminate HTTPS, serve the static frontend files and forward `/api` to Go. Do **not** serve static files from Go. The choice of proxy may be revisited if a reason appears.

**Why Caddy serves the files:** each frontend build gives its files new names. During a rolling restart an old backend would not have the files the new page asks for. Caddy serves them from one place that holds the current build and the builds before it (D-47), so a page finds its files whichever backend answers its calls. The page also still loads while no backend is up, so the app can show "reconnecting". Compression, caching headers and the fallback to the app page are Caddy configuration, not Go code.

**A custom Caddy image, with two plugins**

- Production runs on a home connection with a changing address, and certificates come from Let's Encrypt by the Cloudflare DNS challenge. Keep v2's custom image with the Cloudflare DNS plugin.
- Add the dynamic DNS plugin (`caddy-dynamicdns`) to the same image, so Caddy also keeps the DNS record pointed at the current address. This replaces the separate updater process on the host. The record is DNS-only, not proxied.
- Retire the old updater only after the plugin has been seen to update the record. If the plugin proves unreliable, keep the updater.
- The image carries no frontend files. Caddy serves them from a volume that a deploy fills (D-47), so a frontend change does not replace Caddy.
- Development needs neither plugin.

### D-07 — Protobuf with Connect

- Define the client–backend API in protobuf.
- Use Connect as the RPC layer (`connect-go` on the server, `connect-es` in the browser, major version 2 of each), not gRPC-Web. Use the Buf tooling for linting, generation and breaking-change checks.
- Use the binary encoding in production. Development builds may use the JSON encoding for readability. The server accepts both.
- Define error codes, message parameters for translation, and the trace id in protobuf, and carry them in Connect's error details.

**Why Connect over gRPC-Web:** no translating proxy is needed; handlers are plain `net/http`; calls can be debugged with ordinary HTTP tools; the same server still answers gRPC and gRPC-Web clients, so the choice is cheap to reverse.

**Condition, now met:** an early spike had to prove long-lived server streams from the browser through Caddy: stream, heartbeat, forced network drop, resume, and no proxy buffering. It did, in Chromium against Caddy 2.11, with HTTP/1.1 between Caddy and Go. The code is on the unmerged branch `spike-streaming`.

**What the spike found**

- **Caddy does not buffer the stream.** Its default reverse-proxy settings pass each message on within a few milliseconds, over HTTP/2 and over HTTP/1.1. No flush setting is needed.
- **Two streams and unary calls share one tab** without trouble, over HTTP/2 and over HTTP/1.1, in both the binary and the JSON encoding.
- **A stream with a heartbeat every 30 seconds stayed open** for the 150 seconds watched, with no reconnect.
- **Not tested:** a browser other than Chromium, and a real mobile network. The second can only be tested once something is deployed (D-47).

### D-08 — Server push by streaming RPC; no WebSockets

- Make actions (bid, pick trump, play, ready, and so on) ordinary unary calls, one call for each action.
- An action's response carries the game's new version and nothing of its state. The stream delivers every change, the caller's own included, so a response that carried state would give the page two sources to put in order. The version tells the page which update confirms its pending move (D-19). A unary call that returns the state exists for reads outside a stream.
- Deliver updates on two server-streaming calls per tab:
  - `WatchGame(game_id, last_version)` — game snapshots and heartbeats, and a message for a game that was deleted (D-24). It carries no events (D-18).
  - `WatchUser(last_token)` — the user's account, with their settings, sent first and again on any change, and their waiting-games list (D-29). Keep it open on every page, not only in a game.
- Accept two streams per tab. Merge them into one only if problems appear.
- Require HTTP/2 between browser and Caddy (the default). A user forced down to HTTP/1.1 still gets a working app, limited to about six connections per site.
- **Fallback:** the spike passed (D-07), so this is not planned. If a real network later defeats the streams, carry the same protobuf messages over a WebSocket; only the transport layer changes.

### D-09 — Designed for horizontal scaling from the start

Follow the rules that are expensive to retrofit from day one. Add extra components only when needed.

**Rules:**

1. Backend processes hold no authoritative state. Everything that matters is in Postgres; any instance can serve any request.
2. Settle concurrency in the database (the lock on the game's row, D-17), never with an in-process lock or a per-game goroutine.
3. Keep sessions in shared storage (Postgres).
4. Notifications cross instances and carry no data, only "game G changed", with the users whose waiting-games list the change may have altered (D-29) and whether it may have altered the lobby's lists (D-28). The instance holding the stream reads current state from Postgres. Correctness must never depend on a notification arriving.
   - A notification names the game and not its version: the reader must read the game anyway, and a version would only invite deciding from the notification.
   - Every notification goes through Postgres, to the instance that made it as to the others, so one instance already exercises the path that two depend on.
   - Which streams watch which game is held in memory by the instance holding them, and nowhere else.
5. Background work, including AI turns, must be safe with several instances. Each attempt takes the game's lock and acts on the state it then loads, which makes duplicate attempts harmless (D-32).
6. No sticky routing.
7. Rate limits and caches are either shared or purely an optimisation. A per-instance cache keyed by game and version is safe.

**Components:**

- Put the notifier behind a small Go interface. Implement it first with Postgres `LISTEN/NOTIFY`, so the system is multi-instance with no extra infrastructure. Redis or NATS can be added later as another implementation.
- Do not run Redis at the start.

**Keeping it honest:**

- **Build to the rules above from the first line of code, and run one backend instance until rolling updates are built** (step 11 of D-51). The first version goes live with a single backend.
- **The number of backend instances is one setting, honoured in every environment:** development, tests and production. It is one everywhere except in the tests below, until step 11.
- While there is one instance, a deploy causes a brief reconnect for anyone playing, which the liveness rules make harmless (D-19). From step 11 a deploy replaces the backend without interrupting games (D-47).
- **Two tests set the count to two.** Both are built long before production has a second instance and run only in the test environment.
  - With the streams (step 6 of D-51): two instances share one database, and a move made through one arrives on a stream held by the other. It is a Go test and needs no browser.
  - With the game room (step 7): the complete game in a real browser (D-41), with a player on each instance. It waits for step 7 because until then no page exists for a browser to play. It runs against the staging stack (D-44), where Caddy spreads calls across the two; the Vite dev server sends to one backend only. How it runs there, in CI included, is settled when it is built.
  - Until step 11 they are the only checks that the rules above still hold; a rule broken unnoticed would otherwise surface only then, in code finished long before.

**Rejected alternative:** holding live games in memory in a single backend process. It is simpler, but it rules out a second instance and makes every restart interrupt play.

---

## Accounts and sign-in

### D-10 — Authentication: the backend runs Google sign-in; cookie session

- Run the whole Google sign-in in the Go backend (authorization-code flow with PKCE): redirect to Google, handle the callback, verify identity, apply the sign-up rules (D-11), create a session row in Postgres, set an httpOnly session cookie.
- Never expose a token to browser code. Every call and stream carries the cookie.
- Make sessions opaque and store them in Postgres, with an absolute expiry as well as a sliding one, and make them revocable.
- Protect against cross-site requests with a SameSite cookie plus an origin check.
- In local development, proxy `/api` from the Vite dev server to Go so the cookie works.
- When a deep link is opened while signed out, return the user to it after sign-in, and validate the return address.
- A session ends 14 days after its last use and 90 days after it began. Store only a hash of its token.
- Name the cookies with the `__Host-` prefix on an https site and nothing else. On a plain-http site, which is only ever a developer's machine, end the names with the site's port: a browser shares cookies between the ports of one host, and several checkouts serve on `localhost` at once.
- Make the identity provider a setting (`OIDC_ISSUER_URL`), so that the server holds one sign-in flow and no code for development or tests. Development and tests point it at a fake provider (`internal/fakeidp`) that signs in whoever it is told to. Two guards keep that out of production: the server accepts a plain-http issuer only when its own public address is on the same machine, and the fake provider listens on the loopback address only.
- Contact the provider on the first sign-in, not at start-up: the provider being down must not stop the server starting.

**Status:** built as described, except the Vite proxy, which comes with the frontend. `docs/sign-in.md` describes it.

**Why:** it is the recommended pattern for browser apps with their own backend, and it removes v2's two drifting sessions and the sign-out that did not end the backend session.

### D-11 — Sign-up allowlist and bootstrap admin, by environment variable

Control who may join and who is admin through configuration, never through values in the codebase.

**`ALLOWED_EMAILS` — who may create an account (behaviour as v2)**

- Empty or unset: sign-up is open to anyone with a verified Google account.
- Set: only emails matching an entry may create an account. Entries are exact emails or a whole domain, written `*@example.com`. No other pattern is accepted.
- It is a **sign-up gate, checked only when an account is first created**. Do not re-check existing users on later sign-ins; removing an entry does not lock anyone out.
- Read it directly from the environment. Keep no copy in a database table (v2 copied entries into a table that only ever grew).
- Refuse to start if the value contains a malformed entry.
- Provide no request or approval flow. A person not on the list sees "access is restricted" and nothing else happens.

**`ADMIN_EMAIL` — the bootstrap admin (replaces v2's `ADMIN_EMAILS`)**

- A single email address.
- Use it only while **no admin user exists in the database**. In that state, when a user whose Google-verified email equals `ADMIN_EMAIL` signs in, make them admin, whether their account is new or already exists.
- Once any admin exists, ignore the variable.
- The admin is created at sign-in, not at startup, because an account needs the person's Google identity.
- While no admin exists, allow `ADMIN_EMAIL` to sign up even if it does not match `ALLOWED_EMAILS`.
- If the last admin is ever removed, the variable takes effect again. This is the recovery path.
- Perform the "does an admin exist?" check and the grant in one transaction, so two instances cannot both act on it.
- Grant and revoke all further admins on the admin page, with an audit log.
- The audit log records changes only: one row for each change the admin role made (a grant, a revoke, a game deleted as only an admin could, and the bootstrap admin made at sign-in), written in the transaction of the change. A refused request and one that changed nothing record nothing, and an entry has no free-text reason. v2 recorded every attempt with its result and showed the log nowhere; here an admin reads it through the API. The record is ADR 0003.

**Why environment variables:** standard practice for a small, slowly changing list; nothing extra to build; nothing for bots to submit. Cost: adding a person means editing the env file on the host and restarting the backend (D-09).

**Deferred alternatives:** an allowlist managed on the admin page (no restart; not an approval queue), and single-use invite links (useful when a person's Google address is not known in advance).

---

## Game engine

### D-12 — One pure engine package

Put all game rules in one Go package with no database, network or concurrency dependencies.

- Its core is one function that takes a state, a seat and an action, and returns the new state, a list of events, or an error.
- Derive everything else from the same state with functions in the same package: who is to act, the legal actions for a seat, the view a seat is allowed to see, the scores.
- **Include the pregame.** Joining, readiness, AI seats and starting are actions on the same state machine, so there is one set of rules from creation to finish.
  - A move in the card game is made by a seat. A change to the table is made by a person, who may have no seat yet, so it goes through a second function that takes a player. The engine also answers which seat a player holds; nothing else works that out.
  - Player ids are whole numbers that the engine only compares.
- The server, the AI players, the simulator, the snapshot builder and the waiting-games marker call the engine and nothing else. No other package implements a rule.
- The state carries everything a rule needs, including each player's recent bids for the zero-bid limit and the results of completed rounds.
- The engine never reads a clock and never generates randomness. The game seed is part of the state; the same inputs always produce the same result.
- **Dealing is deterministic:** each round's shuffle is derived from the per-game seed.
  - The seed is 32 bytes, generated outside the engine when the game is created.
  - The derivation is a permanent format, because stored games recompute their hands from it (D-15). It uses only SHA-256, not a library shuffle or generator whose output could change between Go versions, and a test pins known deals.
- **One card encoding:** a single compact form in the database (for example `QS`) and a defined protobuf type on the wire. Treat an unreadable card as an error; never read a bad hand as empty.

**Why:** v2 implemented "whose turn", winning bidder, scoring and follow-suit in three to five places each, across domain code, services, repositories, SQL and the frontend, and this had already produced a wrong answer for who leads the first trick (`v2-reference/v2-audit.md`, F-01).

**Holding the line**

- A lint rule limits the engine package to an allow-list of pure standard-library imports, so nothing can leak into it.
- A lint rule keeps the engine out of the generated query code (D-16), so that code knows rows and not the game.
- Nothing mechanical stops a server package from writing a rule of its own: no tool can recognise one. The engine answers every question a server package has in one call, which removes the reason, and review covers the rest.
- A check that server packages may hold a game's state but not look inside it was considered and left out. It would guard two small packages and needed an exception before it was built. Add it if a rule is ever found outside the engine.

### D-13 — Engine state: one struct per phase

Model game phases as a sealed interface with one struct per phase: pregame, bidding, trump selection, playing, finished, abandoned. Each struct holds only what that phase has, so a playing state has a trump by construction and a bidding state has nowhere to put one.

- Use named types for seat and player id, so one cannot be passed as the other.
- Use one card type and one phase type across the whole codebase.
- **Abandoned is its own phase, not a kind of finished.** An abandoned game (D-24) has no final scores and no winner, and must never be read as a completed game.
- Scoring and dealing are not phases. They happen inside the transition from a round's last trick to the next round's bidding.
- Enforce with the linter that every switch over phases handles all of them. The same check covers the engine's other sealed sets: actions, events and rule errors. A `default` case does not count as handling a variant.
- Map rows to the correct phase struct in the loader and nowhere else (D-15).

**Why:** v2 used one struct with a phase flag and optional fields, guarded by six runtime checks, and its scoring function silently did nothing when it found an inconsistent state (F-02).

**Limits:** Go's protection is weaker than a true sum type. Code inside the engine package can still build a nonsensical value within a phase. The property tests (D-40) cover what the types cannot.

**Rejected alternative:** a single struct with a phase field and a validation method called after every change. Less code, but it depends on validation never being skipped.

### D-14 — Views, hidden information and legal actions

- **The engine's view-for-seat function is the only way to produce data sent to a browser or given to an AI player.** Nothing outside the engine builds a view from raw state. The view is a separate type from the state.
- **Test it as a property:** for every generated state and every seat, the view contains no card from another seat's hand, and a spectator's view contains no hand at all.
- **Each view includes the viewer's legal actions** when it is their turn: the allowed bids, or the playable cards, and for a forbidden bid the reason (dealer restriction or zero-bid limit). The interface displays these and contains no rule logic.
- **Choose the first dealer at random** when the game starts, derived from the game seed.

**Why:** v2 had no test anywhere asserting that hands stay hidden. Its frontend re-implemented the bid rules and the follow-suit rule in TypeScript. Seat 0 always dealt first, which fixed by seating order who deals seven times and who deals six.

---

## Storage and transactions

### D-15 — Storage model: normalised tables, facts only

Store games in normalised tables. A snapshot-per-game design was considered and rejected.

**Why:** it is the mainstream approach; games are easy to inspect in SQL; the database can enforce constraints; data changes are ordinary migrations. v2's high query count came from its implementation, not from normalisation.

**Rules:**

1. **Store facts, plus derived data only once it is final and only as written from the engine's result** in the same transaction as the facts.
   - Facts: seating, each bid, each trump choice, each card played, in order.
   - Allowed derived data: round scores written when a round ends; index-style columns for the waiting-games list (D-29); and the values the loader needs that follow from a rule, each written once the engine has stated it and it can no longer change: the game's phase, a round's dealer, a trick's leader, a completed trick's winner; and a finished game's result (D-26), each seat's total and whether it won, written from the engine's `GameFinished` event into `game_results` and read only by the lists of finished games.
   - The loader copies these back. It never works one out, which would be a second copy of a rule (D-12), and it treats rows that disagree with each other as an error, never as something to guess from.
   - Forbidden: SQL or service code computing a rule for itself; storing values that are not final yet (v2 stored a placeholder winner of 255). The facts stay the authority: every stored derived value must be recomputable from them, a test replays the facts through the engine and checks that each one matches, and a mismatch is a fault in the writer.
2. **One loader.** A single function turns rows into engine state; everything goes through it.
   - It reads a game in one round trip: its queries are sent to the database together. `sqlc` generates a call for one query at a time, so the sending is written by hand in `internal/storage`, with the query text and the row types `sqlc` generates (D-16). Each of its queries therefore takes the game's id alone, and a query that needs the latest round finds it for itself.
3. **No rules in SQL.** Queries fetch rows by key and order; they never decide who won.
4. **A finished game keeps every bid and card,** about 1,150 small rows a game. This was questioned and kept. If size ever becomes a problem, trim finished games then, to their scores or to their bids and scores: rows can be removed later and never recovered.

**Shape:** `games`, `game_seats`, `rounds` (dealer, trump), `bids`, `tricks` (leader, winner), `plays`, `round_scores`, `game_results`, plus users, sessions, settings and admin audit. Hands need no table: dealing is deterministic from the game seed, so a hand is the dealt cards minus the cards played. The `bids` and `plays` tables double as the action log.

- **Key every game table by the game's id first,** then round, trick and position. Each table is then read with one query for the whole game or round. v2 gave every row its own id and chained round to trick to play, which cost a query per trick.
- **Record when things happened:** when a game was created, started and ended, and when each bid and card was made. The engine reads no clock (D-12), so storage stamps them. They cannot be recovered later for rows already written. Keep no general "updated at": v2 reused one to order "waiting longest" and had to replace it.
- **A seat row is the stable thing and its occupant changes.** A seat an AI is playing for a human who left keeps that human on the row (D-25). A user holds at most one seat in a game.

**Constraints:** use database constraints and real nullability. Never store a sentinel value in place of "not known yet". Use the one card encoding (D-12).

- Use a database enum for each closed set: phase, trump, kind of occupant. `sqlc` turns each into a Go type, so the linter checks that the loader handles every value.
- Enforce order and uniqueness: one bid for each seat and for each position in a round, and the same for the cards of a trick.
- Check ranges: seats 0 to 3, bids 0 to 13, rounds 1 to 26, a 32-byte seed, a readable card.

**Considered from v2's schema and left out:** a rules version on each game and a visibility column, since either can be added later with one value for every existing game; pointers on the game to its current round and trick, which repeat what the rows say; a trick's lead suit and the parts of a round score, which repeat facts held elsewhere; deleting a user's seats with the user, which would rewrite finished games.

**Per move:** a fixed number of keyed queries to load, whatever the progress through the game: five (the game, its seats, rounds, bids and round scores), and seven while cards are being played, which adds the current round's tricks and plays. Once a round has been completed there is one more, for that round's last trick (D-18). The engine applies the move. A card then costs one insert and the version bump; a move that ends a trick or a round writes the few rows that became final.

### D-16 — Database tooling: pgx + sqlc + goose

- Use `pgx` as driver and pool, `sqlc` to generate typed Go from hand-written SQL, and `goose` for numbered SQL migrations.
- Use Postgres-specific features and hand-written SQL freely.
- Open transactions in one layer only. Everything below takes the transaction as a parameter, so nothing nests.
  - `internal/gameservice` is that layer for games: one function for each operation, which opens the transaction and runs the steps of D-17. API handlers call it and never see a transaction.
  - `internal/storage` holds the loader and the writer (D-15). Its functions take a transaction and never begin one.
  - `internal/storage/db` is the code `sqlc` generates. Only `internal/storage` uses it. `sqlc` exports the text of each query, for the loader to send its queries together (D-15); every other query is run through the generated call.
- Keep the schema and the queries in separate folders, so that a check can take each from a different commit (D-46).
- Reconsider an ORM later only if it would add value (ent would be the candidate).

**One schema file until go-live**

- Build the migration infrastructure from the start: the migration runner, its task-runner command, the CI step and the deploy step (D-47). All of it runs for real.
- **Before go-live, keep the whole schema in a single migration file** (`0001_initial.sql`). Edit that file directly when the schema changes. Never add a second file.
- `sqlc` reads the same file, so the schema is defined in exactly one place.
- To apply a schema change, drop the database and recreate it from the file. No data matters before go-live.
- **An edited file does not update a database that has already applied it.** `goose` records that migration 1 has run and will not run it again. Any environment deployed before go-live must have its database wiped when the schema changes.
- **At go-live, freeze the file.** From then on migrations are append-only: every change is a new numbered file, and the edit-in-place rule no longer applies.

**Why:** before go-live a chain of migrations records only the history of design changes, which nobody needs. A single file keeps the schema readable in one place while still exercising the migration path that production will depend on.

### D-17 — Transaction rules

**Rules for a change to a game**

These cover a move in the card game and a change to the table alike.

1. **One transaction per change:** lock the game row, check the version, load, check access, apply in the engine, write, bump the version, commit.
2. **Lock the game row first** (`SELECT … FOR UPDATE`). Simultaneous changes to one game queue briefly; none fails part-way through its writes. The lock is what stops two changes colliding; the version check (rule 4) has a different job.
3. **Check access inside the transaction.** The loader reads the seats, so the check is one function on the loaded game that returns the user's seat or role. The engine's apply function takes a seat, and that function is the only way to obtain one, so the check cannot be skipped.
4. **Every action a client takes on a game carries the version it was based on.** The server compares it with the game's version once, straight after the lock, and refuses the action with a version conflict if they differ.
   - **It stops someone agreeing to what they have not seen:** a card played into a trick not yet shown, a ready flag set for a line-up that has just changed (D-22), a leave confirmed without the warning that it ends the game (D-24). Nothing is overwritten in any of these, so "would this destroy someone else's change?" is the wrong test for a game.
   - **It makes a retry safe.** A client whose response was lost sends the same action with the same version. If the first attempt landed, the version has moved on and the retry is refused, so nothing is applied twice; if it did not land, the retry is applied. No action carries an id of its own.
   - The version is a column on the game, starts at 1, and goes up by one with every committed change to the game or its seats, AI moves included.
   - **A request that changes nothing stores nothing and leaves the version where it was.** Marking ready when already ready is the example. It is answered as a success. The version means "the game changed": moving it for nothing would refuse every other player's next action as out of date and redraw every screen. The engine returns no events exactly when nothing changed, which a test checks, and that is the test the service uses. The request's own version is still checked first. A request with no version reads as 0 (D-18) and is refused as malformed, not as a conflict.
   - Write the bump as an update that also matches the version read under the lock. It can never miss; if it does, the locking is broken, and that is a fault.
5. **Notify after commit, best-effort.** A failed notification never fails the response. The heartbeat's version (D-19) covers a lost notification.
6. **Build each snapshot from one consistent read.** v2 built snapshots from two transactions, so the public and viewer parts could come from different versions. A game is read in several queries, so a read that takes no lock runs in a transaction at the repeatable read isolation level, which gives every query one view of the database. At the default level a move that commits between two queries gives a game that never existed.

**Which actions carry a version**

| Action | Version | Why |
|---|---|---|
| Every action a client takes on an existing game | Yes | Each is a decision made from a view of the table |
| Creating a game | No | No game exists yet. A repeated request makes a second game, which its host leaves and so deletes (D-24) |
| An AI move (D-32) | No | The server moves from the state it has just loaded under the lock |
| A user's own settings and display name | No | Each change sets one value outright; the last write wins and nothing else is lost |
| Granting and revoking admin | No | Setting a state twice is harmless. The caller's own flag is read again under the admins' lock, and no admin may revoke their own role, so the caller remains an admin and no last-admin rule is needed |

The rule applies to some actions that would be safe without it, such as a host adding an AI at the moment someone else marks ready. One rule for every action on a game is worth an occasional needless refusal, which costs one more click. A separate version for the line-up alone would refuse less; add it only if collisions in the pregame prove a nuisance.

**Considered and rejected:** a client-generated id on every action, stored so that a repeat returns the original result. Once every action carries the version, the id only changes a repeat's answer from "conflict" to "success", and the client does the same thing either way (D-20).

**Tests for access:** test the access function once (player, spectator, host, stranger); let each action's tests assume a valid player; and keep one table-driven test that calls every game action as a non-member and as a spectator and expects refusal. Adding an action adds one line to that table.

**Why:** v2 had no nested transactions in production: only route handlers opened them and services took the transaction as a parameter. Its awkwardness came entirely from making handlers run inside a test's transaction, which required a transaction smuggled in through the request, a process-wide commit-or-rollback switch, and two code paths in extractors and the WebSocket session. The hybrid test approach (D-38) removes the cause.

---

## API and connections

### D-18 — API definitions: unset values, events, and health checks

**Unset values must not read as real values**

In protobuf an unset number reads as 0. Follow three rules in the API definitions:

1. **Number seats 1 to 4 on the wire**, so 0 can only mean "no seat". Translate to the engine's own numbering in one function at the boundary.
2. **Make every enum's zero value "unspecified"**, never a real choice.
3. **Mark a number field optional wherever "absent" differs from zero.** A bid of 0 is a real bid and must not be confused with "has not bid".

Check the first two with a lint rule. Reject any request that contains an unspecified value.

**State alone; no events for the page**

- **An update on the game stream is the game's state and nothing else.** The page is never told what happened. It shows the state it was sent, and each snapshot replaces the one before, so a page that is several versions behind, or has just reconnected, needs nothing more than the latest.
- **The state holds everything a page must show.** v2's interface worked out what had happened by comparing states because its state left things out. Where the page must show something that has just passed, the state carries it:
  - a round being played holds its completed tricks, each with its cards, leader and winner;
  - a started game holds the last trick of the round completed most recently, because that round's own state ends with its last card and the next snapshot is the next round's bidding. The engine keeps the trick when it scores the round, and the loader reads it back from that round's stored cards.
- **The engine's events stay inside the server** (D-12). They have two uses: the storage writer writes a change from the events returned with it (D-15), and a change with no events changed nothing (D-17).
- **No history of events is stored.** The rounds, bids, tricks and plays are the complete record of play, in order, and with the seed they replay a game exactly (D-15). Changes at the table leave no record: the seats hold who is there now.

**Considered and rejected:** events on the stream, as first decided here. The notification carries no data (D-09), so a stream on another instance could learn the events only from a stored copy of them, or from the notification itself, where a lost one would lose them. Both were weighed and dropped once it was clear that the only thing a page could not show from the state was a round's last trick.

**Health checks**

- Exit at startup if the database is unreachable or migrations are missing. A schema newer than the backend expects is not a fault: a backend rolled back by one deploy runs against exactly that (D-47).
- Provide one liveness endpoint that always answers and one readiness endpoint that runs a trivial query, as v2 does, without v2's readiness state machine behind them.
- Let the container runtime restart a failed process.

**Why:** v2 had bugs where a missing seat or id silently became 0, and seat 0 was a real seat. Its interface worked out what had happened by comparing successive states; the pause after a trick alone took 120 lines. Its readiness subsystem was about 525 lines of state machine plus middleware, mirrored in the frontend.

### D-19 — Connection liveness and resync rules

Apply these rules whatever the transport.

1. **The client owns liveness.** The server sends heartbeats; if the client hears nothing for a set time, it tears the stream down and reconnects, whatever the browser reports.
2. **No terminal state.** Retry forever with capped backoff and jitter. Focus and online events only speed it up.
3. **Subscription belongs to the connection**, not to UI state. Reconnecting is calling `WatchGame` again with the last version seen.
4. **The server's snapshot always wins** over optimistic local state. Track pending moves separately from server state.
5. **The heartbeat carries the current version**, so a client that missed an update notices within one interval.
6. **Register the subscriber before building the snapshot**, so a commit in between is not missed.
7. **The server never sends an older version on a stream.** It tracks the last version sent on each stream. The client keeps its own check as well.
8. **The heartbeat interval is 10 seconds,** counted from the last message of any kind. After that silence the stream reads the game's version and sends the snapshot if the game has moved on, which is what covers a lost notification (D-17), and a heartbeat if not. Ten seconds has a dropped connection noticed in about 25; the cost is one small query for each open stream. The page's own timings are below.
9. **A stream opens with a snapshot,** or with a heartbeat when the version the client sent is still current.
10. **A stream's session is looked up once, when it opens.** A stream that is open when its session ends goes on until its connection closes. This is accepted: an action is still refused, because every call looks the session up; the page closes its own streams on signing out; and what is seen is a person's own game on a browser they had signed in on. Rechecking at each heartbeat would cost a query for every open stream. Revisit it if signing out everywhere, or removing a user at once, is ever built.

**The page's timings**

- **Silence:** the page tears a stream down after 25 seconds with no message: two missed heartbeats and a margin.
- **After a clean close by the server,** reconnect at once (D-21).
- **After a failure,** wait 0.5 seconds, doubling to a cap of 10 seconds, each wait varied at random by a quarter. The wait starts again from 0.5 seconds when a new stream delivers its first message, so a stream that opens and dies at once keeps backing off. A stream that failed just after its first message, every time, would therefore be retried at 0.5 seconds without the indicator; this is accepted, because nothing but a fault in the server makes a stream fail that regularly, and the server logs each failure.
- **The tab becoming visible, or the browser reporting it is online,** retries at once (rule 2).
- **The "reconnecting" indicator** (D-20) appears after 2 seconds without a live stream, so that the reconnect of a deploy shows nothing.
- **Start-up follows the same timings.** The first read of the user, when it fails with unavailable, timeout, a network failure or a rate limit, is retried by the same back-off, with the indicator, for as long as it lasts. Any other failure shows the start failure in the page (D-36). Decided on 2026-12-08: a page loaded during a deploy would otherwise show an error.
- Each is a named constant of the live-state object (D-34), tested on a fake clock (D-39).

**Confirmed by the spike (D-07)**

- With the connection silent but not closed, the browser reported nothing at all. The client's own timer noticed at its limit, reconnected, and the first message was a snapshot at the version it had missed.
- A killed proxy was seen as an error within about 50 ms. In both cases the stream was live again as soon as the path returned.
- While no backend is up, Caddy answers 502, which the Connect client reports as unavailable. That is the case D-20 rule 8 keeps apart from signed out.

**Why:** v2 clients went stale after a network outage and stayed that way. The client reconnected only when the browser reported the socket closed, which often never happens on a silent drop; it had no heartbeat of its own; it gave up for good after ten attempts; and nothing refetched state as a safety net. The server also registered a subscription after building the snapshot, so an update in between was lost. No v2 test covered a dead-but-open connection or a full disconnect, reconnect and resync.

### D-20 — Error handling

Reimplement from scratch. v2 has a sound core (a domain error mapped to an HTTP error by one response builder, with a code and a trace id) surrounded by conflicting side channels, and its frontend discards most of it.

1. **One error type on the server**, with three parts: a category, a specific code, and named parameters — for example `BID_NOT_ALLOWED {reason: dealer_sum, forbidden: 3}`. Services return these. No call site chooses a transport status by hand.
   - **The engine is the exception.** It must import nothing generated (D-12), so it returns its own rule errors: a sealed set of types, one per kind of refused move, each carrying its details. One function at the API boundary translates them to this error type, in a switch the linter checks for completeness, so an engine error with no code cannot be added unnoticed.
2. **Define codes once, in protobuf**, and generate the Go and TypeScript enums. Aim for about 35 codes: drop v2's dead and overlapping codes, and add specific codes for situations that had none (game full, already a member, not the host, each bid rule).
3. **Produce every error response in one place:** a single interceptor that handles engine errors, a missing or unreadable session, rate limits and panics alike. Every error carries the trace id. Streams use the same shape as unary calls.
   - **The transport's own refusals are the exception.** Connect answers a body it cannot decode, one over the size limit, and a malformed timeout, compression or content type before any interceptor runs, and offers no hook to change the answer. An unknown path is a plain 404. These carry Connect's code and no code of this list; the trace id is in the `X-Trace-Id` header, as on every response. A correct page never causes one, and the page already needs a rule for an error the server did not write, because a proxy answers for itself when no backend is up (D-19): handle it by its Connect code. Giving them the common shape would mean rewriting Connect's responses for each of its three wire formats.
4. **Never send user-facing text from the server.** The client builds the message from the code and parameters in the user's language. Fail the build if any code lacks a translation in any locale.
5. **Keep internal detail in the logs.** Log each error once, at the boundary, with its full cause chain and the trace id. Never return internal detail to the client.
6. **Make the trace id usable:** shown on every error surface, persistent until dismissed, with a copy button.
7. **Write each standard client reaction once:**
   - Signed out → return the user to sign-in.
   - Version conflict → take the latest state. Tell the user only if their action was rejected: a conflict on a first attempt means exactly that, so say that the game changed and to try again. A conflict on a request being repeated after a lost response usually means the first attempt landed, so say nothing; the state shows what is true.
   - Rate limited → wait as instructed. Unavailable, timeout or network failure → back off by the page's own timings (D-19). Both show the one "reconnecting" indicator.
   - Page too old → show a screen that asks the user to reload (D-47).
   - Network failure → retry reads by the page's back-off (D-19); repeat an action only as it was first sent, with the same version (D-17).
8. **Never treat "unavailable" as "signed out".** Only an explicit unauthenticated error ends the session in the browser. Unavailable, timeout and network errors show the reconnecting indicator. In v2, outages used to sign users out.
9. **A failure to reach the database is "unavailable", never "internal".** When a connection cannot be made or is lost during a request, answer `SERVICE_UNAVAILABLE`, so the page shows the reconnecting indicator (rule 7) and not an error. Classify it in the one place that produces error responses (rule 3); no service decides for itself. Only the storage package knows the driver's errors, so the interceptor asks it. An error the database returns for a statement it ran, such as a broken constraint, stays internal: it is a fault in the code, and waiting will not cure it. v2 reached a single public code for outages only after reporting them several ways.
10. **Give every unary call a time limit of three seconds.** Set it once, in the interceptor; the pool and every statement inherit it through the request's context. A call that reaches it answers `TIMEOUT`, which the page treats as it does "unavailable" (rule 8), and which the logs keep apart from it: a timeout is a database that stopped answering, "unavailable" one that refused or dropped the connection.
    - Streams have no limit; they are meant to stay open. Each read of the database a stream makes has the same three seconds. A read that fails or runs out of them ends the stream with the error a call would answer, and the page reconnects as after any failure. Keeping the stream open and trying again was rejected: the page would show a stale game with no indicator.
    - The look-up of the session runs before the interceptor, for calls and streams alike, and has the same limit of its own. Running out of it is a look-up that failed, so it answers "unavailable".
    - The readiness check keeps its own, shorter limit (D-18), so the proxy learns of a database that has stopped answering before players' calls start to time out.
    - **Why three seconds:** a call is a few small statements against a database on the same host, so it normally takes milliseconds, and a player waiting longer already takes the game for broken. Ending early costs little, because a repeated action cannot be applied twice (D-17). Much lower and a disk stall on a small host, or two actions on one game queueing briefly, would raise the indicator for nothing. Without any limit a database that hangs, where it does not refuse, leaves every call waiting and holding a connection.

**Categories**, mapped to Connect's standard codes: invalid argument, unauthenticated, permission denied, not found, conflict, rule violation, rate limited, unavailable, timeout, internal.

**A code is defined in the change that first returns it,** not ahead of time. The list below is the starting inventory to draw from, not a list of what exists; `proto/` holds that.

**Starting inventory of codes** (parameters in braces):

- Auth: `UNAUTHENTICATED`
- Pregame and play: defined, one for each rule error of the engine that a request can cause; `docs/api.md` lists them. Three rule errors have no code because no request can cause them: an invalid card or trump cannot be named in the API, and a closed game not yet started is deleted in the transaction that empties it.
- Concurrency: `VERSION_CONFLICT{sent, current}`, and `GAME_NOT_FOUND`
- Admin: `NOT_ADMIN`, `USER_NOT_FOUND{user_id}`, `CANNOT_REVOKE_OWN_ADMIN`
- Paging: `INVALID_CURSOR`, defined with the list of finished games (D-26) and used by any later paged list
- Generic: `VALIDATION_ERROR{field}`, `NOT_FOUND`, `RATE_LIMITED{retry_after}`, `SERVICE_UNAVAILABLE`, `TIMEOUT`, `INTERNAL`, `CLIENT_TOO_OLD` (added with rolling updates, D-47)
- Client-only: `NETWORK_ERROR`, `UNKNOWN`

**`SERVICE_UNAVAILABLE` carries no `retry_after`.** For a rate limit the server knows when the next call is allowed; for an outage any number would be invented. The page needs a back-off of its own anyway, for the failures that arrive with no parameter: a proxy's answer when no backend is up, a dropped network and `TIMEOUT`. One rule covers them all.

**What v2 did:** errors were raised two ways, so the same code came back with different statuses depending on where it was raised. Data was tunnelled through strings: a version conflict was formatted into an English sentence and parsed back. Of 61 codes about 15 were never used and several overlapped. Streams used a second error type with no trace id, and malformed requests, unknown routes and rate-limit rejections bypassed the system altogether. In the browser, 54 translated error messages existed in all five locales but were used in one place; everywhere else the user saw the server's English text. The trace id sat behind a link in a toast that vanished after three seconds, and session expiry was handled in four separate places.

**Removed from the inventory,** because later decisions took away the case for each:

- `INVALID_ID_TOKEN`: the browser never holds a token (D-10).
- `EMAIL_NOT_ALLOWED` and `ACCOUNT_LINK_MISMATCH`: a sign-in that does not succeed is reported by a redirect with a reason, not by a call of the API (D-10).
- `SEAT_TAKEN`: players do not choose seats (D-23).
- `NOT_A_MEMBER`: any signed-in user may view any game (D-25), and an action by someone with no seat is one of the engine's rule errors.
- `AI_PROFILE_NOT_FOUND`: an AI's personality and difficulty are enums in the API, so an unknown one cannot be sent and an unset one is refused like any unspecified value (D-18). The page must know every personality anyway, to supply its translated label.
- `PAYLOAD_TOO_LARGE`: Connect refuses an oversized body itself (rule 3).
- `PERMISSION_DENIED{required}`: there is one role, and each refusal of who may act has a code that names who may (`NOT_HOST`, `NOT_ADMIN`).
- `LAST_ADMIN_PROTECTION`: an admin cannot revoke their own role and the caller is read again under the admins' lock, so the caller of a revoke always remains an admin and the last admin can never be removed. The code could never be returned.
- `INVALID_SEARCH_QUERY`: an empty search lists every user, and a malformed one is the ordinary `VALIDATION_ERROR` for `query`.

**Trade-offs:** adding an error means editing the protobuf file and five translation files; parameters need care so messages read naturally in every language; server logs remain in English.

### D-21 — Rate limiting, trace ids and shutdown

**Rate limiting**

- Enforce in each backend instance, with counters in memory.
- Key every limit by network address: one for the calls of the API, one for the sign-in endpoints. Counting by session was the first intent and was dropped: a session must be looked up before it can be counted, so the limit could not protect that query, and a caller inventing a session cookie for each request would cause a query each time. An address needs no look-up, so the limit runs first and a refused request costs nothing.
- Set generous limits for normal play and tight ones for sign-in. Cover the streaming endpoints. Everyone behind one address shares its count, and a mobile network may put many phones behind one, so the limit on calls must stay well above what a table of players needs. Count an IPv6 caller by its /64.
- Accept that the limit is approximate across instances. Its purpose is stopping abuse and runaway clients, not precise metering (D-09 allows per-instance limits as an optimisation).
- A shared, exact limiter may be added later behind an interface.
- The limiter is a token bucket written in the repository, in `internal/ratelimit`: the standard library has none, and the bucket is a few lines beside the table of keys and the forgetting of idle ones, which a library would not supply. The limits are constants in code, not settings.
- **Whose address.** Behind Caddy every connection comes from Caddy, which names the caller in `X-Forwarded-For`. The header is believed only from a proxy named in the `TRUSTED_PROXIES` setting: unset, none is trusted; `private` trusts a proxy on any private address; otherwise it lists address ranges. Unset fails closed, and is right in development, where the browser reaches the backend directly. Production sets `private` (step 9 of D-51): Docker always places its networks in the private ranges, so nothing has to be kept in step with the network's range. Ranges are for a proxy on another machine.
- A request that carries the header on a connection that is not trusted logs an error, at most once a minute: a proxy stands in front and has not been declared, so everyone shares one limit. The line never holds an address.

**Trace ids**

- The browser creates an id for each call and sends it. The server uses it if it is well-formed and otherwise generates its own.
- The id is 32 lower-case hex characters, carried in the `X-Trace-Id` header of the call and of its response. That is the shape of the trace id in the W3C `traceparent` header, so adopting that standard later would not change the ids.
- The id appears in the server's logs and on any error shown to the user (D-20), including errors that arise in the browser before the server replies.
- Use a client-supplied id for matching logs only; never trust it for anything else.

**Graceful shutdown**

When told to stop, an instance:

1. stops accepting new calls;
2. finishes calls in progress and any AI move it has started. Once the calls have finished it begins no further AI move and waits for the one in hand, so a stop may leave an AI to act; the next instance to start plays it (D-32);
3. closes its streams cleanly, so browsers reconnect at once without waiting for a heartbeat to time out: to another instance when there is one, and otherwise to the same backend as soon as it is back. `http.Server.Shutdown` does not do this: it waits for open streams to finish. Signal every stream handler to return first, then call it. In the spike (D-07) the browser saw its streams end within about 40 ms of the stop signal;
4. exits within a short deadline (about ten seconds) regardless.

A stream opened once the instance has begun to stop is answered "unavailable", so that its page waits before trying again and does not reconnect in a loop to a server that is leaving.

A stream that is stuck sending to a caller that has stopped reading without closing does not see the signal, so the instance waits out its deadline and exits with an error. This is accepted: behind Caddy the caller is always Caddy, which reads, so it can arise only where a browser reaches the backend directly. A time limit on each send would cure it.

Build this with the streams (step 6 of D-51), not with rolling updates: it shortens the reconnect on every deploy of a single backend, and rolling updates depend on it (D-47).

Test that a stream closed this way reconnects immediately. This also narrows the known gap in D-32, since an instance finishes a pending AI move before leaving.

**Why:** v2 counted limits separately in each worker process and keyed them by network address, so most users shared one bucket, and its streaming endpoint had no limit. Its trace ids were generated only on the server, so errors that began in the browser could not be matched to logs. Restarts are routine in this design (deploys, allowlist changes), so they must cost players as little as possible: a brief reconnect while there is one instance, and nothing once deploys are rolling (D-47).

---

## Game lifecycle and the lobby

### D-22 — Pregame: starting a game

- **The host starts the game by pressing Start.** The button is enabled once four seats are filled and every human player is marked ready. Nothing starts automatically.
- **Keep the ready step.** AI players count as ready. The host marks ready like every other human, so the others can see when the host is ready to start; pressing Start does not stand in for it.
- **Clear the other human players' ready flags whenever the table changes:** someone joins or leaves, or an AI is added, removed or changed. The player who made the change keeps their own flag. Setting an AI to the settings it already has is not a change.
- **Announce every change to the table immediately**, including a player leaving mid-game. Every change goes through the one commit-then-notify path (D-17).
- **Finished games are read-only.** There is no leave action on a finished game.

**Why:** v2 started a game the instant four seats were filled and everyone was ready, and never cleared ready flags. A host adding an AI to the fourth seat started the game at once, and a game could begin with a line-up some ready players had never seen. A mid-game leave was not announced unless an AI then moved, and leaving a finished game turned the seat into an AI.

### D-23 — Pregame: taking a seat

- **A joining player takes the lowest free seat.** Players do not choose a seat in the first version.
- **A human may take an AI's seat in the pregame.** When a game not yet started has no free seat but contains an AI, the join action is offered as taking the AI's seat: the lowest-seated AI is removed and the human sits there. This needs no approval from the host. It is a visible, deliberate action in the interface, not a hidden side effect.
- Taking an AI's seat is a table change, so it clears ready flags (D-22). The host stays in control by not pressing Start, and may add the AI back by removing a seat.
- **Opening a game's link shows the game, with the action that fits its state:**

  | Game state | What the visitor sees |
  |---|---|
  | Pregame, with a free or AI seat | The table, with a **Take a seat** button |
  | Pregame, four humans seated | The table, read-only, marked as full |
  | In progress or finished | The game, as a spectator |
  | A game the visitor left | **Take your seat back** |

- **Never seat someone automatically** on opening a link.
- The game's link is the main way to invite people; the setup screen keeps a copy-link control.

**Why:** v2's server already let a joining human displace an AI, but silently and without any control in the interface. Its "Copy invite" link opened a read-only view, so the recipient had to find the game in the lobby list to join.

### D-24 — Pregame: the host, and how games end early

**The host**

- The host is the player who created the game. Show host controls to the actual host, never by seat number.
- **When the host leaves in the pregame, pass the role to the human who has been seated longest.**
- **The same rule applies in a game in progress:** when the host leaves, the role passes to the human seated longest among those still playing. Otherwise nobody but an admin could delete the game. A former host who takes their seat back does not get the role back.
- Host powers: manage AI seats (pregame), remove a player (pregame), start the game, delete the game.
- **Remove player** works in the pregame only, never mid-game. A removed player may rejoin if a seat is available.
- Renaming a game after creation is deferred.

**Empty games not yet started**

- Delete a game not yet started the moment its last human leaves, in the same transaction as the leave. An empty one is then never stored, so none can be listed, joined or stranded by a crash. The engine treats such a game as closed all the same: it has no host and refuses every further change.

**Abandoned games**

- When the last human explicitly leaves a started game, the game enters the terminal **abandoned** phase (D-01, D-13).
- An abandoned game appears in no list and cannot be rejoined by anyone, including the player who left last.
- Spectators do not count as humans for this rule.
- The last human's leave confirmation states that leaving will end the game. The engine's view tells a player when they are the last human, so the interface does not work it out.
- A human who has left is not playing, so does not count: when the last human still playing leaves, the game is abandoned even if others could have returned.

**Deleting**

- The host may delete a game not yet started or one in progress, after a confirmation. Everyone in the game is told and returned to the lobby page. The game's data is removed.
- A finished game cannot be deleted by the host. Nor can an abandoned one, which has no host.
- **Who may delete is decided by the game service, not the engine.** It is a rule about what the site keeps, not about play: deleting moves the game to no next state, and an admin's deletion is the same operation under a different permission. The engine says who the host is, since the role passes on by a rule of the table.
- The engine emits no event when a game is gone, whether its host deleted it or its last human left before it started. The game service reports the deletion. A stream watching the game sends a message of its own for it and ends; a client that connects later learns it from the state: the game is not found.
- **An admin may delete any game in any state,** including a finished one, from the game's page, with the same `DeleteGame` call. The same confirmation and notification apply. The game service applies the host's rule first; only a deletion it refuses and the admin role allows is recorded in the admin audit log, so an admin deleting their own running game as its host is not. The record is ADR 0004.

**Why:** in v2 the creator stayed host forever, even after leaving, and host controls were shown to whoever sat in seat 0. Empty games not yet started stayed listed indefinitely. Deletion was allowed in any state, including finished games, and notified nobody.

### D-25 — Leaving, rejoining and watching

**Leaving a game in progress**

- The seat is taken over by an AI with a fixed default personality at strong difficulty.
  - The table records such a seat as an AI seat with its original human filled in. It stays that human's seat; the AI player knows nothing of this.
  - The server supplies the default AI's settings when it applies the leave, from the AI package. The stored game then records what played the seat, and a later change of default does not alter games in progress.
- The seat keeps the human's name with a marker, for example "Alice (AI)", so the scoreboard and history stay readable.
- The AI inherits the hand, bid and score.
- Nothing stored says which of a seat's bids and cards the stand-in made. Whether it should is open (O-40 in `open-items.md`).

**Rejoining**

- Only the original player may take the seat back, at any time and any number of times, while the game is in progress. A finished or abandoned game is read-only: nobody may leave it or return to it.
- A returning player keeps their original place in the order of who has been seated longest (D-24).
- A player who has left sees the game as a spectator does, with no hand, until they return.
- Make it explicit: the game page shows a "Take your seat back" action, and the game stays in the player's own list while it is in progress.
- No other person may take over an AI-substituted seat in a started game. Handing a seat to someone else is deferred.

**Who may view a game**

- Any signed-in user may see any game's public state, its history and its live updates.
- Only a seated player receives a hand, and only their own.
- One access function decides this for every call and stream (D-17). Revisit when private games are added (D-02).

**Spectators**

- Spectating is simply viewing. Store nothing for it; a game's version and the lobby lists are unaffected by who is watching.
- Spectators see the game as it happens, with no delay.
- Showing players a count of watchers is deferred; it can be derived from open streams without storing anything.

**Why:** v2 gave the substitute AI a random name that changed on every leave. Its read rules were inconsistent: any signed-in user could read state, while history and live updates required membership. A spectator was a stored membership whose arrival bumped the game's version, re-ordered lobby lists and pushed an update to every player.

### D-26 — Finished games

- Keep finished games indefinitely.
- The lobby shows each player a short list of their own five most recently finished games, with date, players and final scores.
- A link from that list leads to a separate page with the player's full game history, paginated.
- Both list only games the player was seated in, including games they left part-way. Games merely watched are not listed.
- "Play again with the same players" is deferred.
- Opening a finished game shows the final scoreboard and round history. Finished games remain viewable by address.
- **One unary call, `ListFinishedGames` in `LobbyService`,** serves both lists. It returns a page newest first, by the time the game ended and then by id. Each entry holds the game's id, name and end, and its four seats, each with its occupant at the end, its total and whether it won. Abandoned games are left out.
- **The result is stored when the game finishes,** in a table of its own, `game_results`: four rows, one a seat, written from the engine's `GameFinished` event (D-15). A row exists only once its value is final, as with `round_scores`, so nothing is nullable, and the rewrite of the seat rows when who sits where changes cannot touch it. The engine decides the winner; no query or service code does (D-12).
- **The end of a game is the instant of the change that finished it,** passed to the writer, not the database's clock, because it orders the list.
- **Paging is by an opaque `page_token`,** holding the end and id of the last game of a page. The caller only sends back what it received, so the server can change what the token holds without changing the API. A page continues strictly after that game, so a game finishing while someone pages shifts nothing. A token the server cannot read is refused with `INVALID_CURSOR`. A page holds 1 to 50 games; any other size is refused with `VALIDATION_ERROR`.
- **No stream carries finished games.** The lobby fetches its five when it opens and does not refresh them while it shows: a game a person sat in finishing while they look at the lobby is rare, and the list is current the next time the lobby opens.

**Why:** in v2 a finished game appeared in no list and could be reached only by its address. Columns for the result on `game_seats` were weighed and rejected: they mix seating with results, stay empty for every game not finished, and are safe only because the seat rows are never rewritten after a game finishes, which nothing enforces. Summing the round scores when the list is read was rejected: it reads up to 104 rows a game, and needs the engine's winner rule exposed for the list. Two explicit cursor fields would fix the order in the API for good; page numbers repeat a game when one finishes during paging.

### D-27 — Display names and game names

**Display names**

- A user's name defaults to the one from their Google account and can be edited in settings.
- Limit names in characters, not bytes, to a maximum of 20.
- Names need not be unique across the site. When two players at one table share a name, tell them apart in the display, for example "Sam" and "Sam (2)".
- **An AI seat's name is a placeholder until its naming is decided** (O-30 in `open-items.md`, step 8 of D-51). The page derives it and nothing stores or sends one:
  - four names, one for each seat number, held in the message files: Ada, Bruno, Clara and Dario, for seats 1 to 4, the same in every locale (chosen on 2026-12-08). A seat keeps its number, so the name lasts the game and two AI players never share one;
  - an AI playing for a human who left is named after them, as "AI for Sam";
  - one function produces every seat's displayed name and applies the rule above when two at a table match, an AI's included. Humans keep their names before AI players, so a person is never the one numbered because an AI shares their name. An AI seat always carries a marker that it is one.
  - Numbering the AI players at the table was rejected: a human taking an AI's seat would renumber the rest.

**Game names and limits**

- A game's name is optional, trimmed, and limited to 40 characters, counted in characters, not bytes.
- When none is given it defaults to "{host}'s game", as in v2. Produce the default on the server so every client sees the same name.
- No per-user limit on games created or joined in the first version.

**Why:** in v2 names could not be edited and nothing told apart two players with the same name; the game-name limit was counted in bytes, which cut non-Latin names short; and the default name was produced in the browser, with a different fallback on the server.

### D-28 — The lobby's lists and the lobby stream

**Lists**

| List | Contents | Kept current by |
|---|---|---|
| My games | Games not yet started and games in progress where the user is seated, or that they left and can rejoin | The lobby stream |
| Games to join | Games not yet started with a free or AI seat | The lobby stream |
| Games to watch | Games in progress that the user is not in | The lobby stream |
| Recently finished | The user's own five most recent finished games, linking to the full history page (D-26) | Fetched when the lobby opens |

Each entry shows the game's name, whether it has started, the host and the players' names, and a game to join says whether its seat is a free one or an AI's. An entry says nothing of how play stands, so a move changes none. A game not yet started that four humans fill is in no list but its players'. Each list is newest first. Do not paginate the lobby lists until they are long enough to need it.

**The lobby stream**

- Add a third server stream, `WatchLobby`, open only while the lobby page is showing. A tab therefore never holds more than two streams: the user stream plus either the lobby stream or a game stream (D-08).
- It carries the two public lists and the caller's own games. Send the full lists when the stream opens and whenever they change.
- Each backend instance reads the games not yet started and the games in progress once per change, for every lobby stream it holds, in one statement. Each stream's message is divided from that one read for its own user, in memory: the user's own games, and the two public lists. Whether a game may be joined is the engine's answer (`engine.JoinOptionFor`); no query decides it.
- The instance also reads every ten seconds while it holds a lobby stream, which finds a change whose notification was lost, and reads nothing while it holds none.
- **A lobby opens at once.** A new stream is sent the instance's latest read when the instance has held a stream, and so heeded every notification, since that read began; otherwise it reads at once, outside the one-a-second limit. Waiting for a fresh read, which made a page wait up to a second, was rejected.
- A read that fails ends every lobby stream of the instance with the error, as a failed read ends any other stream (D-19, D-20).
- **"My games" is on this stream and not the user stream.** It is shown only on the lobby page, every change to one of its entries is already a change to a public list, and it costs no query of its own. On the user stream it would be sent to every page, and every move would have to wake everyone seated.
- After any commit that changes a public list, the game's one announcement (D-09, D-29) carries a mark for the lobby; each instance then re-runs the query. The game service sets it for a change to who is at the table (a join, a leave, a start, a change of AI, a removal), a creation, a deletion and the move that ends a game. A bid, a choice of trump or a card that does not end the game is not marked, and nor is a ready mark, which the lists do not show. A separate "lobby changed" notification was considered and rejected: the change is one event, and one announcement cannot be half sent.
- Limit updates to at most one per second per stream, combining changes in between.
- Apply the same liveness rules as the other streams: a heartbeat carrying a token, so a missed update corrects itself (D-19). The token is made from the content of the caller's own lists, divided from the shared read, so a change the caller is not shown sends them nothing; nothing is stored for it.

**Why:** v2 fetched one unpaginated list of every game every 5 seconds and split it up in the browser. A pushed list follows the same principle as the waiting-games list (D-29): the server sends the answer when it changes.

**Later:** with very many public games, sending whole lists will need pagination or sending only changes.

### D-29 — Waiting-games list pushed by the server

Replace v2's "next waiting game" cache with a list the server pushes.

- Record, per game and per seat, whether the game is waiting on that user and since when. Write it from the engine's result in the same transaction as every move, leave, rejoin, ready change, end and delete.
- Return a user's waiting games with one indexed query, ordered: games with another human first, then longest-waiting, then id.
- Send the user's whole list on the `WatchUser` stream when it opens and whenever it changes. The list is the games' ids, in order.
- Name each list by a token made from its content, and carry the token in the heartbeat so a missed update is corrected. A stored count of changes for each user was rejected: it would add a write to every move, where the token costs nothing to keep.
- **A change wakes the streams of the users the game was waiting on before it or is waiting on after it,** and nobody else's: only their lists can have changed. That covers a change to the table that reorders a list without changing who is waited on. The game's announcement names them (D-09), so one notification serves the game stream and the user streams. The stream also reads the list after ten seconds of silence, as the game stream does (D-19).
- Hold just that list on the client, replaced wholesale on each message.
- **Behaviour:**
  - The "Next Game" button goes to the first entry that is not the game on screen.
  - The button shows a **count** of waiting games, not counting the game on screen. There is no cap.
  - A game counts as waiting on a user when it has started and it is their turn to bid, pick trump or play.
  - **A game that has not started waits on nobody.** A game waiting for a ready mark, or for its host to press Start, is not in the list. Counting those was decided first and reversed: the list is for games in play.
- The waiting marker is per seat (a `waiting_since` on `game_seats`), written with the instant the wait began. The instant is passed to the query and not read from the database's clock, because it orders the list.

**Why:** v2's server said only "something changed" and left the browser to work out the answer, which took about 420 lines of client code and 950 lines of tests and was still not correct: a failed refetch froze the button until the page was reloaded, other tabs and devices never learned that a turn had ended, and leaving or deleting a game notified nobody.

---

## AI players

### D-30 — AI players: a shared toolkit

- Build the AI players on one shared toolkit holding the calculations they all need: how many tricks a hand is worth, which cards are still out, who is void in which suit, how likely a card is to win, how to choose trump.
- Design the toolkit and the players afresh. v2's players are not a foundation: `v2-reference/v2-behaviour-ai.md` is read only for ideas worth keeping and mistakes to avoid. Keep one copy of each calculation.
- **Work from chances, not card-value tables.** The toolkit holds what a seat knows for certain (cards gone, seats that have shown out of a suit) and derives the chance that an unseen card is in a hand that can use it. Most of the deck is undealt in a small round, and the chances account for it.
- **Bid, choose trump and play for the best score to expect, the bonus included**, from the chance of each number of tricks, not from an expected number of tricks.
  - A bid is judged twice: as the bid that wins the choice of trump, and as a bid under a trump someone else chooses. The two estimates of tricks are never merged. Their scores are weighed by the chance that the bid ends up highest, which depends on how many bid later, how many tricks are left unclaimed, and the size of the bid against the hand.
  - The choice of trump uses the same valuation as the bid.
- **Every piece of reasoning is a switch in one settings struct, and every number it uses is a field of it.** Put no constants inline in logic. A piece of reasoning gets a switch only while its worth is in doubt. The simulator compares any two configurations and knows nothing of the switches; a switch whose worth is settled either way is deleted, with its reasoning kept or removed.
- **Build one strongest player first**, with every idea that proves useful, and measure what each is worth. Only then look for up to three personalities that play differently and comparably well. Withhold no useful capability from one to make it different. If strength converges on one style, report that with the measured cost of any handicap, and leave the decision open.
- **No AI player targets an individual opponent.** A player counts only its own score while its bid can still be made. Once its bid is lost it may play so that as few opponents as possible make theirs, counting every opponent alike.
- Each decision works out a score for every legal choice and then takes the best, so the reasoning behind a move can be examined by calling the scoring on a recorded position. Nothing is stored for it.
- Make memory degradation a pure function over the engine's trick history and a seed, with no database access. The server and the simulator use the same view builder (D-14).
- Which personalities to build is still open (O-30 in `open-items.md`).

**Built in two parts** (D-51)

- **First, the player interface and one player that chooses at random** among the engine's legal actions. Storage, the API and the frontend are built against it.
- **Later:** the toolkit, the players, the difficulty levels and the simulator (D-31). A rule player built on the toolkit comes first; the medium and weak levels wait until a strong player with perfect memory exists.
- The AI package takes its randomness only from a seed it is given, so a game replays identically.
- The first deployment has the strong player and whichever personalities were kept (D-01), not the random player alone.

**Why:** v2's Strategic and Reckoner each carry their own near-identical copy of these helpers with slightly different constants, and there is no shared module. v2 loaded AI memory with a database query per trick on every decision.

### D-31 — AI players: difficulty, pace and the simulator

**Difficulty must be felt**

- Make card play in the shared toolkit depend on memory of the cards played: trumps remaining, higher cards still out, who has shown out of a suit. An AI that has forgotten these then makes real mistakes.
- Set the memory levels behind medium and weak by measurement in the simulator, so the three levels produce clearly different results (O-33 in `open-items.md`).
- Expect the strong level to play better than v2's AI players, because it counts cards.

**Pace**

- **AI players move instantly.** Add no artificial thinking delay; it would slow the game down.
- Each AI move is still its own transaction and its own update (D-32).

**The simulator**

Build it on the new engine, as a command-line program with no database. `simulator-design.md` holds the full design and its build order; `docs/simulator.md` describes what is built.

- Every move is made by the AI package's turn function, as the server's are. The simulator implements no rule and chooses nothing for a player.
- **A game is a pure function of the run's header and the game's number.** Each game's seed is derived from the run's seed, and decides the first dealer, the cards and every random choice of a player.
- **Seating follows a fixed cycle** through every different way to seat the four players, so that each holds every seat, and has every other to its left, to its right and opposite, equally often.
- **The record is a header and each game's final scores.** No action is stored: playing a game again recovers every one. The scores are kept to find games worth examining and to check that a game replays identically.
- Identical replay is promised under the same commit, Go version and processor type, which the header records. Players follow no arithmetic rule to extend that.
- Report results with a margin of error, on both the share of wins and the score. Winning is the aim; the score is the more sensitive stand-in.
- Two runs on one seed are the same games with one thing changed, and are compared game by game.
- Set a memory level per seat, so difficulty can be measured, once the memory function exists.

Judge changes to AI settings by simulator results, not by reading the code. No formal acceptance bar is set; when an AI player is good enough to release is a judgement made with the simulator's results in hand.

**Held until the simulator can judge it:** a player that samples deals of the unseen cards consistent with what is known for certain, plays each out with the rule player in every seat, and chooses by the results. It is one switch on top of the rule player, and is deleted if it shows no gain. It works to a fixed number of samples, never a time limit, so that a game still replays identically; the target is about 50 ms for a decision on one core.

**Measure against a varied pool.** Players are tuned and compared against a pool that includes crude players, not only copies of the candidate, and against an opponent tuned to beat the candidate. No record of human games exists; the first evidence about play against people comes from games on the live site.

**Why:** v2's AI players use only "exact card" and "suit" memories, ignore the vaguer levels and never count trumps, so weakening memory would cost them little. v2's simulator always used perfect memory, never rotated seats, always dealt first from seat 0, replayed the same game when given a seed, could not replay a game to recover its card plays, and gave no margin of error.

### D-32 — AI turns: one move per transaction, triggered by events

Run each AI move as its own transaction, after the preceding move has committed. Do not run AI moves inside a human's request.

The database always records that it is an AI's turn. Three events act on that fact; there is **no periodic sweep**.

1. **A move commits.** The instance that committed the move plays the AI's move immediately. On a transient database error the same task retries with backoff.
2. **A backend starts.** On startup, query once for the started games with an AI seat and attempt each. This recovers every game stranded by a crash, reboot, deploy or rolling restart.
   - The query does not work out whose turn it is: that is a rule of play (D-12). An attempt on a game where a human is to act does nothing.
   - The games are attempted one at a time, in the background, so that a start with many waiting does not take every pooled connection from players' calls.
3. **Someone opens the game.** When a `WatchGame` stream opens and an AI is to act, play it. AI players move instantly (D-31), so one found waiting is overdue. A stream looks only when it opens.

**How the instance knows:** the game service says with every change and every view whether the move now due is an AI's, from the state it has already loaded. Nothing is loaded to find out.

**Failures**

- Each attempt has three seconds of its own, as a unary call has (D-20).
- **An outage is retried until the instance stops:** a connection refused or lost, or an attempt that ran out of its time. The wait doubles from 100 ms to 5 seconds. Giving up was rejected: it would strand a game nobody is watching until the next restart, to save one attempt every 5 seconds.
- **Any other failure is a fault and is not retried.** It is logged, and the game waits for the next start or the next person to open it. Waiting does not cure a fault.

**No record of the games being played.** An instance does not track which games have a task running. Two tasks on one game are harmless, as two instances are, and a table of running games is in-process state (D-09) that would need care not to drop a trigger arriving as a task ends.

**A page may see part of a run of AI moves.** Several AI moves made within milliseconds reach a stream as one snapshot or several, by timing. Each is a committed state, and the version check (D-17) refuses any action based on a stale one. Committing a run in one transaction would prevent it and was rejected: it gives up one move per transaction. The page shows each snapshot as it arrives and adds no step between the cards: a delay on every trick would soon annoy, as a thinking delay would (D-31). The order of play shows in how the trick's cards are stacked (D-36). Look again if a run arriving at once proves confusing.

Duplicate attempts by two instances are harmless. An attempt carries no version (D-17): it takes the game's lock, loads the game, and makes the move of the AI player whose turn it then is, or does nothing if no AI is to act. The second attempt therefore never repeats the first one's move. Either it finds nothing to do, or it makes the next AI player's move, which was about to be made anyway.

**Why no sweep:** a query every few seconds, forever, is out of proportion to a failure that occurs around restarts. The startup check is the same query, run once.

**Known gap:** an instance is hard-killed and never replaced, and nobody opens the game. On a single host with automatic container restarts this does not arise. Graceful shutdown (D-21) finishes a pending AI move before an instance leaves, which narrows the gap further. If instances are ever removed abruptly at scale, turn the startup check into a periodic sweep.

**Engine guard:** validate every AI output in the engine. On an error, an illegal move or a panic, log it and play a legal fallback move. An AI fault must never fail a request or stall a game.

---

## Frontend

### D-33 — Frontend: reimplement cleanly; layout by what fits

**Principles**

- **The v2 frontend is a reference, not a source.** It grew organically. Reimplement it cleanly, as with the backend. `v2-reference/v2-behaviour-ui.md` records what v2 does so that nothing good is lost; copy none of its code across, but keep its look: its colours, felt and cards (D-05).
- Preserve what the layout achieves and the calculations behind it, and improve them. Do not preserve specific files or pixel values.
- Aim for a frontend that is clean, consistent and current best practice. Do each thing one way: one way to fetch, one way to show an error, one way to lay out.
- **v2's look and feel is the starting point for everything visual; each departure from it is agreed first.** Decided on 2026-12-11. A long time went into v2's look, and its faults were technical. Plan each part of the interface to look and behave as v2's did, written afresh, then propose improvements one at a time and build those agreed. The departures recorded in D-35 and D-36 were agreed this way and stand.

**Layout**

- **No fixed viewport breakpoints.** v2 switches arrangement at 640px and 1024px with smaller adjustments at 320, 380, 400 and 768px; these are guesses about the screen. This holds for every component, not the table alone: nothing changes at a set width or height, a component changes by the space it has, and smoothly where it can (confirmed on 2026-12-11).
- **Decide by the space a component has**, using container queries, not by the size of the window.
- **Derive every switch point from the content.** Each arrangement needs so many card widths across and down. Use the arrangement that allows the largest cards, and between equal sizes prefer the cross-shaped table, then the cross of the trick, then one row of the hand. The switch points therefore move if a size changes.
- **Use card width as the base unit** for gaps, seat sizes and the trick area. Scale sizes smoothly between a minimum and a maximum.
- **Put all of it in one pure layout function.** It takes the available width and height and the number of cards, and returns the arrangement to use and the card positions. It never measures what is on screen and feeds that back in; doing so caused jitter on mobile in v2. Start from v2's hand-fitting algorithm and improve it.
- **A hand too wide for one row is rebalanced into two,** as in v2: suits are paired across the rows so that the rows are even and neighbouring suits differ in colour, and a suit is cut in two only when no pairing of whole suits is even enough. A short or missing suit is common, so breaking a fixed order would often leave lopsided rows. One search over every pairing replaces v2's four steps.
- **The split is chosen once and remembered** until the hand fits in one row or a new round is dealt. While it has two rows, a played card leaves its row and no other card moves. Rebalancing after every card was rejected: suits would jump between rows during play. The layout function keeps nothing, so the hand's component remembers the split and passes the rows in.
- **Handle height as well as width**, including short screens and a phone turned sideways. v2 has no height rules.
- Keep the behaviours v2 achieves: the same kinds of arrangement, a fixed-height trick area, and a usable game down to very small screens.
- `docs/table-layout.md` is the specification of all of it.

**Other rules**

- Define colours, spacing and sizes once as named tokens. Use tokens for spacing and sizing as well as colour.
- **Write styles as plain CSS in CSS Modules, with the tokens as CSS custom properties,** and no styling library to begin with: container queries and custom properties are the platform's own, and nothing is added to the build. Look again once the table is built; a framework adopted then reads the same tokens, and only the components' styles are rewritten.
- Seat cards show the current round's bids as they are made, and nothing for seats yet to bid. v2 shows the previous round's bids throughout bidding.
- Show errors as decided in D-20. Leave no hard-coded English strings. The translation checks cover every part of the app, with no exemptions.
- **Two checks enforce that.** A test compares the message files: the same keys and placeholders in every locale, and a message for every error code. A lint rule kept in the repository refuses text written directly in a component, or given to an attribute a person reads or hears. Text put together in code and then shown is not seen by the rule, and is left to review.
- Keep components small and single-purpose. Avoid manual performance workarounds unless measured; v2 has 89.
- Reimplement the connection logic to the liveness rules (D-19), using v2's as a reference.

### D-34 — Frontend structure: routing, live state, optimistic moves, the game room

**Routing and data**

- Use TanStack Router for pages. It checks every route, parameter and link at compile time and is built for single-page apps.
- **Write the routes in code,** not as a folder of files that a plugin ties together. The app has about seven pages; the plugin would be one more dependency and its output a third kind of generated code to keep current. Both ways are checked alike at compile time.
- Use TanStack Query for ordinary request-and-response data only (history, settings, admin). Never use it to hold live game state.
- Both were confirmed against the package registry on 2026-12-08, when frontend work started: TanStack Router 1.171 and TanStack Query 5.108, each released that week and each accepting React 19; the router's Vite plugin accepts Vite 6 and later. The router was added at 1.170.46, the last release a week old then (D-45); the automatic updates take it on from there.
- Add TanStack Query in the change that first uses it, not before. Weigh Connect's bridge to it (`@connectrpc/connect-query`) then.

**Live state**

- One plain object per stream, created outside React, owns the connection and the latest state. Components subscribe to it.
- It follows D-19: apply an update if its version is higher. It takes its clock and transport as arguments, so it can be tested with fakes (D-39).

**Optimistic moves**

- Show a player's own move immediately, before the server confirms.
- **Keep server state and the pending action separate, and combine them only when drawing.** Server state is written only by updates from the server. The pending action is held beside it. What is drawn is server state with the pending action laid on top. Nothing is edited locally, so nothing is ever rolled back.
- Outcomes:
  - the server confirms: the new state already contains the move; drop the pending action;
  - the server refuses: drop the pending action and show the error; the card is back in the hand. A version conflict on a request repeated after a lost response is the exception: it shows nothing (D-20);
  - an older update arrives meanwhile: it replaces server state and the pending action is still laid on top;
  - the connection drops: keep the pending action visible as sending, and repeat it as it was first sent, with the same version (D-17).
- **Show only the player's own action, never its consequences.** Do not work out locally who won a trick or what phase comes next; wait for the server. The function that lays a pending action over a state contains no game rules.
- Apply the same to bids and trump choice.

**The game room**

- The app remains a single-page application, and a game keeps one address for its whole life.
- Behind that address, a small parent component looks at the game's phase and shows exactly one of three components: Setup (pregame), Table (bidding, trump choice, play) or Game Over (finished).
- Do not give the phases separate addresses. The phase is a fact held by the server, so the screen can never disagree with the game.
- Create the trick area once; the layout function arranges it (D-33).

**Why:** in v2 the connection was owned by a React component, and duplicate connections arose four different ways. Optimistic moves edited the browser's copy of the state directly, giving it two authors, which produced three bugs: a server update overwriting a pending move, a rollback restoring an out-of-date copy, and a played card not leaving the hand. One 991-line component held all three interfaces, and the trick area was created twice with one copy hidden.

### D-35 — The table: tricks, pauses, end of round, small screens

**Completed tricks**

- When a trick completes, highlight the winning card and the winner's seat for the duration of the pause. The server states the winner in the state (D-18); the interface works nothing out.
- The pause is controlled by three per-user settings:
  - **pause length**, stored and sent as whole milliseconds from 0 to 10000, defaulting to 2000; 0 means no pause anywhere. The page shows and takes it in seconds;
  - **pause between tricks**, a checkbox;
  - **pause at the end of a round**, a checkbox.
  The one length applies wherever a box is ticked. Both boxes are ticked by default.
- The player who leads next may play through the pause.
- **The end-of-round pause holds the round's last trick on the table.** v2 never paused there, so the last trick vanished as bidding appeared. The snapshot carries that trick for this (D-18).

**The pause is local and never holds up the game**

- The pause affects only what one player's browser shows. Other players and AI players carry on, so the server's state may run ahead of what a paused player is looking at.
- **Everything on screen reflects the moment being displayed, not the latest state received.** During a player's pause, do not show the game as waiting on them, even if the others have already played and it is now their turn. Turn indicators, the status line and highlighted cards follow the displayed moment and catch up when the pause ends. The one exception is "Pausing…": when the latest state names the viewer to act and they cannot play through, the hand's button reads "Pausing…" for the rest of the hold, to explain why the hand is not live when the others have already played. It goes when the hold ends, however it ends. Revised on 2026-12-11.
- Playing through the pause still works: the next leader may play without waiting. To make that possible their hand is live during the pause, as on any turn: the cards the latest state lists as playable are controls and the button reads "Play card". Nothing else prompts them: their seat is not marked to act and the status line stays on the held trick. Revised on 2026-12-11: a dead hand until the pause ends would remove playing through.
- **A pause ends early on a pointer press anywhere, on a key, or on the viewer's own move,** and the press or key still does what it was for. Tab and the modifier keys alone do not end it, nor does a key with Control, Alt or Meta down, so moving the focus, switching windows and browser shortcuts do not make the table jump. Revised on 2026-12-11: the pointer alone left a keyboard player no way to cut a pause short.
- The "Next Game" button and its count always leave out the game on screen (D-29), so the header never contradicts the table.

**End of round**

- During the end-of-round pause, mark each seat with whether that player made their bid and the points they scored in the round.
- No separate summary screen.

**Small screens**

- On narrow layouts, list seats in play order starting from the viewer, and mark the viewer's own seat. v2's order ran against play order with no marker.
- The round history must be usable at phone width. v2's history dialog needs about 836px.

### D-36 — Interface details changed from v2

`v2-reference/v2-behaviour-ui.md` §14 lists 41 behaviours in v2's interface that look accidental. Item numbers below refer to that list.

**The hand**

- Show the hand at full brightness during bidding and trump choice. Dim only cards that cannot be played, and only on the viewer's turn to play. (7)

**Seats and scores**

- Show the viewer the same way everywhere: their display name with a "you" marker beside it. (11)
- Key the scoreboard by seat, never by name. List seats in seat order starting from the viewer, so positions stay stable, and highlight the current leader. (28)

**The trick area**

- Keep two arrangements for trick cards: a cross, with each card in front of the seat that played it, and a single row in play order with name labels. **The trick follows the table:** the cross with the seats round the outside, where each card lies towards the seat that names its player; the row, with names, under stacked seats, where no card lies towards its seat. The layout function chooses the table as it chooses everything (D-33), but prefers the seats round the outside whenever their cards are at least 90% as large as the stacked table's, so that the stacked table appears only where the width is short; and the side column goes beside the table only if the table keeps its arrangement there and at least 90% of its cards' size. The row's cards are always less than a card's width apart, so they overlap and read as a pile, and each name is centred under its card. Decided on 2026-12-08: pairing the row with the cross of seats repeated the names and left the row spread out. (12)
- **Stack a trick's cards in the order played**, as v2 did: the first card played lies at the bottom and each later card on top of it, so that the last card played is the one fully visible. This is how a player reads the order of play. It applies to the current trick and to the "Last trick" panel. The layout function (D-33) returns the cards in play order with their place in the stack, and overlaps them in the cross enough for the stack to show. A completed trick lists its cards by seat and names its leader; play order is the seats from the leader round.
- **Keep v2's jitter in the cross:** each card is moved a few hundredths of its width, by an amount fixed for the round and trick. Without it the cards line up exactly and are hard to tell apart at a glance. The trick's box is sized for every card moved its furthest, so the jitter never changes the layout. A slight rotation of each card as well is worth trying once a table can be seen; the box leaves room for it.
- The "Last trick" panel follows the displayed moment (D-35). While a completed trick is held on the table, the panel still shows the trick before it, and changes when the table clears. (19)
- Spectators get the normal pause, with no "next leader" exception. **A trick is held only when the page was up to date and exactly one trick has completed since; a page further behind goes straight to the latest.** A seated player cannot fall more than the current trick behind, because the game waits for their card, but a spectator who watched another game for a while would find a replay of each missed trick a nuisance. **When a pause ends the page shows the latest, with no further pause,** even if a trick completed during it, which only a spectator can meet; holding that trick next would leave a spectator permanently behind a fast game. Revised on 2026-12-11: replaced showing each missed trick in order with only the latest given the full pause. (18)

**Controls and status**

- **The bid and trump controls are in a panel at the head of the side column, as in v2.** Decided on 2026-12-11, replacing the decision of 2026-12-08 that put them in the trick area so that they were always in view: the trick area is about 130 px square at the smallest cards, too small for them, and v2's panel is the look wanted (D-33). Where the column is below the table the panel is below the hand, as in v2; the bid field takes the focus when the viewer's turn comes, which brings it into view. Whether more is needed there is to be judged on a real phone. The panel is v2's, with these agreed differences: the viewer is named as everywhere else (11); the bids are listed from the viewer in the order of play (28); no toast on success (36); the suit tiles are in the order of the hand's suits; a bid out of range is never changed for the player, only flagged, where v2 silently moved it to the nearest allowed number; the pulse of a bid not sent honours reduced motion (D-37); and the badge says "Your turn" for the chooser of trumps, not the button's label (23). (14)
- **The side column is 320 px wide,** as in v2, when it is beside the table. Decided on 2026-12-11: it had been 240, set for the status and scores alone, and v2's panel needs the width.
- **A card is chosen and then played, as in v2's default.** A strip above the hand holds, as v2's header did, the hand's title, the button that plays the chosen card, and a note at the right. Decided on 2026-12-11, with these agreed differences:
  - v2's "Legal:" pill worked the suit to follow out in the page, which D-14 forbids. In its place the note reads "Any card" when the server lists every card of the hand as playable, so that a hand with nothing dimmed is known to be the server's answer, and is absent otherwise.
  - What the strip shows follows from its own width, not the window's (D-33): the button always, then the note, then the title.
  - From the keyboard, pressing the chosen card again plays it; by pointer it puts the card back, as in v2.
  - The button reads "Waiting for {name}" when it is not the viewer's turn, as in v2. This is the one place a control carries the status.
  - **Playing at one press, without confirming, is a setting** (D-01). It is built with the settings, and with it v2's status line under the hand's title ("Tap a legal card to play immediately", "Waiting for {name}"), which showed only in that mode.
- Status text says whose turn it is, in the same words in every phase. Never reuse a button label as a status. (23)
- **Where the status goes:** whose turn it is heads the side column's card, above the round, the dealer, the trump and the bids, in full, and the scores. The trick area shows the bids as a fraction and the trump as a symbol, in pills at its top corners, beside the cards when there is room and in a strip above them when not; the layout function decides which, as it decides everything. There is no status line above the table: it cost the cards height. Decided on 2026-12-08.

**Colour**

- Define card face and suit colours as theme tokens, and check suit-symbol contrast in every theme and scheme. v2 showed near-black symbols on dark tiles. (27, 39)
- Keep a white card face in every theme for now. The token allows this to change later. (39)

**Messages and errors**

- **Use exactly two floating surfaces, in the same corner, visible at every size:**
  - a toast for a one-off event, including a failed action; an error toast stays until dismissed and carries the copyable trace id (D-20);
  - a persistent indicator for a continuing condition such as reconnecting or the server being unavailable; it clears itself when the condition ends. (35, 37)
- **A stream's failure raises no toast.** The indicator reports it: a "Details" button unfolds the latest failure's message and its copyable trace id (D-20 rule 6), which change as each retry fails and go when the indicator clears. Decided on 2026-12-08: a toast would repeat the indicator, and a stream retrying for a minute would pile them up.
- Do not show an error box inside the page for live state. v2's sat below the table on small screens. A page that fails to load at all, for a reason waiting will not cure, shows its error in the page, with a retry button; while waiting may cure it, the page retries with the indicator (D-19). (37)
- Show no toast for a successful card, bid or trump choice. The move appearing on the table is the confirmation. (36)
- Confirm leaving a game with an in-app dialog, styled, translated and usable from the keyboard (D-37), not the browser's native box. (38)

**Game over**

- Compute game-over statistics from the stored bids and tricks (D-15), not backwards from scores. Drop "perfect rounds", which duplicates bid accuracy. (30)
- Take the number of rounds from the game; do not hard-code it. (31)

**Settings**

- Apply a changed setting immediately, in every open tab. Settings arrive on the user stream (D-08). (41)

**Items needing no separate decision**

- Faults and duplication in v2's layout code, replaced by the single layout function (D-33): 1, 2, 3, 5, 6, 8, 20.
- Already decided: 4 (D-37); 9, 10, 15, 16, 29 (D-35); 17, 24, 33 (D-33); 25, 26 (D-14).
- Code faults, stale message keys and document mismatches with no behaviour to choose: 13, 21, 22, 32, 34, 40.

### D-37 — Accessibility baseline

1. Honour the system's reduced-motion setting: replace movement with simple appearance.
2. Make keyboard focus order match the order on screen.
3. Make it possible to play a card and make a bid using the keyboard alone.

A full audit against accessibility standards and screen-reader testing are not in scope for the first version.

**Why:** v2 had no reduced-motion handling and a tab order that differed from the visual order.

---

## Testing

### D-38 — Test isolation: hybrid, chosen explicitly per test

- Engine and AI tests touch no database.
- Run each query-level test in a transaction that is rolled back.
- Give each test whose code under test must really commit its own database, cloned from a migrated template. This covers one AI move per transaction, racing connections, anything that pushes on a stream, and sign-in flows.
- **The test command prepares the migrated database once, before any test runs,** using the same migration runner as production. No test creates the schema itself. v2 let every test process prepare the database and managed the resulting race with a lock, retries and backoff.
- Choose explicitly per test. The question is "does the code under test commit?"
- **Runs overlap on one server.** Several checkouts share the development Postgres, and nothing makes their runs take turns. Each run builds its own template and shared database, named from a fixed prefix, the checkout's slug and a random run name, and drops them as it exits. A cleanup command drops what a killed run leaves, by age, and a cap limits how many one checkout holds. No command drops a database whose whole name is not of that form. No test reads the server's own tables without narrowing the query to its own database or session.
- The development server allows more connections than the stock image does, set in the development compose file only: overlapping runs need them. Production keeps the stock setting (D-47).
- The development server does not wait for the disk to confirm a write (`fsync` and `synchronous_commit` off), set in the development compose file only. No test depends on surviving a crash of the machine, and a drive that pauses under an integration run's flushes stalled every connection for seconds. Production keeps the stock settings.
- Keep test plumbing out of production code paths.

### D-39 — Time and network-fault testing

- **Go side:** use `testing/synctest` with in-memory connections, so tests can stall or drop the transport and advance a fake clock with no sleeps.
- **Browser side:** write the connection logic as a plain class that takes its clock and transport as arguments. Tests pass fakes that can drop, delay or go silent. Do not patch global timers.
- **Add a small number of real-browser tests** (Playwright, with the network switched off and on) as a final check. Cut the network path itself, by pausing the proxy's container or detaching it from its network. Chromium's offline emulation is no use: it fails new requests but leaves open streams receiving.
- **Never assert on real intervals.** In the spike (D-07) a timer inside Docker fired more than a second early about once a minute, with the proxy and the browser out of the path.
- A single simulated clock spanning the Go server and a real browser is not practical. Test each side deterministically against the same scenario list.
- Start the scenario list from the v2 failures: dead-but-open connection, long outage, reconnect while it is the user's turn, move made while offline, update missed during reconnect.

### D-40 — The engine's specification and tests

1. **The rules document is the specification.** Carry over v2's `docs/game-rules.md`. Any rule change starts there.
2. **Port v2's single-step properties** (bids and tricks) as a starting point. Run the default number of cases set for all property tests (`docs/testing.md`), which builds coverage over many runs; v2 ran 8. Drop the three that only test their own generators. Check follow-suit against the engine's own rule, not a copy in the test.
3. **Add whole-game properties.** Generate random legal games from start to finish, by choosing at random from the engine's legal actions, and check for every game:
   - it finishes after exactly 26 rounds with the correct hand sizes;
   - in every round, tricks won add up to the hand size;
   - final scores equal a recomputation written independently of the engine's scoring code;
   - no accepted bid broke the dealer restriction or the zero-bid limit;
   - every action offered as legal is accepted, and every action not offered is refused;
   - replaying the recorded actions from the seed reproduces the same game exactly.
4. **Add a few hand-written example games** that document what the rules mean, such as a dealer forced off a preferred bid and a game ending in a tie.

**Why:** v2 had 18 properties, all about a single bid or trick, and none that played a whole game or tested the end of one. Its latent bug in who leads the first trick sat in a transition that no test covered. The replay property also proves the storage rule: if the facts always rebuild the same state, storing only facts is safe (D-15).

### D-41 — Required tests and the v2 scenario checklist

**Required tests**

These are mandatory:

1. the whole-game properties (D-40);
2. the hidden-information property (D-14);
3. two connections racing to move in the same game, proving exactly one succeeds;
4. the disconnect-and-resync scenarios (D-39);
5. pregame lifecycle tests: join, leave, rejoin, ready, start, host transfer, AI seats;
6. one complete game against AI players in a real browser, run against two backend instances (D-09), built with the game room (step 7 of D-51);
7. a move made through one backend instance arriving on a stream held by another (D-09), built with the streams (step 6).

**Using the v2 scenario checklist**

- Treat `v2-reference/v2-test-scenarios.md` as the list to port from.
- As each area is built, go through its section and for every line either write the test or record why it no longer applies, so that dropping a v2 test is a decision and not an oversight.
- Start with engine rules, error codes, sign-up and admin rules, version handling, and waiting-games ordering.

**Why:** v2 had no whole-game property, no hidden-information assertion, no concurrent race, no disconnect-and-resync sequence, no tests of the pregame and no browser tests.

### D-42 — Frontend tests: fake only the server

- Test things on screen using the real components, the real helpers, the real state object and the real connection code. Replace only the server, at the network boundary.
- Write each test as a player's experience: the server sends a state, the player acts, the server receives the action, the server replies, the screen shows the result.
- Build one fake server for tests that speaks the real protocol, including the streams. A test tells it what to send and can ask what it received. Share the generated protobuf types with it so it cannot send something the real server never would.
- **Build it on Connect's in-memory transport:** a test writes the server's side as handlers of the generated services, and the app is handed that transport in place of the network's. Intercepting `fetch` was rejected: the tests would have to build Connect's framing of streams and errors by hand. Connect's own encoding over HTTP is then left to the real-browser tests.
- **The fake is typed but not ruled:** nothing stops a test sending a state the real server never produces. Consider having the Go side write real snapshots to files for these tests when the table is built.
- Use the same fake to go silent, drop a stream or send an old version on command, for the connection scenarios (D-39).
- Test pure calculations directly and alone: the layout function (D-33), and the function that lays a pending move over a state (D-34).
- Keep a small number of real-browser tests against the real backend (D-41) to prove the two halves agree.

**Why:** v2's tests replaced a component's own helpers with stand-ins in 67 places. Each piece was tested in isolation and nothing tested that the pieces worked together, so tests could pass while a feature was broken, and fail when code was reorganised without any change in behaviour.

---

## Process and operations

### D-43 — Repository layout and generated code

Keep everything in one repository.

| Folder | Contents |
|---|---|
| `cmd/` | The programs: server, simulator, migration runner |
| `internal/` | Go packages: engine, AI, storage, game service, API handlers, auth |
| `proto/` | The API definitions |
| `web/` | The frontend |
| `deploy/` | Container and Caddy configuration |
| `docs/` | Documentation |

**Generated code**

- Commit all generated code, Go and TypeScript, under one rule. The TypeScript generated from the API definitions is added with the frontend (step 7 of D-51), when something uses it; until then only Go is generated from them.
- Keep each generator's header on every generated file: Go's conventional `// Code generated ... DO NOT EDIT.`, which Go's tools recognise, and the TypeScript generator's `// @generated by protoc-gen-es`, which it does not let be changed. Nothing in the TypeScript tools reads either; the folder is kept out of lint and formatting by name.
- Mark the generated folders in `.gitattributes` so they are collapsed in pull requests.
- Fail CI when committed generated code is out of date (D-46).

**Why:** a fresh checkout builds with only the language toolchains, and a change to generated code is visible in review. This is the norm for Go; applying it to TypeScript as well avoids having two rules.

### D-44 — Task runner, toolchains and environment

- **Task runner:** use `just` as a lightweight menu of short named commands such as `just dev` and `just generate`. A task with real logic is a script, and `just` only calls it. CI calls the same commands and scripts, so local and CI runs cannot drift apart.
- **Tests:** `scripts/test` is the one entry point for running tests, used by people, agents and CI. `just test` only forwards to it. Revisit if this split works badly.
- **Development processes:** `just dev` starts everything in the foreground from one script, `scripts/dev`, with no separate process manager. It starts Postgres if it is not running and applies the schema, then runs the backend (D-09), the fake identity provider and the frontend dev server, and stops those three together. Postgres runs in Docker and is left running, since every checkout shares it; the others run directly on the host.
- **No Caddy in development.** The Vite dev server proxies `/api` to the backend (D-10). Caddy runs only in staging and production. Staging is the whole stack in Docker on the development machine, from the production images and on Docker Swarm as production is, started by the command that runs the production stack locally (D-47), so Caddy's configuration is exercised there before it reaches production.
- **Toolchain versions:** pin them in the repository. Go pins itself in `go.mod`; pin the code generators there too with Go's `tool` directive. Pin Node in `.nvmrc`, and `pnpm` in the `packageManager` field of `web/package.json`.
- **`golangci-lint` is the exception to the `tool` directive.** Pin its version in `.golangci-lint-version` and install the released binary; `scripts/lint` refuses to run any other version, and CI reads the same file. Its maintainers do not support installing it as a Go tool: its several hundred dependencies would join the project's in `go.mod`.
- **Buf is a second exception.** Pin its version in `.buf-version`; `scripts/lint` and `scripts/generate` refuse to run any other, and CI installs the version the file names. As a Go tool its container, registry and network libraries would join the project's in `go.mod`, where the vulnerability check would report advisories against code the server never runs. The two generator plugins it runs are small and are pinned with the `tool` directive.
- **Environment:** load it automatically from a git-ignored `.env` file in development. Commit an example file. Staging and production have no env file: their settings are in the stack's files and their credentials in Swarm's secret store (D-47).
- **Database URL:** one complete URL per role, not assembled from parts.
- **Configuration:** read and validate it once at start-up. Refuse to start on anything missing or malformed.

**Status:** the task runner, the test entry point and the version pins are built as described. `just` loads `.env`, and `internal/config` reads and checks the server's settings. The migration runner reads its one setting, the database URL, for itself: it is a separate program that will connect as a different role (D-47). `just dev` is built; the staging stack is still to come, with the API step (D-51).

### D-45 — Dependency policy

- One library per concern.
- Prefer the standard library. Adding a dependency needs a reason.
- No pre-release libraries on the sign-in path.
- Automate update pull requests, grouped weekly, one group each for Go modules, frontend packages and GitHub Actions. Propose a release only once it is a week old. The `golangci-lint` version file and the Node major version are not covered; update them by hand.
- Run a vulnerability check in CI: `govulncheck` for Go and the package manager's audit for the frontend. A finding blocks merging. Audit the frontend's production dependencies only: advisories against development tools do not reach users.
- Refer to each GitHub Action by exact commit, with its version in a comment. A version tag can be moved to different code; a commit cannot.

### D-46 — Continuous integration from the first commit

Set up CI before any feature code. v2 had none; its only gate was a local hook that did not run tests.

**Run on every change**

- Formatting and lint, for Go and for the frontend.
- Go tests against a real Postgres.
- Frontend tests and type checking.
- Protobuf lint, and a check for changes that would break existing clients. Once the backend refuses pages that are too old (stage three of D-47), a change that overrides this check raises the compatibility number in the same pull request.
- From stage three of D-47: a check that a migration removes nothing the deployed version's queries still use.
- A check that generated code is current.
- A build of the production images (D-47). It is published nowhere until deployment is automatic (step 10 of D-51).
- The translation checks.
- A check that every path named in the agent documentation exists.
- A check that no plan file is tracked. A plan is committed on its task's branch and removed in the commit that goes up for the pull request.

**Adding the checks**

- Wire each check in the change that introduces what it checks. Do not add placeholder content to make a check run.
- The skeleton (D-51) wires the Go checks, the agent-documentation path check, the vulnerability checks (D-45), and the frontend checks against an empty frontend project that it creates.
- CI runs `scripts/lint`, `scripts/generate --check`, `scripts/test` and `scripts/vuln`, the same entry points used locally (D-44). It alone runs `scripts/check-no-plans`: locally a plan is expected to be there.
- Not yet wired; delete each line when its check is added:
  - the production image build;
  - the translation checks.

**Working rules**

- Protect the main branch. Protection requires the checks to pass and blocks direct pushes. It requires no reviewer, because the repository has one maintainer; the maintainer's review of the change is the human check.
- Land every change through a pull request, including changes written by agents.
- The maintainer reviews a change before it is committed, as a diff in the working tree. Once it is approved, the agent commits it, opens the pull request, watches the checks with the GitHub command-line tool, and merges by squash once they pass.
- A check that fails after approval is fixed and merged without a second review only if the fix changes no behaviour. Any other fix returns to the working tree for review.
- These rules start when CI exists. Until then, changes merge directly.

**Repository settings**

These live on GitHub, not in the repository's files:

- A ruleset on the main branch requires a pull request with no approving review, requires the `checks` and `vulnerabilities` jobs to pass, and blocks force pushes and deletion. Nobody is exempt, the owner included; in an emergency, disable the ruleset and enable it again afterwards.
- A branch must be up to date with the main branch before merging. Streams of work run in parallel, and two changes that each pass the checks can fail together; this makes the checks run on the combination.
- Squash is the only merge method. A branch is deleted when its pull request merges.

**Why:** nothing reaches the main branch without passing the checks, and each change has a reviewable record. The cost is one extra step when working alone.

### D-47 — Deployment

**Three stages**

Build deployment in three stages. Each works before the next begins (D-51).

1. **Deploy by hand** (step 9). One backend. A script run on the host builds and deploys the version it is told to. The first version goes live this way.
2. **Deploy automatically** (step 10). A version chosen for release reaches production with no command run on the host. Still one backend, so each deploy still causes a brief reconnect.
3. **Rolling updates** (step 11). A deploy replaces the backend without interrupting anyone.

Stages two and three are more than the project needs; they are built to learn how they work (see the goals).

**Build stage one so that the later stages add to it and replace little.** The scaling rules (D-09) and graceful shutdown (D-21) are followed from the start. Images are tagged by commit, one command builds them, migrations are a separate step, and the frontend files are published to a volume; all four are what the later stages build on. Do not build any part of stage two or three early. **Docker Swarm is the one exception** (below): staging and production run on it from stage one, so that stage three configures what is already there and replaces nothing.

The sections from "Building" to "Publishing the frontend" describe stage one. Decided on 2026-12-12: Swarm from stage one, the version as the name of a tag, a rollback as a new release, and the nudge of stage two.

**Building**

- **One command builds the images.** A `just` command builds them from a clean, committed checkout and tags each with the exact commit. It refuses to run with uncommitted changes. No image is ever tagged only "latest".
- **The deploy script on the host runs that command,** then the migration step, then restarts the backends (D-09), then publishes the frontend. It is given a version tag and deploys that tag's commit. Go and Vite builds are light enough for the host.
- **CI runs the same build on every change and, in this stage, publishes nothing** (D-46), so a broken build is found before a deploy.
- Keep the previous images on the host.
- **A rollback is a new release on the earlier commit.** Give that commit a new version tag and deploy it as any other.
  - The deploy script compares its target with the commit that is running. When the target is an ancestor of it, the script reverses its order: the frontend first, then the backends.
  - It goes one deploy back only, and the database is never rolled back (stage three).
- **A second command runs the whole production stack locally** from the same images, as a check before deploying.
- **The version is the name of a git tag and lives nowhere else.** No file in the repository holds it and no build is given it.
  - Tags are date-based: `v2027.3.1` is the first release of March 2027 and `v2027.3.2` the second. `v2027.3.1-rc.1` is a candidate, for staging.
  - Every deploy has a tag, from stage one: tag the commit, then run the deploy script on the host, naming the tag. Stage two changes only what starts the script.
- **Each backend knows its commit, and not its version.** The build stamps the commit into the Go binary, and a public endpoint returns it, so a deploy can be confirmed from outside. The version cannot be stamped: from stage two the images are built when a change merges, before any tag names that commit, and are never built again. In stage two the host reads the endpoint to learn which commit is running. The commit is not secret: the repository is public.

**Images and containers**

- **Containers in production:** Caddy, the backend (D-09), Postgres, and two one-shot steps: the migration runner and the frontend publish step. Only Caddy publishes ports; the others are reachable only on the private container network.
- **Backend image:** a multi-stage build that leaves a static Go binary in a minimal base image with no shell or package manager, running as a non-root user. The same image carries the server and the migration runner.
- **Every container runs as a non-root user** where its image allows it, not only the backend. Check Caddy, Postgres and the one-shot steps when they are built, and record any that cannot, with the reason.
- **Caddy image:** the custom build (D-06). It holds no frontend files.
- **Frontend image:** the built frontend files and the means to copy them. It runs only as the publish step.
- **Postgres:** the stock official image, pinned to a version, with no changes (D-49). Give it a health check. In a stack no service waits for another (below), so it is the deploy script that puts the migration and the backends after it. Production has no test database.
- **Define each service once.** Staging and production share one stack definition, with a small file for each that holds only its differences. Development keeps Compose and `.env` (D-44).
- **Give each container only the variables it needs** (D-44).
- **Two database roles.** An owner role changes the schema and is used only by the migration runner. The backend connects as a restricted role and never holds the owner's credentials.

**Docker Swarm**

- **Staging and production run as a Swarm stack on one node, from stage one.** Swarm performs the rolling update of stage three itself. Adopting it only then would replace the stack that the first version went live on.
- **Condition, met on 2026-12-13 but for one check on production:** a spike had to answer three questions, with Compose as the fallback. Its findings are in `docs/setup/deployment-stream.md`, and its files on the unmerged branch `spike-swarm`.
  - The one-shot steps (the migration and the frontend publish) work as Swarm jobs that run again on each deploy and whose result a script can wait for. Passed.
  - Streams during a rolling update: with the backends updated start-first, every stream moved to a ready task within about 20 ms of the stop signal, no call failed, and none reached a task after its stop signal, with Caddy pointed at the service's name. Passed.
  - Whether Caddy, with its ports published in host mode, sees callers' addresses, which the rate limits key on (D-21), cannot be shown on the development machine, whose Docker Desktop hides them. It is the first check on production. If it fails there, Caddy runs outside Swarm, in front of the stack; Swarm stays.
- **The deploy script holds the order of a deploy:** migrate, update the backends, publish the frontend. A stack file ignores `depends_on`, and a stack deploy runs every job in the stack beside its services' updates, so the stack cannot express it. Each one-shot step is therefore a stack of its own, deployed by the script, which waits for the job's result.
- **Credentials live in Swarm's secret store.** A container reads each from a file named by a variable ending in `_FILE`, so `docker inspect` shows no value. Other settings stay plain variables.
- **Keep a copy of every credential off the host,** in a password manager. Swarm holds the only other one.
- **The host is under this project's control.** It is not a shared machine in someone else's care, so turning Swarm on, which changes the Docker daemon for everything on the host, is this project's choice. Keep what the project asks of the host light all the same, and have a deploy touch only this project's containers: good practice on any host.

**Migrations**

- **Run migrations as an explicit step** before the backends restart, never implicitly at backend start-up. A migration that fails then does so before any instance has restarted. A backend that finds migrations missing exits (D-18).
- The step is automatic: it is part of the deploy script, not something to remember.
- Leave locking to `goose` (D-16). Write no lock, retry or backoff code.
- Before go-live the schema is a single file edited in place (D-16), so on a deployed environment this step means recreating the database whenever the schema has changed.

**Publishing the frontend**

- **Caddy serves the frontend files from a Docker volume,** mounted read-only. The deploy writes nothing to the host's own filesystem.
- **A one-shot publish step is the volume's only writer.** It runs from the frontend image with the volume mounted: it copies the new files in, replaces `index.html` last, removes old assets, and exits. If it fails part-way, the previous page is still being served and its files are still there.
- **Files accumulate.** Each build names its assets by a hash of their contents, so new files sit beside old ones and replace none. A page loaded before a deploy can still fetch its own files afterwards.
- **Everything a page depends on gets a hashed name.** Import it through the build. A file in Vite's `public` folder keeps one name in every build, so each publish overwrites it and an older page receives the newer copy. Put there only what is safe to share across every build, such as the favicon; never card images or translations.
- **The publish step always copies explicitly.** Docker fills an empty volume from an image once, when the volume is first mounted, and never updates it.
- **The volume holds nothing that cannot be rebuilt.** If it is damaged or in doubt, remove it and run the publish step again; pages loaded from an earlier build then need a reload. It needs no backup, and it is not state (D-09).
- **The publish step runs last in a deploy,** after the backends have restarted, so a newly loaded page is not answered by a backend older than itself. In a rollback it runs first, for the same reason.
- **Caching:** `index.html` is never cached. Hashed assets are cached for a long time.
- **A request for an asset that does not exist answers 404,** not the fallback to the app page (D-06).
- **Remove a build's files once it has been replaced for 30 days.**
  - Count from the publishing of the build that replaced it, not from its own. Otherwise a build that had been current for two months would lose its files at the next deploy, under pages loaded that morning.
  - Never remove the current build's files, however old.
  - Builds share files: one whose contents did not change keeps its name. Remove a file only when no kept build lists it.
  - The publish step records in the volume each build's file list and when it was replaced. Nothing else holds this, and it is rebuilt with the volume.
- **A missing file is harmless.** A page that asks for one of its own files and gets 404 shows a screen asking the user to reload. That screen is part of the page's main file, never fetched on demand, or it could itself be missing.
  - The 30 days are therefore a courtesy, not a guarantee, and the exact figure matters little.
  - Removing a build's files when it falls below the compatibility number (stage three) was considered and rejected. It is safe, but that number rarely moves, so the age rule is needed regardless and a second rule would add little.

**Why a volume:** with the files in the Caddy image, every frontend change would replace Caddy and drop every connection, and a page loaded before the deploy could no longer fetch its own files. One directory per build, switched by a symbolic link, was considered and rejected: the switch hides the earlier build's files from pages still using them unless a further rule keeps them reachable, and accumulating needs no such rule. The volume is built in stage one so that frontend delivery is built once.

**Why:** rolling back becomes "run the previous image". v2 tagged images only "latest", so there was nothing to roll back to; the fault was the missing tags, not where the images were built. v2's development and production compose files were separate copies and had drifted: they created the database with different collations. Its backend container was given the Postgres superuser and owner passwords. Every worker, and every test process, ran the migrations at start-up, which took about 1,000 lines of supporting code to make safe.

**Stage two: automatic deployment**

- **CI publishes; the host fetches.** Once a merge to the main branch has passed its checks, CI pushes its images to GitHub's container registry, tagged by commit. The host pulls them. Nothing outside the host holds a credential that can change production, and the one call the host accepts from outside can only ask it to look (below).
- **The images are public.** The repository is public and an image holds no secret, so the host needs no registry credential.
- **Publishing is not deploying.** A deploy is requested by publishing a GitHub release, which makes the version tag (stage one). CI then points the registry's `production` tag at the images already published for that commit. It rebuilds nothing, so what runs is what was tested. CI refuses a version tag on a commit that has no published images.
- **The host follows `production` and nothing else.** A merge that is not tagged, a change to documents included, deploys nothing.
- Deploying on every merge was the first intent and is deferred. It would be a small change in CI: move `production` on each merge. Make it only once deploys by tag have proved reliable.
- **A small deployer on the host starts the deploy, when nudged.** It looks up the commit `production` names, and if that is not the commit running, checks that commit out and runs its deploy script. It runs one deploy at a time.
  - It does not poll on a schedule. It looks when it is called, and once when it starts, which covers a call that came while it was down.
  - **The release job nudges it.** The CI job that moved `production` then calls the host with "check now". The call names no commit and its content is ignored: the host learns what to deploy from the registry alone.
  - The address it calls sits behind Caddy on one path and is rate limited.
- **The same job confirms the deploy.** It watches the public version endpoint (stage one) and fails if the new commit does not appear within a few minutes. A failed deploy therefore reaches a person as a failed release job.
- **The deployer touches only this project's containers,** though the host is the project's own (above).
- Keep the migration step and the order of a deploy from stage one. What changes is what starts them, and that the images are pulled, not built.
- **Keep the build command and the deploy script usable by hand,** for building images on the host and for when the automation is broken.
- **A rollback is a release like any other** (stage one): publish a new release on the earlier commit. Nothing is rolled back by hand unless the automation is broken. Then `production` must be moved back too: the deployer looks when it starts, and would deploy the fault again.
- **A deploy that fails stops and is reported.** It does not leave production silently on the old version or half updated: the release job fails (above). It does not roll back and does not try that commit again by itself. Reconsider if failures prove frequent.
- A deploy happens when a version is tagged, whoever is playing. With one backend that is a brief reconnect each time (D-09), accepted until stage three.
- **Not decided:** what the "check now" listener is (O-31 in `open-items.md`).

**Why not an existing updater:** Watchtower and tools like it replace a running container when its image changes. They do not run a deploy in order: the migration and publish steps are one-shot steps they never see. The order of a deploy and stopping on failure are in the stage-one deploy script whatever starts it, so what stage two writes is only the trigger.

**Why a nudge, and why it is safe:** looking on a schedule was the first design. With a call the deploy starts at once, so the release job can wait for it and report its failure. Having CI deploy over a connection to the host, or run on the host, stays rejected: the first gives CI a credential that can change production; the second runs whatever a workflow says on the production host, from a public repository. "Check now" is neither. It carries no credential and no instruction, so the inbound connection to a home address (D-06) gives a caller nothing but the power to make the host look, and the rate limit bounds that.

**Stage three: rolling updates**

- **With Swarm in place from stage one, this stage is configuration and proof.** Swarm's rolling update performs the switch described next; the spike bore it out.
- A deploy starts a backend on the new version and waits for it to report ready before the old one is told to stop. The old one shuts down gracefully (D-21), and its streams reconnect to the new one at once.
- Two backend instances therefore run at the same time, at least during a deploy. Caddy spreads calls across them and sends none to an instance that is not yet ready or is stopping. This is where production first relies on the scaling rules (D-09).
- **Old and new backends share one database during a deploy.** A migration must leave the schema usable by the version still running. The same holds for anything else both versions read.
- **A migration removes a column or table only when the backend of the previous deploy had already stopped reading and writing it.** Adding is always safe; removing waits one deploy. All migrations still run before the backends, as in stage one.
  - Only backends matter to this rule. A page never sees the schema; it sees the API, and the backend answers from whatever schema it has.
  - At most two backend versions ever run together, and only for the length of a deploy. Pages are different: a tab can stay open for days.
  - CI checks the rule (D-46): it compiles the deployed version's queries against the changed schema with `sqlc` (D-16) and fails if any no longer compiles. The previous deploy is the commit `production` names, not the main branch: several merges may wait between two deploys (stage two), so the check takes its queries from the newest version tag. No database runs and no earlier backend is built. Confirm when building it that `sqlc` can take its queries from one commit and its schema from another (O-37 in `open-items.md`).
  - The check cannot see a column that keeps its name and changes its meaning. That rests on review.
  - Take a backup (D-48) immediately before a migration that removes anything. It guards against a mistaken removal. It is not a way to roll back: restoring it loses every game played since.
- **A page is never newer than a backend that may answer it.** The frontend is published only once every backend is on the new version. A rollback goes the other way: the frontend first, then the backends.
- **A page older than the backend works by default.** The check for protobuf changes that would break existing clients (D-46) keeps every page ever published working, across any number of deploys. That check sees the shape of the API, not its meaning: a field that keeps its shape and changes what it means is caught only in review.
- **The backend refuses a page that is too old, for the rare change that must break older pages.**
  - One compatibility number, a whole number, is kept in one place in the repository and built into both the page and the backend.
  - Each page sends its number with every call, streams included. A backend refuses a call whose number is lower than its own with `CLIENT_TOO_OLD` (D-20), and the page shows the screen asking the user to reload (stage one).
  - The number does not move with each deploy. A change that must break older pages adds one to it in the same pull request (D-46). That one edit marks every page built from then on as compatible and makes the new backend refuse the rest, so neither half can be forgotten.
  - It is built in, not a runtime setting. It states what that build can serve, so during a deploy each backend rightly enforces its own.
  - It is not the project's version (stage one), which is for people and names a release.
  - A window of "the current version and the one before" was considered and rejected: with a deploy on every merge it would turn away a tab a few hours old when nothing had broken.
  - Each page also sends its build id (below). Log both with each request (neither is personal data), so the effect of raising the number can be seen beforehand.
- **Tell an open page when a different one has been published.**
  - Each page carries a build id: the commit its frontend was built from. Nothing sets it by hand.
  - The publish step writes a small file holding the build id beside `index.html`, at the same moment.
  - The page fetches that file when a stream reconnects and when its tab regains focus. If the build id differs from its own, it shows a prompt to reload, which the user may dismiss. The page never reloads itself, so nobody is interrupted during a hand.
  - "Differs", not "is newer": after a rollback, pages loaded from the withdrawn build are prompted too. Build ids therefore need no order, which commits do not have.
  - The prompt is the everyday case, where the old page still works and the user may carry on. The refusal above is the rare case, where it cannot.
  - The build id comes from a file, not from a header on the backend's responses: the question is about the frontend, and a backend's answer would change back and forth during a deploy.
- **Rolling back is running the previous images,** frontend first, as a new release (stage one). The database stays as it is; no migration is ever reversed.
  - One deploy back always works: the removal rule means the previous backend depends on nothing the current schema lacks, and a backend accepts a schema newer than it expects (D-18).
  - Further back is not supported. Fix the fault and deploy forward.
  - The guarantee holds only while the removal rule is followed. Rehearsing each rollback against a copy of the database was considered and rejected as more machinery than the project warrants.
- **Prove it:** deploy while a game is in play and confirm that nobody is disconnected for longer than a stream takes to reconnect and that no move is lost.
- **Not decided:** whether two instances run all the time or only during a deploy, and whether to accept that replacing Caddy or Postgres interrupts every connection (O-32 in `open-items.md`).

**Why three stages:** each adds one new thing to something already working, so a fault has one place to be. A playable game in production comes first because nothing else is worth deploying carefully until it exists. Automatic deployment comes before rolling updates because a rolling update is a longer deploy procedure: building it by hand first would mean building it twice.

### D-48 — Backups

- Take a nightly dump of the database with `pg_dump`. Compress it, encrypt it, and upload it to object storage off the host.
- **Encrypt before upload,** with `age`, to a public key. The dump contains users' email addresses. The host holds only the public key, so it can make a backup and cannot read one; the private key is kept off the host.
- **Store the dumps in Cloudflare R2.** The job's key can only write to that one bucket. Check R2's free terms at step 9 (D-51); Backblaze B2 is the alternative.
- **Limit how many backups are kept.** A rule on the bucket deletes each dump after 30 days. Stored backups must never grow without bound.
- **The job is a short script of the project's own, in a small image,** not a ready-made backup image.
- **A missed run goes unnoticed for now: a known gap.** A backup job that stops silently is the main risk, and external monitoring is deferred (D-50). The script calls a heartbeat address after each success if one is set, and does nothing if none is, so monitoring can be added later without changing the job.
- **A script in `deploy/` restores a chosen dump** into a database. It is what restores in earnest, so the test below runs it rather than commands typed by hand.
- **Test one restore for real:** download a dump, load it into a scratch Postgres with that script, and check the row counts. Repeat after any change to the backup job or the script.
- Set this up as part of the first production deploy.

**Why:** finished games are kept indefinitely (D-26) and the database holds real accounts. v2 had no backups of any kind.

### D-49 — No TLS between backend and Postgres on one host

- Do not encrypt the connection between the backend and Postgres while both run on the same host's private container network. Do not carry over v2's private certificate authority, custom Postgres image or certificate scripts.
- **Require `sslmode=verify-full` whenever the database is on a different machine from any backend.** A managed database supplies the certificates. For a self-hosted one, give Postgres a single long-lived self-signed certificate that the backend trusts directly; no certificate authority is needed.

**Why:** on one host, anyone able to read traffic on the private network already has root and can read the database files directly, so encryption there protects nothing. The scaling rules (D-09) may later put backends on other machines; the second rule covers that.

### D-50 — Observability: logs first

**At the start**

- Structured logs, one line per request, carrying the trace id (D-21). Let the container runtime keep them, with a size limit.

**Deferred**

- **Error reporting to a service** (such as Sentry). Start with logs only. Reconsider once everything is working.
- **External monitoring:** an uptime check, and a receiver for the backup job's heartbeat (D-48). Until it exists, a backup job that stops goes unnoticed.
  - An uptime check would fetch the public version endpoint (D-47). `/healthz` and `/readyz` are private behind Caddy, so nothing outside can reach them.
- **Metrics and dashboards.** Wanted, and part of the scalability learning goal. Add them later; the first load test is the natural point.
  - The intended order, each working before the next: logs gathered by Alloy into Loki; then Prometheus with its default scrapes and the Postgres exporter; then tracing, carrying the trace id (D-21) into spans. Keep about six months of each.
  - The first alerts: the backend's response time, and open streams growing faster than signed-in users, which points to streams that are not being closed.
  - Each of these is an optional container. Production must run without them (see `deployment-stream.md`).

### D-51 — Build order

Each step ends with something that runs.

1. **Skeleton:** repository, CI and task runner (D-46, D-43, D-44), so every later step is checked.
2. **Streaming spike:** a throwaway Connect stream from browser through Caddy to Go. This is the condition attached to D-07. Done; the condition is met.
3. **Engine,** with its property tests. It depends on nothing.
4. **The AI player interface and a random player** (D-30). Enough for every later step to have AI seats that move.
5. **Storage and transactions:** schema, loader, the one-move transaction.
6. **API and auth:** RPCs, streams, sign-in, and the test of a stream across two instances (D-09).
7. **Frontend:** layout function first, then the game room, then the lobby and the rest. The complete game in a real browser against two instances (D-41) comes with the game room.
8. **AI players and simulator:** the toolkit, the three personalities and the difficulty levels (D-30, D-31). The personalities are chosen here.
9. **Deployment and backups** (D-47, D-48): one backend, on Docker Swarm, which a spike has confirmed but for one check on production, deployed by a script run on the host. The first version goes live at the end of this step.
10. **Automatic deployment** (D-47): a version tagged for release reaches production with no command run on the host. Still one backend.
11. **Rolling updates** (D-47, D-09): a second backend instance in production, and deploys that interrupt nobody. Swarm is already in place, so this is configuration and proof.

Steps 1 to 9 produce the working game. Steps 10 and 11 are learning goals (see the goals); neither starts until the step before it works in production.

**Accepted costs**

- From step 9 to step 11 every deploy briefly disconnects anyone playing. The liveness rules make this harmless (D-19).

- Nothing is playable in a browser until step 7. A thin end-to-end slice after step 3 was considered and rejected: it would build on an engine and API still in motion, and the spike in step 2 already covers the riskiest integration.
- From step 4 to step 8 the only AI player chooses at random, so games against it show that the game works, not how it plays.

**Why the AI players come after the frontend:** no step before them needs an AI that plays well, so building them first would only delay a playable game. Personalities must also be obviously different to a person (D-01), which the simulator cannot show; with the frontend built, candidates can be played against as well as measured.
