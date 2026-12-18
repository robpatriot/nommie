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
- **Architecture:** D-05 to D-09
- **Storage and transactions:** D-16
- **API and connections:** D-20
- **Game lifecycle and the lobby:** D-23 to D-29
- **AI players:** D-30 to D-32
- **Frontend:** D-33 to D-37
- **Testing:** D-41 to D-42
- **Process and operations:** D-44 to D-51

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
- **Treat automatic deployment and updates without downtime as learning goals too.** Both are more than a game for friends and family needs. They are built for the understanding they give, in stages, on public staging first (D-47, D-51).
- Everything remains open to discussion, including the capabilities listed above.

---

## Scope

### D-01 — Feature scope for the first version

**Keep as in v2**

- Lobby: create a game with a name, list joinable games, list the user's own games; join, leave, rejoin; ready-up, after which the host starts the game; the host can delete a game.
- Spectating. Any signed-in user may watch any game, since all games are public (D-02).
- The host adds and removes AI seats. A human who leaves mid-game is replaced by an AI and may rejoin.
- The full 26-round game with the current rules; score table and round history; last-trick display.
- Settings: theme (standard, high roller and oldtime, all offered), colour scheme, language, card-play confirmation, trick display pause.
- Five languages. The guide page.
- Admin page: search users, grant and revoke admin, audit log.
- Rate limiting and redaction of personal data from logs, with simpler implementations.
- The AI simulator, as a developer tool for choosing and tuning the AI players.

**Reduce**

- **AI players: Reckoner, the strong player, and three players ported from v2**: Strategic (named Strategist here), Tactician and Heuristic, all offered to hosts in new games. There is no limit on how many AI players there are, nor on how they play or how strong they are. Decided on 2026-12-14. Improve them further later, using the simulator.
- **AI difficulty: three fixed levels per AI seat** — strong, medium and weak — chosen independently of personality. Until the medium and weak levels are built, Reckoner, Strategist, Tactician and Heuristic are offered at strong only. Strong is the default and gives the AI perfect memory of the cards played; medium and weak degrade its memory. A host who changes nothing gets the personality at its best.
- **AI configuration:** drop the free-form per-game configuration overrides and the 0–100 memory level. Personality and difficulty are the only choices.
- **The AI package owns what a personality and a difficulty mean, and which exist.** The engine stores both for a seat as labels it never interprets; the server checks a host's choice against the AI package before it reaches the engine. A stored game may carry a label that has since been renamed or dropped, so the AI package must have a rule for a label it does not recognise: a game does not start while a seat holds a player that is not offered, and in a started game the default player plays such a seat.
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

**Still open** (`open-items.md`): the memory settings behind the medium and weak levels, which are set by measurement (D-31, O-33).

### D-02 — Private games: out of scope for now

Leave private games out of the first version. They may be added in a later update. All games are visible to every signed-in user, as in v2.

Who may view a game is decided in D-25; revisit it when private games are added.

---

## Architecture

### D-05 — No Next.js; a static single-page app

- Treat the v2 frontend as a reference, not a source. **Carry over none of its code, nor its translation files**: the code grew organically and is to be reimplemented cleanly (D-33), and the wording will change with the new interface. **Its look is kept:** the colour values of its themes, the felt of the table and the look of its cards are brought across, reimplemented as this frontend's tokens and styles. Decided on 2026-12-08, correcting an earlier rule that the colours too were left behind. Where a value of the light scheme fails contrast, it is darkened just enough to pass, and a test checks the pairs: a button's text is dark on the light orange accent, and the focus ring and muted text are darker than v2's (decided on 2026-12-09).

### D-06 — Caddy as the single front door

Use Caddy to terminate HTTPS, serve the static frontend files and forward `/api` to Go. Do **not** serve static files from Go. The choice of proxy may be revisited if a reason appears.

**Why Caddy serves the files:** each frontend build gives its files new names. During a rolling restart an old backend would not have the files the new page asks for. Caddy serves them from one place that holds the current build and the builds before it (D-47), so a page finds its files whichever backend answers its calls. The page also still loads while no backend is up, so the app can show "reconnecting". Compression, caching headers and the fallback to the app page are Caddy configuration, not Go code.

**A custom Caddy image, with two plugins**

- Production runs on a home connection with a changing address, and certificates come from Let's Encrypt by the Cloudflare DNS challenge. Keep v2's custom image with the Cloudflare DNS plugin.
- Add the dynamic DNS plugin (`caddy-dynamicdns`) to the same image, so Caddy also keeps the DNS record pointed at the current address. This replaces the separate updater process on the host. The record is DNS-only, not proxied.
- Retire the old updater only after the plugin has been seen to update the record. If the plugin proves unreliable, keep the updater.
- The image carries no frontend files. Caddy serves them from a volume that a deploy fills (D-47), so a frontend change does not replace Caddy.
- **Every environment runs the custom image,** local staging included, from one Caddyfile, so that the Caddy checked in CI is the one production runs. Development runs no Caddy (D-44). Decided on 2026-12-16.
  - The DNS challenge is a global option (`acme_dns`). Caddy asks Let's Encrypt only for a public name: for `localhost` it issues a certificate from its own authority, so on local staging the option is never used.
  - The dynamic DNS block would update the real record from any machine it runs on, so it is not in the shared Caddyfile. The Caddyfile `import`s a file that each environment supplies as a Swarm config: the block on public staging and production, and on local staging a file that holds only a comment, because Swarm refuses an empty config.

**Staging comes in two:** local staging, `https://localhost:8443` on the development machine, signing in through the fake identity provider, checked in CI on every change; and public staging, the same stack under a real name on port 443 with Google sign-in, a stack of its own.

### D-07 — Protobuf with Connect

**Not yet tested:** a browser other than Chromium, and a real mobile network. The second can only be tested once something is deployed (D-47).

### D-09 — Designed for horizontal scaling from the start

**Keeping it honest.** "The rules above" are those of record 25 in `docs/adr/`.

- **Build to the rules above from the first line of code, and run one backend instance until rolling updates are built** (step 11 of D-51). Production first goes live with a deploy started by hand (step 12).
- **The number of backend instances is one setting, honoured in every environment:** development, tests and production. It is one everywhere except in the tests below. From step 11 the default is still one, and two running all the time is supported and tested (D-47).
- While there is one instance, a deploy causes a brief reconnect for anyone playing, which the liveness rules make harmless. From step 11 a deploy replaces the backend without interrupting games (D-47).
- **Two tests set the count to two.** Both are built long before production has a second instance and run only in the test environment.
  - With the streams (step 6 of D-51): two instances share one database, and a move made through one arrives on a stream held by the other. It is a Go test and needs no browser.
  - With the game room (step 7): the complete game in a real browser (D-41), with a player on each instance. It runs against local staging (D-44), where Caddy spreads calls across the two; the Vite dev server sends to one backend only. It runs in `scripts/test e2e`, in CI's `staging` job, and tells the backends apart by `docker service logs`.
  - Until step 11 they are the only checks that the rules above still hold; a rule broken unnoticed would otherwise surface only then, in code finished long before.

---

## Storage and transactions

### D-16 — Database tooling: pgx + sqlc + goose

**One schema file until go-live**

- Build the migration infrastructure from the start: the migration runner, its task-runner command, the CI step and the deploy step (D-47). All of it runs for real.
- **Before go-live, keep the whole schema in a single migration file** (`0001_initial.sql`). Edit that file directly when the schema changes. Never add a second file.
- `sqlc` reads the same file, so the schema is defined in exactly one place.
- To apply a schema change, drop the database and recreate it from the file. No data matters before go-live.
- **An edited file does not update a database that has already applied it.** `goose` records that migration 1 has run and will not run it again. Any environment deployed before go-live must have its database wiped when the schema changes.
- **At go-live, freeze the file.** From then on migrations are append-only: every change is a new numbered file, and the edit-in-place rule no longer applies.

**Why:** before go-live a chain of migrations records only the history of design changes, which nobody needs. A single file keeps the schema readable in one place while still exercising the migration path that production will depend on.

---

## API and connections

### D-20 — Error handling

**Not yet built:** the code `CLIENT_TOO_OLD` and the screen that asks the user to reload, which come with rolling updates (D-47).

---

## Game lifecycle and the lobby

### D-23 — Pregame: taking a seat

Built; nothing remains of it.

### D-24 — Pregame: the host, and how games end early

**Deferred:** renaming a game after creation.

### D-25 — Leaving, rejoining and watching

**Deferred:** handing a seat to someone else; showing players a count of watchers, which can be derived from open streams without storing anything.

### D-26 — Finished games

Built.

**Deferred:** "play again with the same players".

### D-28 — The lobby's lists and the lobby stream

Built, with each entry showing the game's creation time.

Do not paginate the lobby lists until they are long enough to need it.

### D-29 — Waiting-games list pushed by the server

Built; nothing remains of it.

---

## AI players

### D-30 — AI players: shared facts, a judgement of their own

**Shared by every player** (decided on 2026-12-14, replacing a single shared library of every calculation the players need)

- **The framework**, in `internal/ai`: the player interface, the dispatch of a turn and the seed of each decision.
- **The facts a seat can know**, in the package `internal/ai/toolkit`: values every player would work out alike: the cards gone, the cards unseen in a suit or above a card, the seats proven void by a failure to follow, which card is winning the trick. One copy of each. The package holds only what this decision allows, never a calculation that judges; it is not the library of every calculation that was replaced.
- **Nothing that judges.** How a card or a hand is valued, the chance an unseen card is in some hand, the choice of trump, the bid and the card to play belong to each player. They are what makes one player different from another.
- A fact moves into the shared part when a second player needs it, never in advance. The same holds for a calculation that judges nothing, such as the count of ways to deal unseen cards.
- **Each player is a package of its own** under `internal/ai`, so that nothing of one player's judgement is visible to another.
- Make memory degradation a pure function over the engine's trick history and a seed, with no database access, applied to the shared facts, so that every player is weakened through the same memory. The server and the simulator use the same view builder.
- **No AI player targets an individual opponent.** A player counts only its own score while its bid can still be made. Once its bid is lost it may play so that as few opponents as possible make theirs, counting every opponent alike.
- The personalities are called Reckoner, Strategist, Tactician and Heuristic, and none of the names is translated. A name never says how the player plays.

**The players**

- **Port three v2 players, Strategic (named Strategist here), Tactician and Heuristic, by their behaviour,** as personalities of their own (D-01), each with its own judgement as in v2. They give Reckoner opponents other than itself, and hosts a different approach to play against. v2's Reckoner is not ported: it shares Strategic's play and lost to it.
- `v2-reference/v2-behaviour-ai.md` is read for ideas worth keeping and mistakes to avoid, and describes the players ported.

**Reckoner**

- **Make Reckoner as strong as it can be**, with every idea that proves useful, and measure what each is worth.
- **Work from chances, not card-value tables.** From the shared facts it derives the chance that an unseen card is in a hand that can use it. Most of the deck is undealt in a small round, and the chances account for it.
- **Bid, choose trump and play for the best score to expect, the bonus included**, from the chance of each number of tricks, not from an expected number of tricks.
  - A bid is judged twice: as the bid that wins the choice of trump, and as a bid under a trump someone else chooses. The two estimates of tricks are never merged. The bid takes the first score when no earlier bid equals or exceeds it, and the second otherwise. An estimate of the chance that a later bidder goes higher was measured, proved a guess that cost points, and was removed; it is to be rebuilt from measured frequencies of being outbid.
  - The choice of trump uses the same valuation as the bid.
- **Every piece of reasoning is a switch in one settings struct, and every number it uses is a field of it.** Put no constants inline in logic. A piece of reasoning gets a switch only while its worth is in doubt. The simulator compares any two configurations and knows nothing of the switches; a switch whose worth is settled either way is deleted, with its reasoning kept or removed.
- Each decision works out a score for every legal choice and then takes the best, so the reasoning behind a move can be examined by calling the scoring on a recorded position. Nothing is stored for it.

**Built in two parts** (D-51)

- **First, the player interface and one player that chooses at random** among the engine's legal actions. Storage, the API and the frontend are built against it.
- **Later:** the players, the difficulty levels and the simulator (D-31). Reckoner comes first; the medium and weak levels wait until a strong player with perfect memory exists.
- The AI package takes its randomness only from a seed it is given, so a game replays identically.
- The first deployment has Reckoner and whichever other players are built by then (D-01), not the random player alone.

**Why:** v2's Strategic and Reckoner each carry their own near-identical copy of the facts with slightly different constants, and there is no shared module. How a player values cards and chooses is its personality, so a shared valuation would make every player alike. v2 loaded AI memory with a database query per trick on every decision.

### D-31 — AI players: difficulty, pace and the simulator

**Difficulty must be felt**

- Make every player's card play depend on the shared facts of the cards played (D-30): trumps remaining, higher cards still out, who has shown out of a suit. An AI that has forgotten these then makes real mistakes.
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

**Held until the simulator can judge it:** a player that samples deals of the unseen cards consistent with what is known for certain, plays each out with Reckoner in every seat, and chooses by the results. It is one switch on top of Reckoner, and is deleted if it shows no gain. It works to a fixed number of samples, never a time limit, so that a game still replays identically; the target is about 50 ms for a decision on one core.

**Measure against a varied pool.** Players are tuned and compared against a pool that includes crude players, not only copies of the candidate, and against an opponent tuned to beat the candidate. No record of human games exists; the first evidence about play against people comes from games on the live site.

**Why:** v2's AI players use only "exact card" and "suit" memories, ignore the vaguer levels and never count trumps, so weakening memory would cost them little. v2's simulator always used perfect memory, never rotated seats, always dealt first from seat 0, replayed the same game when given a seed, could not replay a game to recover its card plays, and gave no margin of error.

### D-32 — AI turns: one move per transaction, triggered by events

Run each AI move as its own transaction, after the preceding move has committed. Do not run AI moves inside a human's request.

The database always records that it is an AI's turn. Three events act on that fact; there is **no periodic sweep**.

1. **A move commits.** The instance that committed the move plays the AI's move immediately. On a transient database error the same task retries with backoff.
2. **A backend starts.** On startup, query once for the started games with an AI seat and attempt each. This recovers every game stranded by a crash, reboot, deploy or rolling restart.
   - The query does not work out whose turn it is: that is a rule of play. An attempt on a game where a human is to act does nothing.
   - The games are attempted one at a time, in the background, so that a start with many waiting does not take every pooled connection from players' calls.
3. **Someone opens the game.** When a `WatchGame` stream opens and an AI is to act, play it. AI players move instantly (D-31), so one found waiting is overdue. A stream looks only when it opens.

**How the instance knows:** the game service says with every change and every view whether the move now due is an AI's, from the state it has already loaded. Nothing is loaded to find out.

**Failures**

- Each attempt has three seconds of its own, as a unary call has (D-20).
- **An outage is retried until the instance stops:** a connection refused or lost, or an attempt that ran out of its time. The wait doubles from 100 ms to 5 seconds. Giving up was rejected: it would strand a game nobody is watching until the next restart, to save one attempt every 5 seconds.
- **Any other failure is a fault and is not retried.** It is logged, and the game waits for the next start or the next person to open it. Waiting does not cure a fault.

**No record of the games being played.** An instance does not track which games have a task running. Two tasks on one game are harmless, as two instances are, and a table of running games is in-process state (D-09) that would need care not to drop a trigger arriving as a task ends.

**A page may see part of a run of AI moves.** Several AI moves made within milliseconds reach a stream as one snapshot or several, by timing. Each is a committed state, and the version check refuses any action based on a stale one. Committing a run in one transaction would prevent it and was rejected: it gives up one move per transaction. The page shows each snapshot as it arrives and adds no step between the cards: a delay on every trick would soon annoy, as a thinking delay would (D-31). The order of play shows in how the trick's cards are stacked (D-36). Look again if a run arriving at once proves confusing.

Duplicate attempts by two instances are harmless. An attempt carries no version: it takes the game's lock, loads the game, and makes the move of the AI player whose turn it then is, or does nothing if no AI is to act. The second attempt therefore never repeats the first one's move. Either it finds nothing to do, or it makes the next AI player's move, which was about to be made anyway.

**Why no sweep:** a query every few seconds, forever, is out of proportion to a failure that occurs around restarts. The startup check is the same query, run once.

**Known gap:** an instance is hard-killed and never replaced, and nobody opens the game. On a single host with automatic container restarts this does not arise. Graceful shutdown finishes a pending AI move before an instance leaves, which narrows the gap further. If instances are ever removed abruptly at scale, turn the startup check into a periodic sweep.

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
- Reimplement the connection logic to the liveness rules, using v2's as a reference.

### D-34 — Frontend structure: routing, live state, optimistic moves, the game room

**Routing and data**

- Use TanStack Router for pages. It checks every route, parameter and link at compile time and is built for single-page apps.
- **Write the routes in code,** not as a folder of files that a plugin ties together. The app has about seven pages; the plugin would be one more dependency and its output a third kind of generated code to keep current. Both ways are checked alike at compile time.
- **No TanStack Query.** Every piece of server data is held one way: a plain object made outside React, or for a request answered once, a small hook in the same style, holding the loading state, the answer or the error, and ignoring an answer that comes too late. Errors and retries follow the app's own rules: the back-off with the reconnecting indicator, a toast for a failed action, an error with a retry button in a page that cannot load. The paged lists (the finished games, the admin's users and the audit log) are the exception to the last: they are retried by the back-off after every failure but `UNAUTHENTICATED` and show no error, as the live lists do, so that the app's paged lists all behave one way.
  - Why: almost all of the app's data arrives on server streams, where the server pushes every change, so nothing goes stale and nothing needs invalidating: the stream is the cache. What is left is a few paged lists (the history, the admin's search of users and the audit log), each read on one page, none refreshed in the background, and two changes (granting and revoking the admin role), after which the row takes the user the server answered with, and the search is not run again, so the admin keeps their place. Query would add a dependency, a second model for server data beside the live objects, and retry and refetch defaults that each have to be overridden to match the app's rules.
  - Rejected: Query for request-and-response data alone, as first planned: it would leave the app holding server data two ways for two features. Query for everything, the streams included: they would still need all their own code (the stream's life, the back-off, versions, pending moves, holds), with each message then pushed into Query's cache, whose own refetching and collection can act on data a stream is meant to own. v2 did this, and ended up hand-rolling flags and latches inside the cache's data.
  - Bring Query in, for request-and-response data alone, if a list comes to need a cache shared between pages, invalidation from more than one place, merged duplicate requests or refreshing in the background. The history and admin, as specified, need none of these.
- TanStack Router was confirmed against the package registry on 2026-12-08, when frontend work started, at 1.171, released that week and accepting React 19; its Vite plugin accepts Vite 6 and later. It was added at 1.170.46, the last release a week old then; the automatic updates take it on from there.

**Live state**

- One plain object per stream, created outside React, owns the connection and the latest state. Components subscribe to it.
- It applies an update if its version is higher. It takes its clock and transport as arguments, so it can be tested with fakes.

**Optimistic moves**

- Show a player's own move immediately, before the server confirms.
- **Keep server state and the pending action separate, and combine them only when drawing.** Server state is written only by updates from the server. The pending action is held beside it. What is drawn is server state with the pending action laid on top. Nothing is edited locally, so nothing is ever rolled back.
- Outcomes:
  - the server confirms: the new state already contains the move; drop the pending action;
  - the server refuses: drop the pending action and show the error; the card is back in the hand. A version conflict on a request repeated after a lost response is the exception: it shows nothing (D-20);
  - an older update arrives meanwhile: it replaces server state and the pending action is still laid on top;
  - the connection drops: keep the pending action visible as sending, and repeat it as it was first sent, with the same version.
- **Show only the player's own action, never its consequences.** Do not work out locally who won a trick or what phase comes next; wait for the server. The function that lays a pending action over a state contains no game rules.
- Apply the same to bids and trump choice.

**The game room**

- The app remains a single-page application, and a game keeps one address for its whole life.
- Behind that address, a small parent component looks at the game's phase and shows exactly one of four components: Setup (pregame), Table (bidding, trump choice, play), Game Over (finished) or the abandoned game's page (abandoned).
- Do not give the phases separate addresses. The phase is a fact held by the server, so the screen can never disagree with the game.
- Create the trick area once; the layout function arranges it (D-33).

**Why:** in v2 the connection was owned by a React component, and duplicate connections arose four different ways. Optimistic moves edited the browser's copy of the state directly, giving it two authors, which produced three bugs: a server update overwriting a pending move, a rollback restoring an out-of-date copy, and a played card not leaving the hand. One 991-line component held all three interfaces, and the trick area was created twice with one copy hidden.

### D-35 — The table: tricks, pauses, end of round, small screens

**Completed tricks**

- When a trick completes, highlight the winning card and the winner's seat for the duration of the pause. The server states the winner in the state; the interface works nothing out.
- The pause is controlled by three per-user settings:
  - **pause length**, stored and sent as whole milliseconds from 0 to 10000, defaulting to 2000; 0 means no pause anywhere. The page shows and takes it in seconds;
  - **pause between tricks**, a checkbox;
  - **pause at the end of a round**, a checkbox.
  The one length applies wherever a box is ticked. Both boxes are ticked by default.
- The player who leads next may play through the pause.
- **The end-of-round pause holds the round's last trick on the table.** v2 never paused there, so the last trick vanished as bidding appeared. The snapshot carries that trick for this.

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
  - v2's "Legal:" pill worked the suit to follow out in the page, which holds no rule. In its place the note reads "Any card" when the server lists every card of the hand as playable, so that a hand with nothing dimmed is known to be the server's answer, and is absent otherwise.
  - What the strip shows follows from its own width, not the window's (D-33): the button always, then the note, then the title.
  - From the keyboard, pressing the chosen card again plays it; by pointer it puts the card back, as in v2.
  - The button reads "Waiting for {name}" when it is not the viewer's turn, as in v2. This is the one place a control carries the status.
  - **Playing at one press, without confirming, is a setting** (D-01). With it, v2's status line ("Tap a legal card to play immediately", "Waiting for {name}"), which showed only in that mode, takes the button's place in the strip rather than a line under the hand's title, so the table's layout does not depend on a setting.
- Status text says whose turn it is, in the same words in every phase. Never reuse a button label as a status. (23)
- **Where the status goes:** whose turn it is heads the side column's card, above the round, the dealer, the trump and the bids, in full, and the scores. The trick area shows the bids as a fraction and the trump as a symbol, in pills at its top corners, beside the cards when there is room and in a strip above them when not; the layout function decides which, as it decides everything. There is no status line above the table: it cost the cards height. Decided on 2026-12-08.

**Colour**

- Define card face and suit colours as theme tokens, and check suit-symbol contrast in every theme and scheme. v2 showed near-black symbols on dark tiles. (27, 39)
- Keep a white card face in every theme for now. The token allows this to change later. (39)

**Messages and errors**

- **Use exactly two floating surfaces, in the same corner, visible at every size:**
  - a toast for a one-off event, including a failed action; an error toast stays until dismissed and carries the copyable trace id (D-20);
  - a persistent indicator for a continuing condition such as reconnecting or the server being unavailable; it clears itself when the condition ends. (35, 37)
- **A stream's failure raises no toast.** The indicator reports it: a "Details" button unfolds the latest failure's message and its copyable trace id (D-20), which change as each retry fails and go when the indicator clears. Decided on 2026-12-08: a toast would repeat the indicator, and a stream retrying for a minute would pile them up.
- Do not show an error box inside the page for live state. v2's sat below the table on small screens. A page that fails to load at all, for a reason waiting will not cure, shows its error in the page, with a retry button; while waiting may cure it, the page retries with the indicator. The paged lists (the finished games, the admin's users and the audit log) are the exception: they are retried after every failure and show no error. (37)
- Show no toast for a successful card, bid or trump choice. The move appearing on the table is the confirmation. (36)
- Confirm leaving a game with an in-app dialog, styled, translated and usable from the keyboard (D-37), not the browser's native box. (38)

**Settings**

- Apply a changed setting immediately, in every open tab. Settings arrive on the user stream. (41)

**Items needing no separate decision**

- Faults and duplication in v2's layout code, replaced by the single layout function (D-33): 1, 2, 3, 5, 6, 8, 20.
- Already decided: 4 (D-37); 9, 10, 15, 16, 29 (D-35); 17, 24, 33 (D-33); 25, 26.
- Code faults, stale message keys and document mismatches with no behaviour to choose: 13, 21, 22, 32, 34, 40.

### D-37 — Accessibility baseline

1. Honour the system's reduced-motion setting: replace movement with simple appearance.
2. Make keyboard focus order match the order on screen.
3. Make it possible to play a card and make a bid using the keyboard alone.

A full audit against accessibility standards and screen-reader testing are not in scope for the first version.

**Why:** v2 had no reduced-motion handling and a tab order that differed from the visual order.

---

## Testing

### D-41 — Required tests and the v2 scenario checklist

**Using the v2 scenario checklist**

- Treat `v2-reference/v2-test-scenarios.md` as the list to port from.
- As each area is built, go through its section and for every line either write the test or record why it no longer applies, so that dropping a v2 test is a decision and not an oversight.
- Start with engine rules, error codes, sign-up and admin rules, version handling, and waiting-games ordering.

### D-42 — Frontend tests: fake only the server

Not yet built:

- Nothing stops a test sending a state the real server never produces. Consider having the Go side write real snapshots to files for these tests when the table is built.

---

## Process and operations

### D-44 — Task runner, toolchains and environment

- **No Caddy in development.** The Vite dev server proxies `/api` to the backend. Caddy runs only in staging and production. Staging is the whole stack in Docker on the development machine, from the production images and on Docker Swarm as production is, so Caddy's configuration is exercised there before it reaches production. It comes in two (D-06): local staging, started by `scripts/staging up`, and public staging. Every environment runs the same custom Caddy image (D-06).
- **Environment:** load it automatically from a git-ignored `.env` file in development. Commit an example file. Local staging has no env file: its settings are in the stack's files. Public staging and production take their values (the site's name, the OAuth client's id, the admin, the allowlist, whether the environment polls and which versions it accepts) from values stored in the swarm, not committed, because the repository is public and they hold the site's name and personal emails; an example of their file is committed (D-47). Credentials are in Swarm's secret store in every stack (D-47); local staging's are throwaway values that `scripts/staging` creates. Development and the tests read credentials from files too, as every environment does: throwaway ones, committed in `deploy/dev-secrets/`.

### D-46 — Continuous integration from the first commit

**Checks still to add,** each in the change that introduces what it checks:

- Protobuf lint, and a check for changes that would break existing clients. Once the backend refuses pages that are too old (stage three of D-47), a change that overrides this check raises the compatibility number in the same pull request.
- From stage three of D-47: a check that a migration removes nothing the deployed version's queries still use.

### D-47 — Deployment

**Three stages**

Build deployment in three stages. Each works before the next begins (D-51).

1. **Deploy by hand** (step 9 on public staging, step 12 on production). One backend. CI publishes the images, and a script started by hand pulls and deploys the version it is told to. The first version goes live this way.
2. **Deploy automatically** (step 10). A deployer in a container, built in three parts: started by hand, then polling the registry, then called by GitHub. A version tagged for release reaches its environment with no command run on the host. Still one backend, so each deploy still causes a brief reconnect.
3. **Rolling updates** (step 11). A deploy replaces the backend without interrupting anyone.

Stages two and three are more than the project needs; they are built to learn how they work (see the goals). All three are built and proven on public staging first, and production takes them on once they work there (D-51, step 12).

**Build stage one so that the later stages add to it and replace little.** The scaling rules (D-09) and graceful shutdown are followed from the start. Images are tagged by commit, one command builds them, CI publishes them, migrations are a separate step, and the frontend files are published to a volume; all five are what the later stages build on. Do not build any part of stage two or three early. **Docker Swarm is the one exception** (below): staging and production run on it from stage one, so that stage three configures what is already there and replaces nothing.

The sections from "Building" to "Publishing the frontend" describe stage one. Decided on 2026-12-12: Swarm from stage one, the version as the name of a tag, and a rollback as a new release. Decided on 2026-12-16: images built by CI and pulled, in place of building on the host; and the deployer, its modes and the hold of stage two, in place of a call as the only trigger.

**Building**

- **CI builds and publishes the images; a public environment pulls them.** On a merge to the main branch, once every test has passed, CI pushes the images to GitHub's container registry (GHCR), tagged by commit. Only local staging builds from the working tree.
  - They are the images the `staging` job tested, carried by artifact to a `publish` job, not built a second time. Base images are pinned by tag, so a second build could differ from what was tested.
  - Only the jobs that write to the registry hold `packages: write`: the one that publishes, and the one that adds a version's tag (below). Neither runs a build or a test.
  - **A tag in the registry is written once.** Publishing leaves a commit's tag that is already there as it is, or a second CI run on an old commit would replace the images that were tested. The same holds for a version's tag, and for Caddy's image, which is tagged by its Dockerfile's contents (D-06).
  - The backend, the frontend and Caddy are published. The fake identity provider never is: only local staging uses it.
  - Each image carries the label `org.opencontainers.image.source`. It links the package to the repository, and is how pruning knows this project's images (below).
  - **The images are public.** The repository is public and an image holds no secret, so a host needs no registry credential.
- **One command builds the images,** in CI, for local staging and in an emergency. It tags each with the exact commit and refuses a checkout with uncommitted changes unless given `--allow-dirty`, which tags the images `<commit>-dirty-<time>`, so no image claims a commit it is not. No image is ever tagged "latest".
- **The deploy script deploys images that exist and builds nothing:** the migration step, then the backends (D-09), then the frontend.
- **A clean, tested commit is the normal path, not a guarantee.** `deploy/deploy` accepts any image tag, so that an emergency release can be built from a checkout with local changes. Documents do not promise that a public environment runs only clean commits.
- **When the registry cannot be reached, a deploy started by hand goes on with the images on the host.** Only then: when the registry answers that it has no such image, the deploy is refused, or an untested commit could pass for a published one.
- **There are three ways to deploy, and all run the same deploy script:**
  - the deployer, by itself (stage two);
  - from the development machine, against the host's Docker over SSH (`DOCKER_HOST=ssh://`);
  - on the host over SSH, by starting the deployer's container by hand.
- **The script assumes nothing about where it runs.** Its last check runs in a throwaway container of the deployer's image on the host's network, where `127.0.0.1` is the daemon's host however the script reaches the daemon, and the request goes through the published port. Swarm's tasks are judged settled by the daemon's clock. Decided on 2026-12-17.
- **Each commit has a deployer image,** holding that commit's `deploy/` folder and published with its other images, so that the scripts match the images they deploy. It is run once for each deploy and exits; a host needs Docker alone, and no deployer ever replaces itself. Versions up to `v2026.12.6` have none. Decided on 2026-12-17.
- **One deploy at a time for each environment, whichever way it starts.** The lock is an object in the swarm, since the three ways share no file system: a Docker config with a fixed name, made when a deploy starts and removed when it ends. Docker refuses a second of the same name, so a second deploy stops and says the environment is busy. A deploy that is killed leaves it behind, and one command clears it.
  - Without it, a poll during a deploy by hand could start a second deploy and leave one version's pages with another's backend: the hold (stage two) is written only part of the way through a deploy.
- **Pruning.** On production the deployer removes unused images that carry this project's label, after a deploy that succeeded. The images of the previous deploy are kept, for a rollback while the registry is unreachable. The development machine is pruned by hand: its two stagings and every checkout share one Docker, so no script there can tell which images are unwanted. `scripts/staging reset` and the release test delete no images.
- **A published image is the proof that CI passed.** It replaces the release gate that asked GitHub's API about the commit's CI run: two checks of one fact can disagree. Decided on 2026-12-17.
- **A deploy does not pin images by digest.** Tags are written once, so a digest adds little, and Swarm replaces a service whenever its image's name changes, digest included: Postgres would restart when its tag was published again upstream, and Postgres and Caddy whenever the registry could not be reached. Decided on 2026-12-17.
- **A public environment's images have names of their own,** under the registry's prefix; local staging's have none. The development machine holds both stagings, so with one name a local build could pass for a published image while the registry is down. An emergency build asks for the public names.
- **A rollback is a new release on the earlier commit.** Give that commit a new version tag and deploy it as any other.
  - It names images already published, so what runs is exactly what ran before.
  - The deploy script compares the commit time stamped on the target backend's image with the one running. When the target's is older, the script reverses its order: the frontend first, then the backends. `main` is linear and only GitHub commits to it, by squash, so time order is commit order, and the deployer needs no git history. Decided on 2026-12-17.
  - It goes one deploy back only, and the database is never rolled back (stage three).
- **A second command runs the whole production stack locally** from the same images, as a check before deploying: `scripts/staging up`, local staging.
- **The version is the name of a git tag and lives nowhere else.** No file in the repository holds it and no build is given it.
  - Tags are date-based: `v2027.3.1` is the first release of March 2027 and `v2027.3.2` the second. `v2027.3.1-rc.1` is a candidate, for staging.
  - Every ordinary deploy has a tag, from stage one. Stage two changes only what starts the script.
  - **A release is a version tag pushed to GitHub.** CI adds the version to the images already published for that commit and rebuilds nothing, so what runs is what was tested. CI refuses a version on a commit that has no published images: one that changed only documents, or one whose tests have not all passed.
  - **Merging deploys nothing.** The version's tag is the decision to release: public staging takes any version, `-rc.N` included; production takes full versions only. A candidate goes to staging alone, and the full version on the same commit then goes to production with the same images. A separate `production` tag, moved in the registry, was the first design and was dropped: it would only repeat what the full version says.
  - **A version's git tag never moves.** A rule on GitHub stops `v*` tags from being changed or deleted.
- **Each backend knows its commit, and not its version.** The build stamps the commit into the Go binary, and a public endpoint returns it, so a deploy can be confirmed from outside. The version cannot be stamped: the images are built when a change merges, before any tag names that commit, and are never built again. The commit is not secret: the repository is public.

**Images and containers**

- **Containers in production:** Caddy, the backend (D-09), Postgres, and two one-shot steps: the migration runner and the frontend publish step. Only Caddy publishes ports; the others are reachable only on the private container network.
- **Backend image:** a multi-stage build that leaves a static Go binary in a minimal base image with no shell or package manager, running as a non-root user. The same image carries the server and the migration runner.
- **Every container runs as a non-root user** where its image allows it, not only the backend. Check Caddy, Postgres and the one-shot steps when they are built, and record any that cannot, with the reason.
- **Caddy image:** the custom build (D-06), in every environment. It holds no frontend files.
- **Frontend image:** the built frontend files and the means to copy them. It runs only as the publish step.
- **Postgres:** the stock official image, pinned to a version, with no changes (D-49). Give it a health check. In a stack no service waits for another (below), so it is the deploy script that puts the migration and the backends after it. Production has no test database.
- **Define each service once.** Staging and production share one stack definition, with a small file of differences. Development keeps Compose and `.env` (D-44). Decided on 2026-12-16:
  - Public staging and production share one file of differences, and each has its values (its name, its OAuth client), stored in the swarm and of whose file an example is committed: the two differ in values alone. Local staging has its own file, whose only additions are the fake identity provider and its own ports.
  - A check renders each environment with `docker stack config`, which needs no daemon and takes hundredths of a second, and fails on any difference outside a list of allowed ones. It runs in an existing CI job, not a new one.
- **Give each container only the variables it needs** (D-44).
- **Two database roles.** An owner role changes the schema and is used only by the migration runner. The backend connects as a restricted role and never holds the owner's credentials.

**Docker Swarm**

- **Staging and production run as a Swarm stack on one node, from stage one.** Swarm performs the rolling update of stage three itself. Adopting it only then would replace the stack that the first version went live on.
- **Condition, met on 2026-12-13 but for one check on production:** a spike had to answer three questions, with Compose as the fallback. Its findings are in `docs/setup/deployment-stream.md`, and its files on the unmerged branch `spike-swarm`.
  - The one-shot steps (the migration and the frontend publish) work as Swarm jobs that run again on each deploy and whose result a script can wait for. Passed.
  - Streams during a rolling update: with the backends updated start-first, every stream moved to a ready task within about 20 ms of the stop signal, no call failed, and none reached a task after its stop signal, with Caddy pointed at the service's name. Passed.
  - Whether Caddy, with its ports published in host mode, sees callers' addresses, which the rate limits key on, cannot be shown on the development machine, whose Docker Desktop hides them. It is the first check on production. If it fails there, Caddy runs outside Swarm, in front of the stack; Swarm stays.
- **The deploy script holds the order of a deploy:** migrate, update the backends, publish the frontend. A stack file ignores `depends_on`, and a stack deploy runs every job in the stack beside its services' updates, so the stack cannot express it. Each one-shot step is therefore a stack of its own, deployed by the script, which waits for the job's result.
- **Credentials live in Swarm's secret store, in every environment.** A container reads each from a file named by a variable ending in `_FILE`, so `docker inspect` shows no value. The backend reads a credential only from its file, so local staging exercises the path production uses. Other settings stay plain variables.
- **Keep a copy of every credential off the host,** somewhere safe. Swarm holds the only other one.
- **Production may run on a host that an external party provides,** so how much of it this project controls can vary. Ask little of the host, have a deploy touch only this project's containers and images, and have a fallback for whatever a host may refuse.
  - **Always needed:** Docker with Swarm on, which changes the Docker daemon for everything on the host; leave to run a container that controls Docker, which amounts to control of the host; outbound HTTPS; and ports 80 and 443 reaching Caddy.
  - **Nothing more is set up on the host** than `docker swarm init` and the firewall: no scheduled job, no service outside Docker, no tools. Everything else is in the deployer's container.
  - **No inbound call to deploy:** the deployer polls.
  - **No SSH to the host's Docker from outside:** deploy with the deployer's container, on the host.
  - **No automatic deploys:** the deployer is started by hand for each one.
- **Each environment's values have one authoritative copy,** whichever way a deploy starts. With a copy on the host and another on the development machine, a deploy from the older one would quietly undo a change to the allowlist. It is a Docker config in the swarm, which every way of deploying reaches through Docker and which, unlike a secret, can be read back. A value is taken literally and never run. Decided on 2026-12-17.

**Migrations**

- **Run migrations as an explicit step** before the backends restart, never implicitly at backend start-up. A migration that fails then does so before any instance has restarted. A backend that finds migrations missing exits.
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
  - A file's modification time records when it was last part of the current build. Each publish dates the replaced build's files to now, writes the new build's, and removes every file dated more than 30 days ago. The volume also holds the list of the current build's files; without it, every file there counts as replaced just now. Nothing else holds this, and it is rebuilt with the volume. Decided on 2026-12-17, in place of a list for each build with the time it was replaced, which gives the same result with more to write and prune.
- **A missing file is harmless.** A page that asks for one of its own files and gets 404 shows a screen asking the user to reload. That screen is part of the page's main file, never fetched on demand, or it could itself be missing.
  - The 30 days are therefore a courtesy, not a guarantee, and the exact figure matters little.
  - Removing a build's files when it falls below the compatibility number (stage three) was considered and rejected. It is safe, but that number rarely moves, so the age rule is needed regardless and a second rule would add little.

**Why a volume:** with the files in the Caddy image, every frontend change would replace Caddy and drop every connection, and a page loaded before the deploy could no longer fetch its own files. One directory per build, switched by a symbolic link, was considered and rejected: the switch hides the earlier build's files from pages still using them unless a further rule keeps them reachable, and accumulating needs no such rule. The volume is built in stage one so that frontend delivery is built once.

**Why:** rolling back becomes "run the previous image". v2 tagged images only "latest", so there was nothing to roll back to; the fault was the missing tags, not where the images were built. v2's development and production compose files were separate copies and had drifted: they created the database with different collations. Its backend container was given the Postgres superuser and owner passwords. Every worker, and every test process, ran the migrations at start-up, which took about 1,000 lines of supporting code to make safe.

**Stage two: automatic deployment**

- **The deployer is a container that runs the deploy script.** It is built in three parts, each working before the next begins:
  1. **By hand:** a person starts the version's deployer on the host for one deploy; it deploys its own commit and exits.
  2. **Polling:** a container of the deployer's image stays up, looks at the registry on a schedule and, for a new version, starts that version's deployer as a container of its own.
  3. **Called:** GitHub calls it when a version is released, and it looks at once.
- **Each deployer is set to poll, to be called, or neither.** A host that accepts no inbound call polls; one that allows no automatic deploy does neither.
- **It follows the highest version its environment accepts** (stage one), and deploys when that version's commit is not the one running. A candidate comes before its full version. A rollback is the highest version like any other, so it needs no case of its own.
- **A call carries no instruction.** It only makes the deployer look, and the deployer learns what to deploy from the registry alone.
- **CI holds no credential that can change an environment.**
- **The deployer is optional.** A fault in it never stops a deploy from the development machine.
- **The hold: a deploy started by hand stops automatic ones.** Otherwise the next poll would undo it.
  - Every deploy writes a label on a service that says how it was started. The value comes through a variable in the stack file, because `docker stack deploy` overwrites labels set any other way.
  - The default is `manual`, so that a way of deploying that says nothing holds. Only the deployer's automatic paths write `automatic`.
  - While the label is `manual` the deployer starts nothing by itself, and says so in its log. A command of the deployer, `resume`, lifts the hold.
- **Each version is started automatically once,** whether by the next poll, a restart of the poller or a call, so a version that failed is never tried again automatically. The poller records a version in the swarm before it starts that version's deploy, and never starts a recorded version (ADR 52). A newer version, or a person, starts the next deploy. Nothing is rolled back automatically.
  - Most failures leave the old version serving: a failed migration changes nothing, and a new backend that never becomes healthy replaces none. There are two exceptions. A broken Caddy or Postgres takes the site down, because the old one stops first. And when only the last check of the site fails, the new version is already live.
- A deploy happens when a version is tagged, whoever is playing. With one backend that is a brief reconnect each time (D-09), accepted until stage three.
- **Nothing sends a message when an automatic deploy fails or holds.** The deployer's `status` command and the poller's log say what happened, and the last automatic deploy's container is kept for its exit code and log. Whoever pushed the version's tag decided to release moments before and can look. Rejected: the release job watching the site's version endpoint (it needs the site's name stored at GitHub, and fails falsely while public staging's machine is asleep or a hold is on); a message sent by the poller, by email or a webhook (a credential on the host and an outside service, for a site with one operator), weighed again at step 12. Decided on 2026-12-18.
- **Not decided** (`open-items.md`): how GitHub's call reaches the deployer (O-31).

**Why not an existing updater:** Watchtower and tools like it replace a running container when its image changes. They do not run a deploy in order: the migration and publish steps are one-shot steps they never see. The order of a deploy and stopping on failure are in the deploy script whatever starts it, so what stage two writes is only the trigger.

**Why CI builds and not the host:** what runs is then what was tested; a host needs no checkout, toolchain or build cache; and images need no cleaning up by rules that must tell several environments' builds apart. Building on the host was the first design for stage one, and was light enough; the cleaning up is what it cost.

**Why polling before a call:** polling needs nothing inbound, so it works on every host. A call deploys at once, and is built last, for hosts that accept one. Having CI deploy over a connection to the host, or run on the host, stays rejected: the first gives CI a credential that can change production; the second runs whatever a workflow says on the production host, from a public repository.

**Why a container and not a service of the host:** a systemd unit or a scheduled job would have to be installed on a host that may not be this project's, and would not be removed with the rest.

**Stage three: rolling updates**

- **With Swarm in place from stage one, this stage is configuration and proof.** Swarm's rolling update performs the switch described next; the spike bore it out.
- A deploy starts a backend on the new version and waits for it to report ready before the old one is told to stop. The old one shuts down gracefully, and its streams reconnect to the new one at once.
- **One backend is the default, and a second exists only during a deploy,** started first. Two running all the time is supported, and is tested and confirmed to work with no fault, but is not the default. Caddy spreads calls across the two and sends none to an instance that is not yet ready or is stopping. This is where production first relies on the scaling rules (D-09).
- **Old and new backends share one database during a deploy.** A migration must leave the schema usable by the version still running. The same holds for anything else both versions read.
- **A migration removes a column or table only when the backend of the previous deploy had already stopped reading and writing it.** Adding is always safe; removing waits one deploy. All migrations still run before the backends, as in stage one.
  - Only backends matter to this rule. A page never sees the schema; it sees the API, and the backend answers from whatever schema it has.
  - At most two backend versions ever run together, and only for the length of a deploy. Pages are different: a tab can stay open for days.
  - CI checks the rule (D-46): it compiles the deployed version's queries against the changed schema with `sqlc` (D-16) and fails if any no longer compiles. The previous deploy is the commit of the highest full version, not the main branch: several merges may wait between two deploys, so the check takes its queries from that version. No database runs and no earlier backend is built. Confirm when building it that `sqlc` can take its queries from one commit and its schema from another (O-37 in `open-items.md`).
  - The check cannot see a column that keeps its name and changes its meaning. That rests on review.
  - Take a dump of the database immediately before a migration that removes anything. It guards against a mistaken removal. It is not a way to roll back: restoring it loses every game played since.
- **A page is never newer than a backend that may answer it.** The frontend is published only once every backend is on the new version. A rollback goes the other way: the frontend first, then the backends.
- **A page older than the backend works by default.** The check for protobuf changes that would break existing clients (D-46) keeps every page ever published working, across any number of deploys. That check sees the shape of the API, not its meaning: a field that keeps its shape and changes what it means is caught only in review.
- **The backend refuses a page that is too old, for the rare change that must break older pages.**
  - One compatibility number, a whole number, is kept in one place in the repository and built into both the page and the backend.
  - Each page sends its number with every call, streams included. A backend refuses a call whose number is lower than its own with `CLIENT_TOO_OLD` (D-20), and the page shows the screen asking the user to reload (stage one).
  - The number does not move with each deploy. A change that must break older pages adds one to it in the same pull request (D-46). That one edit marks every page built from then on as compatible and makes the new backend refuse the rest, so neither half can be forgotten.
  - It is built in, not a runtime setting. It states what that build can serve, so during a deploy each backend rightly enforces its own.
  - It is not the project's version (stage one), which is for people and names a release.
  - A window of "the current version and the one before" was considered and rejected: with frequent deploys it would turn away a tab a few hours old when nothing had broken.
  - Each page also sends its build id (below). Log both with each request (neither is personal data), so the effect of raising the number can be seen beforehand.
- **Tell an open page when a different one has been published.**
  - Each page carries a build id: the commit its frontend was built from. Nothing sets it by hand.
  - The publish step writes a small file holding the build id beside `index.html`, at the same moment.
  - The page fetches that file when a stream reconnects and when its tab regains focus. If the build id differs from its own, it shows a prompt to reload, which the user may dismiss. The page never reloads itself, so nobody is interrupted during a hand.
  - "Differs", not "is newer": after a rollback, pages loaded from the withdrawn build are prompted too. Build ids therefore need no order, which commits do not have.
  - The prompt is the everyday case, where the old page still works and the user may carry on. The refusal above is the rare case, where it cannot.
  - The build id comes from a file, not from a header on the backend's responses: the question is about the frontend, and a backend's answer would change back and forth during a deploy.
- **Rolling back is running the previous images,** frontend first, as a new release (stage one). The database stays as it is; no migration is ever reversed.
  - One deploy back always works: the removal rule means the previous backend depends on nothing the current schema lacks, and a backend accepts a schema newer than it expects.
  - Further back is not supported. Fix the fault and deploy forward.
  - The guarantee holds only while the removal rule is followed. Rehearsing each rollback against a copy of the database was considered and rejected as more machinery than the project warrants.
- **Prove it:** deploy while a game is in play and confirm that nobody is disconnected for longer than a stream takes to reconnect and that no move is lost.
- **Not decided:** whether to accept that replacing Caddy or Postgres interrupts every connection (O-32 in `open-items.md`).

**Why three stages:** each adds one new thing to something already working, so a fault has one place to be. A playable game in production comes first because nothing else is worth deploying carefully until it exists. Automatic deployment comes before rolling updates because a rolling update is a longer deploy procedure: building it by hand first would mean building it twice.

### D-49 — No TLS between backend and Postgres on one host

- Do not encrypt the connection between the backend and Postgres while both run on the same host's private container network. Do not carry over v2's private certificate authority, custom Postgres image or certificate scripts.
- **Require `sslmode=verify-full` whenever the database is on a different machine from any backend.** A managed database supplies the certificates. For a self-hosted one, give Postgres a single long-lived self-signed certificate that the backend trusts directly; no certificate authority is needed.

**Why:** on one host, anyone able to read traffic on the private network already has root and can read the database files directly, so encryption there protects nothing. The scaling rules (D-09) may later put backends on other machines; the second rule covers that.

### D-50 — Observability: logs

- Structured logs, one line per request, carrying the trace id. Let the container runtime keep them, with a size limit.

### D-51 — Build order

Each step ends with something that runs.

1. **Skeleton:** repository, CI and task runner (D-46, D-44), so every later step is checked.
2. **Streaming spike:** a throwaway Connect stream from browser through Caddy to Go. This is the condition attached to D-07. Done; the condition is met.
3. **Engine,** with its property tests. It depends on nothing.
4. **The AI player interface and a random player** (D-30). Enough for every later step to have AI seats that move.
5. **Storage and transactions:** schema, loader, the one-move transaction.
6. **API and auth:** RPCs, streams, sign-in, and the test of a stream across two instances (D-09).
7. **Frontend:** layout function first, then the game room, then the lobby and the rest. The complete game in a real browser against two instances (D-41) comes with the game room.
8. **AI players and simulator:** the shared facts, Reckoner, the three players ported from v2 and the difficulty levels (D-30, D-31).
9. **Deployment by version on staging** (D-47): everything of stage one that needs no production host, built and proven on public staging. One backend, on Docker Swarm; images published by CI and pulled; a script that is given a version tag; the commit stamped into the backend and the endpoint that returns it; the order of a rollback; and the removal of a replaced build's files.
10. **Automatic deployment** (D-47): the deployer, started by hand, then polling, then called by GitHub. A version tagged for release reaches public staging with no command run on the machine. Still one backend.
11. **Rolling updates** (D-47, D-09): deploys that interrupt nobody, on public staging, with one backend updated start-first and with two running all the time. Swarm is already in place, so this is configuration and proof.
12. **Production:** the production host is set up, with the check Swarm's spike left for it, and the first version goes live there with a deploy started by hand. Then steps 10 and 11 are confirmed there, and the deployer prunes old images after a deploy.

Steps 1 to 9 and 12 produce the working game. Steps 10 and 11 are learning goals (see the goals). Each of steps 9 to 11 starts only when the step before it works on public staging.

**Why production comes last:** on 2026-12-16 the production host could not be reached. Public staging runs the same stack, deploy script and file of differences as production, so building all three stages there first loses nothing, and production then confirms work already proven rather than hosting its first attempt.

**Accepted costs**

- Until step 11 works in an environment, every deploy there briefly disconnects anyone playing. The liveness rules make this harmless.

- Nothing is playable in a browser until step 7. A thin end-to-end slice after step 3 was considered and rejected: it would build on an engine and API still in motion, and the spike in step 2 already covers the riskiest integration.
- From step 4 to step 8 the only AI player chooses at random, so games against it show that the game works, not how it plays.

**Why the AI players come after the frontend:** no step before them needs an AI that plays well, so building them first would only delay a playable game. Personalities must also be obviously different to a person (D-01), which the simulator cannot show; with the frontend built, candidates can be played against as well as measured.
