# Architecture

How the parts of Nommie fit together, and where a change belongs. Each area
has its own document, listed at the end; this one is the map between them.

## The shape of it

```
browser: React app (web/)
   │  Connect: unary calls for actions, server streams for updates
   ▼
dev server or Caddy ── serves the static page, passes /api on
   ▼
Go server (cmd/server) × N ── LISTEN/NOTIFY ──┐
   │                                          │
   ▼                                          │
Postgres ◄────────────────────────────────────┘
```

- The page is a static single-page app. In development the Vite dev server
  serves it and passes `/api` to the Go server, so the page and the API share
  one origin. Caddy is the front door on staging and in production
  (`deploy/Caddyfile`): it serves the page's files and passes `/api` on.
- The API is defined once, in `proto/nommie/v1/`. Go and TypeScript are
  generated from it into `internal/gen` and `web/src/gen`.
- Any number of server processes can run against one database. They tell
  each other "this game changed" through Postgres and share nothing else.
- The server connects to Postgres as `nommie_app`, which may read and write
  the rows of every table, with these exceptions, and nothing else: it may
  only insert into and read `admin_audit`, and only read `deploy_report`,
  `schema_record` and `goose_db_version`. Two things connect as the schema's
  owner, `nommie`: the migration step, and the deploy, through `psql` in
  Postgres's own container. Every credential is read from a file
  that a `_FILE` setting names, in every environment
  (`internal/config`).

## Ideas the code is built on

- **The engine is the game.** `internal/engine` holds every rule of play and
  of the table, from the pregame to the final scores. It is pure: no I/O, no
  clock, no randomness (each game carries a seed, and dealing is derived from
  it). Two functions change a game: `Apply` for a move by a seat, and
  `ApplyTable` for a change to who sits where, by a player. Each returns the
  new state and a list of events, or a rule error. Every other package asks
  the engine; none works out a rule for itself.
- **One type per phase.** `engine.State` is a sealed interface with one
  struct per phase (`Pregame`, `Bidding`, `TrumpSelection`, `Playing`,
  `Finished`), so a state cannot hold what its phase lacks. A
  lint rule makes every switch over a sealed set handle every case.
- **Views hide what a viewer may not see.** `engine.ViewFor` is the only way
  a game leaves the engine, for the page and for AI players alike. A view
  holds the viewer's own hand only, and their legal actions when it is their
  turn, so the page holds no rule logic.
- **One transaction per change, opened in one place.**
  Outside test support, `internal/gameservice` is the only code that opens
  a transaction for a game, an admin's deletion included: lock the game's row, check the version, load,
  apply the engine, save, commit. An AI's move alone is chosen before its
  transaction, which then stores it only if the version is still the one it
  was chosen from. `internal/storage` takes a transaction and
  never begins one.
- **Every action carries the game version it was based on.** The version
  goes up by one with each change that changes something. A stale version is
  refused, which stops a player acting on a table they have not seen and
  makes a retry safe. A request that changes nothing stores nothing and
  keeps the version.
- **Storage holds facts.** Seats, bids, trump choices and cards played are
  stored in normalised tables; values that follow from a rule (a trick's
  winner, a round's score) are stored only once final, written from the
  engine's events. `storage.Load` is the one loader of a game: it copies
  stored values back and works none out. It sends its queries together, so a
  game is read in one round trip. Hands are not stored: they are the deal minus the cards played.
  A bid, choice of trump or card that an AI made for a human who had left
  is marked as such on its own row, and a round's row holds the seat that
  chose its trump; the loader reads neither.
- **Streams send state, never events.** After a change a stream sends the
  whole game as its viewer may see it, and each snapshot replaces the last.
  The engine's events stay inside the server.
- **Announcements carry no data.** An announcement says only which game
  changed, whom it waits on and whether the lobby may care. Each process
  wakes its own streams, which re-read the database. A lost announcement
  loses nothing: every stream also checks for itself after ten seconds of
  silence.
- **Nothing polls for AI moves.** A change that leaves an AI to act, a page
  opening a stream and the server starting each hand the game to
  `internal/aiturns`, which plays one move per transaction until a human is
  to act, and limits how many moves are chosen and stored at once. Duplicate
  attempts are harmless: a move is stored only at the version it was chosen
  from.
- **Stream logic is separate from the network.** Each stream's logic
  (`internal/gamestream`, `internal/userstream`, `internal/lobbystream`)
  decides what to send and hands it to a small `Sink` interface;
  `liveness.Follow`, the loop they share, decides when.
  `internal/api` implements that interface by writing Connect messages.
  Tests swap in a recording sink and a fake clock, so timing is checked
  without a network or real waits. In the page, the same split: plain
  objects in `web/src/live` hold each stream and its reconnection; React
  components only subscribe to their state.

## Life of a move

A card played, from the call to every page showing the game:

1. The page calls `PlayCard` with the game's id, its version and the card,
   through the client made by `createApi` (`web/src/api/client.ts`).
2. The rate limit (`api.LimitCalls`) counts the request by address, then
   `auth.Middleware` finds the caller's session. The interceptor
   (`internal/api/interceptor.go`) refuses a call without a user, or with
   any enum left unspecified.
3. The handler (`internal/api/game.go`) converts the card from the wire and
   calls `gameservice.Service.Move`.
4. The service locks the game at its version, loads it, calls
   `engine.Apply`, and has `storage.Save` write the rows the events report and
   move the version on. It commits and returns the change: the new version,
   the events, whom the game waited on, and whether an AI is due.
5. A rule error from the engine is named as an API error code by `gameError`
   (`internal/api/gameerror.go`). Every error response is produced by the
   interceptor.
6. The handler announces the change (`announce`, through `internal/notify`)
   and, if an AI is due, hands the game to `internal/aiturns`. It answers
   with the new version without waiting for either.
7. In every process, each `WatchGame` stream of that game wakes, reads the
   game through `gameservice.Service.View` and sends a snapshot built by
   `internal/api/snapshot.go`. User and lobby streams wake if the
   announcement names them.
8. In the page, `liveGame` (`web/src/live`) replaces its snapshot, and the
   game room (`web/src/game`) redraws the table (`web/src/table`).

A change to the table (joining, leaving, readiness, AI seats, starting)
takes the same path through `gameservice.Service.ChangeTable` and
`engine.ApplyTable`.

## Words

"The pregame" is the phase before a game starts; a game in it is "a game
not yet started", never "a pregame". Code names it `Pregame`, as it names
`Bidding`. "The lobby" is only the page where games are listed, its lists
and its stream.

## Map of the code

Programs, in `cmd/`:

| Program | What it is |
|---|---|
| `cmd/server` | The server. `main.go` builds every part and owns shutdown |
| `cmd/migrate` | Applies the schema, as its owner, records which versions it serves, then gives the restricted role the backends connect as its password and its rights |
| `cmd/healthcheck` | Asks a server whether it is ready, for the container health check of an image with no shell |
| `cmd/fakeidp` | A fake identity provider for development, tests and local staging |
| `cmd/deployer` | The deployer's program, the entry point of the deployer's image: it deploys, polls, takes down and answers for a public environment and local staging, runs their monitoring, and answers the scripts that ask its rules |
| `cmd/simulator` | Plays AI-only games in memory to compare players |

Go packages, in `internal/`, from the rules outwards:

| Package | Role |
|---|---|
| `engine` | The rules, the state, views, legal actions, whom a game waits on |
| `ai` | The framework of the AI players: the `Player` interface, `TakeTurn`, which makes an AI's move from its view, and the one table of personalities, which gives each its name, player, difficulties and version. Adding a player is a package under it and an entry in that table. It holds no player |
| `ai/toolkit` | What every AI player shares: the facts a seat knows for certain, and the set of cards |
| `ai/reckoner` | Reckoner, the strong AI player: its valuation, its chances, its sampling of card play and its settings |
| `ai/strategist` | Strategist, an AI player that values a hand from a table of card values and plays to land its bid, with no randomness |
| `ai/tactician` | Tactician, an AI player that bids boldly when its hand could top the bidding, and in play tries to win or to lose each trick, waiting while it needs few of those left |
| `ai/heuristic` | Heuristic, a simple AI player that bids from the shape of its hand, leads low from its longest suit, and in play tries to take a trick only while it still needs tricks |
| `ai/random` | The random AI player |
| `storage` | Loader, writer and queries; `storage/db` is generated by `sqlc` from `storage/queries`; the schema is `storage/migrations/0001_initial.sql` |
| `gameservice` | Each operation on a game as one transaction |
| `stats` | Works out the stats page's figures from the finished games, purely; the package comment defines its terms |
| `account` | A person's own account: reading it, their display name and its rule, their settings |
| `nametext` | Which characters a name shown to others may hold, and how many marks on one: a check for a name someone sets, and a cleaning for one from the identity provider |
| `admin` | What an admin does: searching users, granting and revoking the role, reading the audit log and the last deploy's report |
| `aiturns` | Has AI moves made when one is due |
| `notify` | Announcements between processes, over `LISTEN/NOTIFY` |
| `openstreams` | The list of the streams a process holds open: how many each user and address has, and ending those whose session has ended |
| `gamestream`, `userstream`, `lobbystream`, `liveness` | What each stream sends, and in `liveness` the loop that decides when |
| `api` | Everything under `/api/`: handlers, the interceptor, wire conversion |
| `apierror` | The one error type the API answers with, and its codes |
| `auth` | Sign-in, sessions, the user of a request |
| `ratelimit` | Rate limits by network address |
| `config` | The only reader of the environment |
| `trace` | Trace ids and the log handler that adds them |
| `simulator` | The simulator's games and records |
| `fakeidp`, `testdb`, `storage/storagetest` | Test support: the fake identity provider, per-test databases, stored games brought to a late point of play or copied from the fixture game |
| `stagingcheck` | The staging check: tests of local staging as a whole |
| `deployer` | The deployer's commands. Of the packages below it, `deploy` holds the order of a deploy, `poller` decides what an environment that polls deploys, `monitoring` runs monitoring and shares nothing with a deploy but how Docker and the list of images are read, and `docker` alone runs the `docker` command |
| `deployscripts` | Tests of the deployer's program as a process, and of `deploy/scripts/publish` and the scripts in `scripts` |
| `gen` | Generated from `proto/`; never edited |

The front end, in `web/src/`:

| Folder | Role |
|---|---|
| `app` | `createApp`, the one way the app starts; routing; the services components reach with `useServices()` |
| `api` | The API client, its single error shape (`ApiError`) and trace ids |
| `live` | Live objects that hold each stream, its back-off and the reconnecting indicator, and the retrying of a paged list's calls |
| `game` | The game room page |
| `lobby` | The lobby page, at `/`, and its Join, Rejoin and Delete |
| `history` | A person's finished games: their rows and the history page at `/history` |
| `stats` | Facts drawn from every finished game, at `/stats` |
| `admin` | The admin pages: the users, granting and revoking the admin role, the audit log, the last deploy's report |
| `settings` | A person's settings and their page |
| `guide` | The player guide |
| `paging` | Lists fetched a page at a time, and their "Show more" |
| `dialog` | The modal dialogs pages share |
| `table` | Drawing the table, and its layout, calculated from the size available |
| `pages`, `session`, `toast`, `errors` | Other pages, who is signed in, error toasts, how an error is shown |
| `i18n` | Locales and message files; every word on screen comes from these |
| `styles` | Design tokens and global styles |
| `test` | The fake server, fake clock and helpers tests share |
| `build` | Stamps the page with its build id, for the build and the check of it |
| `dev` | Development-only pages, kept out of the production build |
| `gen` | Generated from `proto/`; never edited |

Elsewhere: `proto/nommie/v1/` defines the API, and `scripts/generate`
produces both `gen` folders from it; `deploy/` holds the images, stack files
and Caddyfile of every environment (`docs/deployment.md`) and the Compose
file of monitoring (`docs/monitoring.md`), and `deploy/scripts/publish`
publishes the page, in the front end's image; `dev/` holds what a developer's machine needs to run the
app, Postgres's Compose file and throwaway secrets, and none of it ships;
`scripts/` holds the tools every check runs through; the `justfile` names
the everyday commands.

## Where a change goes

- **A rule of play or of the table:** `internal/engine` alone, with its
  specification tests. `docs/game-rules.md` is the specification of play and
  `docs/table-rules.md` that of the table.
  If the page or an AI needs to know the outcome, add it to the view. The
  player guide's `guide` messages describe the rules too, in every language.
- **An action on a game:** the call in `proto/nommie/v1/game_service.proto`,
  then `scripts/generate`; a handler in `internal/api/game.go` going through
  `move` or `changeTable`, which announce the change and trigger AI moves
  without more code; a line in `gameActions`
  (`internal/api/gameerrors_integration_test.go`). Nothing in the
  interceptor.
- **A new service:** register it in `api.NewHandler`, so the limits, the
  interceptor and the size limit cover it.
- **An error code:** defined in the change that first returns it. A new rule
  error fails the lint until `ruleCode` names it; a new code fails it until
  `apierror.CategoryOf` gives it a category; the page needs a message for it
  in every locale.
- **The schema:** edit `internal/storage/migrations/0001_initial.sql` in
  place, write queries in `internal/storage/queries`, run `scripts/generate`,
  and change the loader and writer. A query of the loader is also added to
  the batch in `internal/storage/fetch.go`, and takes the game's id alone. Then `just db-reset` rebuilds the
  development database; the test databases are rebuilt on every run. A stored value derived from a rule must
  be checked by the replay test (`internal/storage/derived_test.go`).
- **Removing from the schema** once it is frozen at go-live waits a release:
  the old backend runs on the new schema during a deploy, so the version
  already deployed must have stopped using what goes.
  `scripts/check-removals` checks this. Review must catch what it cannot
  see: a column whose type changes, a `NOT NULL` column added with no
  default, an enum that loses a value or is replaced, and a column that
  keeps its name and changes its meaning.
- **A stream:** its logic in a package of its own beside the existing
  three, free of the transport, run by `liveness.Follow`;
  a thin handler in `internal/api`. In the page, a live object in
  `web/src/live`.
- **Text on screen:** a key in `web/src/i18n/messages/en-GB.json` and the
  same key in every other locale. A lint rule refuses literal text in
  components.

## Tools

The back end uses a library for each job:

- **pgx** is the Postgres driver.
- **sqlc** writes the Go code for the queries from the SQL in
  `storage/queries`, checking each query against the schema as it does.
- **goose** applies the migrations, in `cmd/migrate`, for every environment.
  It records each migration it has run, so an edited migration is not run
  again on a database that already has it: that database is recreated
  (`docs/deployment.md`, "A new database before go-live").
- **goose and sqlc read the same schema file,** so the schema is defined in
  one place. From go-live the migrations are append-only: a change is a new
  numbered file, and the first is never edited. Before go-live the schema
  is that one file, edited in place.
- **Connect** with **protobuf** carries the API (`docs/api.md`).

## Topic documents

| Area | Document |
|---|---|
| The rules of play | `docs/game-rules.md` |
| The rules of the table | `docs/table-rules.md` |
| Calls, errors and rate limits | `docs/api.md` |
| Announcements, streams and shutdown | `docs/live-updates.md` |
| Sign-in and sessions | `docs/sign-in.md` |
| The simulator | `docs/simulator.md` |
| The front end's structure | `docs/web-app.md` |
| Streams in the page | `docs/live-state.md` |
| The lobby | `docs/lobby.md` |
| The game room | `docs/game-room.md` |
| A person's settings in the page | `docs/settings.md` |
| The table's layout | `docs/table-layout.md` |
| Tests | `docs/testing.md` |
| Worktrees | `docs/worktrees.md` |
| How every environment runs: the images, the stacks and a deploy | `docs/deployment.md` |
| Running a public environment, task by task | `docs/operator-guide.md` |
| What a host must provide to run the stack, and its own jobs | `docs/deployment-host.md` |
| Pinned tools, the machines the work runs on, CI and the repository on GitHub | `docs/development.md` |
| How to measure where a test run's time goes, and ideas for shortening it | `docs/test-speed.md` |
| Why the lasting choices were made | `docs/adr/` |
