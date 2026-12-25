# Walkthrough

A guided tour of the codebase in numbered steps, from the rules of the game
outwards to the page. Take them in order, or pick out the steps a goal needs
by following what each builds on. Step 15 follows one move through every
layer and reviews the steps before it.

Each step gives:

- **Builds on:** the earlier steps it assumes.
- **Read:** the documents that describe the area. The walkthrough does not
  repeat them.
- **Start at:** where to open the code first.
- **See it work:** a command or a place to watch the area run. Tests run
  only through `scripts/test`; arguments for the runner go after `--`.

## 1. The shape of it

- **Builds on:** nothing.
- **Read:** `docs/architecture.md`, then `docs/web-app.md` (Running it).
- **Start at:** `cmd/server/main.go`, which builds every part of the server
  and owns shutdown; `internal/config`, the only reader of the environment;
  the `justfile`, which names the everyday commands.
- **See it work:** copy `.env.example` to `.env`, run `just dev`, and open
  `http://localhost:5173`. Later steps refer to this as the running app.

## 2. The rules of play

- **Builds on:** 1.
- **Read:** `docs/game-rules.md`, the specification the engine implements.
- **Start at:** no code yet. Play a game in the running app, with three AI
  seats.
- **See it work:** the running app.

## 3. The engine

- **Builds on:** 2.
- **Read:** `docs/architecture.md` (Ideas the code is built on).
- **Start at:** `engine.State` and the struct for each phase in
  `internal/engine/state.go` and `pregame.go`; `engine.Apply` in
  `apply.go`; `engine.ApplyTable` in `pregame.go`; `engine.LegalActions` in
  `legal.go`.
- **See it work:** `scripts/test backend --unit -- ./internal/engine`. The
  `*_spec_test.go` files read as the rules, and the property tests
  (`*_property_test.go`) play many random games.

## 4. Views and hidden information

- **Builds on:** 3.
- **Read:** the view entries in `docs/architecture.md` (Ideas the code is
  built on).
- **Start at:** `engine.ViewFor` and the `Viewer` functions in
  `internal/engine/view.go`; `ToAct` and `WaitingOn` in `state.go`.
- **See it work:** `internal/engine/view_property_test.go`, run as in
  step 3.

## 5. Storage

- **Builds on:** 3.
- **Read:** `docs/architecture.md` (Where a change goes: the schema).
- **Start at:** the schema, `internal/storage/migrations/0001_initial.sql`;
  the queries in `internal/storage/queries` and the code `sqlc` makes from
  them in `internal/storage/db`; `storage.Load` in `load.go`, the batch in
  `fetch.go`, and `storage.Save` in `save.go`.
- **See it work:** `scripts/test backend --integration -- ./internal/storage`.
  `roundtrip_test.go` saves and loads games; `derived_test.go` replays them
  to check stored values derived from the rules.

## 6. The game service

- **Builds on:** 5.
- **Read:** `docs/architecture.md` (Life of a move, point 4).
- **Start at:** `internal/gameservice/gameservice.go`: `Service.Move` and
  `Service.ChangeTable`, each one transaction that locks the game at its
  version, loads it, applies the action and saves it; `Service.View`.
- **See it work:**
  `scripts/test backend --integration -- ./internal/gameservice`.
  `concurrency_test.go` shows what the version is for.

## 7. The API contract

- **Builds on:** 1.
- **Read:** `docs/api.md` (Definitions and transport, The calls).
- **Start at:** `proto/nommie/v1/game_service.proto`, then the messages it
  uses in the other files beside it; `error.proto` for the error codes.
- **See it work:** `scripts/generate`, then the code it makes in
  `internal/gen` and `web/src/gen`. Neither is edited by hand.

## 8. The API layer

- **Builds on:** 6, 7.
- **Read:** `docs/api.md` (Who may call, Errors).
- **Start at:** `api.NewHandler` in `internal/api/api.go`; the interceptor
  in `interceptor.go`; the game calls in `game.go`; `gameError` in
  `gameerror.go`; the error type in `internal/apierror`.
- **See it work:** `scripts/test backend --integration -- ./internal/api`.
  `gameplay_integration_test.go` plays through the API as a page would.

## 9. Sign-in, sessions and rate limits

- **Builds on:** 8.
- **Read:** `docs/sign-in.md`; `docs/api.md` (Rate limits).
- **Start at:** `auth.Service.Middleware` and `auth.UserFrom` in
  `internal/auth/http.go`; `internal/auth/auth.go`; `api.LimitCalls` in
  `internal/api/interceptor.go`; `internal/ratelimit/http.go`.
- **See it work:** sign in to the running app through the fake identity
  provider; `scripts/test backend --unit -- ./internal/auth ./internal/ratelimit`.

## 10. Live updates

- **Builds on:** 8.
- **Read:** `docs/live-updates.md`.
- **Start at:** `internal/notify/notify.go`, announcements between
  processes over `LISTEN/NOTIFY`; `internal/gamestream/gamestream.go`, then
  `userstream` and `lobbystream`; `internal/liveness`, what they share;
  `internal/api/watch.go` and `snapshot.go`, the thin layer over them;
  `internal/openstreams`, which ends them with their session.
- **See it work:** `scripts/test backend --unit -- ./internal/gamestream`; open one
  game in two browser windows of the running app.

## 11. AI players and AI turns

- **Builds on:** 4, 6.
- **Read:** `docs/ai-turns.md`.
- **Start at:** `ai.TakeTurn` and `ai.Due` in `internal/ai/turn.go`; the
  Reckoner, the strong player, in `internal/ai/reckoner`, over the facts in
  `internal/ai/toolkit`; `internal/aiturns/aiturns.go`, which has
  AI moves made on the server when one is due.
- **See it work:** `scripts/test backend --unit -- ./internal/ai/...`; a game with AI
  seats in the running app; `just simulate` (step 17).

## 12. The front end's structure

- **Builds on:** 7.
- **Read:** `docs/web-app.md`.
- **Start at:** `web/src/main.tsx`; `createApp` in
  `web/src/app/createApp.tsx` and the services in `services.ts`; the client
  in `web/src/api/client.ts`; the messages in `web/src/i18n/messages`.
- **See it work:** the running app; `scripts/test frontend --unit -- src/app`.

## 13. Live state in the page

- **Builds on:** 10, 12.
- **Read:** `docs/live-state.md`.
- **Start at:** `web/src/live/liveStream.ts`, then `liveGame.ts`;
  `backoff.ts` and `ConnectionIndicator.tsx` for reconnecting.
- **See it work:** `scripts/test frontend --unit -- src/live`; with a game open,
  stop and restart the server. `just dev` stops everything when the server
  ends, so run `just run`, `just fakeidp` and `just run-web` on their own
  for this, and restart `just run`.

## 14. The game room and the table

- **Builds on:** 13.
- **Read:** `docs/game-room.md`, then `docs/table-layout.md`.
- **Start at:** `web/src/game/GameRoom.tsx` and `useGame.ts`;
  `web/src/table/Table.tsx`, `tableModel.ts` and `layout.ts`.
- **See it work:** the table gallery at `/dev/table` in the running app,
  which shows the table at many sizes and states;
  `scripts/test frontend --unit -- src/game src/table`.

## 15. The life of a move

- **Builds on:** 3 to 14.
- **Read:** `docs/architecture.md` (Life of a move).
- **Start at:** each point of that section in turn, opening the code it
  names.
- **See it work:** play a card in the running app with the server's log in
  view.

## 16. Tests

- **Builds on:** 3, 5, 12.
- **Read:** `docs/testing.md`.
- **Start at:** `scripts/test`; `internal/testdb`, which builds a database
  for each test; `internal/storage/storagetest`, stored games at a late
  point of play; the fake server and clock in `web/src/test`.
- **See it work:** `scripts/test --help`, then `scripts/test`.

## 17. The simulator and the development tools

- **Builds on:** 11.
- **Read:** `docs/simulator.md`; `docs/worktrees.md`.
- **Start at:** `cmd/simulator/main.go` and `internal/simulator/run.go`;
  `cmd/fakeidp`; the scripts in `scripts/`.
- **See it work:** `just simulate -games 20 reckoner random random random`, with
  the record redirected to a file outside the checkout.
