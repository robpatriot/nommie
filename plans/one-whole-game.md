# One whole game in the integration tier

## Goal

The backend integration tier plays one whole game:
`TestAWholeGamePlayedThroughTheAPI` in `internal/api`. Every other test
that needs a finished game, or a game late in play, takes a copy of a
fixture game made once per run, and every test that checks each move
checks a short stretch of play. The point is CI time: the `checks` job is
what merges wait on, and the integration tier played 35 whole games
(about 866 saves each) and 4 more from round 26, each of those saving
rounds 1 to 25 one move at a time first.

The unit changes test code, test support code and `scripts/test` only. No
production code changes.

## Acceptance criteria

The fixture:

1. Every integration run, targeted or whole, builds the fixture in the
   template database after migrating it and before cloning the shared
   database from it. The fixture is one finished game, played with
   `storage.Save` from a fixed seed, each move being the first legal move
   the engine offers the seat to act.
2. Before the fixture is kept, it is loaded with `storage.Load` and must
   equal the game the moves made (`reflect.DeepEqual`), as
   `storagetest.Advance` checks. If building fails, or this check fails,
   `scripts/test` stops before any test runs, with a message that says the
   fixture could not be built and why.
3. The fixture's rows are held in a schema named `fixture`, never in the
   game tables. After the build, `users`, `games` and every table that
   refers to them are empty in the template, and their identity columns
   start again from 1. The tests that count every user or list every
   game pass unchanged: those in `internal/testdb/testdb_test.go`, the
   user count in `internal/storage/accounts_test.go`, the user and admin
   counts in `internal/auth/flow_integration_test.go`, the API's
   `countUsers`, the admin search in
   `internal/api/adminsearch_integration_test.go`, the storage lobby test
   in `internal/storage/lobbycreated_test.go`, and the game service's
   lobby and `StartedWithAI` tests.
4. The run's peak of test databases does not grow: the fixture adds no
   database.

The copy helper, `storagetest.CopyFinished(t, db, storagetest.Copy{…})`:

5. It works on a pool and inside a transaction, so the storage tests in
   `testdb.Tx` and the API and game-service tests on `testdb.New` both use
   it. Inside a transaction, the copy is part of it and is rolled back
   with it.
6. With `Round` zero it makes a finished game: every round, bid, trick,
   play, round score and result row of the fixture under a new game id.
   With `Round` N (2 to 26) it makes the game at the start of round N's
   bidding: rounds 1 to N−1 whole, round N's row with no trump, no bids,
   tricks or plays in round N, no results, phase `bidding`, no end time.
7. The copy's name, host, seats and times are those the test gives. A seat
   is an `engine.Human{Player, Joined}` or an `engine.AI` with its labels
   and version; an AI with `Original.Player` set is a human's seat played
   for them since they left. The fixture's own players are never copied.
   `created_at`, `started_at` and `ended_at` are the given times
   (`ended_at` null for a copy at round N). The `created_at` of every
   copied `rounds`, `bids` and `plays` row is the start time.
8. A copy at round N marks as waiting, since the start time, each human the
   loaded game waits on (`engine.WaitingOn`), as a save would. A finished
   copy marks nobody.
9. The copy's version is the fixture's version at that point: the final
   version for a finished copy, the version at which round N's bidding
   began for a copy at round N.
10. A copy has no stand-in rows.
11. The helper loads the copy once and fails the calling test if it does not
    load or is not in the phase asked for (finished, or bidding in round N).
    It returns the loaded `storage.Game`.
12. Two copies made one after the other have ids in that order, so two
    copies with the same end time tie as two games ending at once do.

The tests. Each one keeps checking what it checks now; only where its
game comes from, or how far it plays, changes.

13. `TestAWholeGamePlayedThroughTheAPI` is unchanged, and it is the only
    test in the tier that plays a game from its start to its finish.
14. Storage, finished games from copies:
    - `TestFinishedGamesOfAUser`: four copies. `early`, `late` twice with
      one end time (a tie, broken by id as now), and `latest` with an AI
      in the user's seat whose `Original.Player` is the user, standing for
      the game they left part-way. Scores and winners are checked against
      the totals and winners the engine gives for the loaded copy. The
      abandoned game and the game in progress are made as now.
    - `TestLoadRefusesDamagedFinishedGame`: a copy, damaged as now.
    - `TestLoadRefusesAStartedGameWithAFreeSeat`, subtest "finished": a
      copy, damaged as now. The other subtests are unchanged.
    - `TestWaitingGamesNeverListsFinishedOrAbandonedGames`: a copy hosted
      by the test's user, with the test's two humans seated.
15. Storage, every move in stretches:
    - `TestFullGameRoundTrips` is renamed `TestEveryMoveRoundTrips`. It
      saves and loads back every move (the `table` helper's `save`) over
      three stretches, each a subtest: round 1 from the start of a new
      game until round 2's bidding begins, once for each of the seeds it
      uses now (1 to 3); a copy at round 15 (the last 2-card round) until
      round 17's bidding begins; a copy at round 26 to the finish. The
      copies run once each, since every copy has the same deal. Moves are
      drawn at random from the legal ones, as now. A copy's seats are
      those `startedTable` gives now: two new users, the first hosting,
      and two `cautious` AIs; its created and started times are one fixed
      instant the test chooses. At the finish it checks
      what it checks now: 26 completed rounds, 26 × 4 score rows, the
      version equal to the copy's version plus the saves made, the stored
      version equal to the loaded one, `checkDerived` and `checkTimes`.
    - `TestTheLastTrickIsStoredAndLoadedBack`: the same three stretches
      and copies, the round-1 stretch over the seeds it uses now (1 and
      2), checking after every move as now. Where a stretch starts from a
      copy, the test's model starts with round N, N−1 rounds completed,
      round N's dealer read from its `rounds` row, and the expected last
      trick read from the `tricks` and `plays` rows of round N−1's final
      trick, all by SQL, not by `storage.Load`. At the finish it checks
      what it checks now.
    - `TestMarkerMatchesEngineThroughAWholeGame` is renamed
      `TestMarkerMatchesEngineThroughPlay`. Its steps up to taking the seat
      back are unchanged; after that it plays to the end of that round. A
      second part takes a copy at round 26 with part one's three users and
      AI in the seats they held at part one's start, created and started
      at the instant part one's clock has reached, so the `run` model's
      waits begin then. It plays it to the finish checking the marker and the wait times after
      every move, and checks that the finished game marks nobody. The
      assertion that some wait continued across a move holds over the two
      parts together.
16. Storage, stopping where the case ends:
    - `TestMarkerWhenAHumanLeavesWhileDueAndTakesTheSeatBack` stops once
      the human has taken the seat back and has been checked marked when
      next due.
    - `TestAGameInWhichNobodyLeavesHasNoStandInRows` plays until round 2's
      bidding begins.
    - `TestOnlyTheStandInsSeatHasRows` leaves, then plays until round 2's
      bidding begins. Its checks are unchanged.
    - `TestAReturnStopsTheRecordingAndKeepsTheRows` stops as soon as the
      returned human has moved once, instead of at the finish.
    - `TestTheRowsAreExactlyTheStandInMoves` stops when round 14's bidding
      begins, after its schedule, which is unchanged. Its checks are
      unchanged.
17. Game service:
    - `TestStartedWithAIListsStartedGamesWithAnAISeatAndNoOthers`,
      `TestDeleteRefusedForAFinishedGame` and
      `TestLobbyGamesListsTheGamesNotOver` take their finished game from a
      copy with the seats each needs.
    - `TestOnlyTheMoveThatFinishesAGameIsMarkedForTheLobby` and
      `TestAIDueFollowsTheSeatToActThroughAGame` play their first part as
      now. Their last round is a separate copy at round 26, with the same
      users and AI labels as the first game, played through the service to
      the finish. Their counts and checks hold over both parts.
    - `TestTheLastRoundFinishesTheGameThroughTheService` starts from a copy
      at round 26.
18. API:
    - `TestFinishedGamesArePagedNewestFirst`: two copies with the four
      people and two end times.
    - `TestAnAdminDeletesAFinishedOrAbandonedGame`: a copy in each of the
      three "finished" subtests.
    - `TestARefusedDeleteChangesNothingAndAddsNoEntry`: a copy.
    - `TestASnapshotCarriesEachAIsVersionInEveryPhase`: the phases of play
      are reached with `storagetest.Advance` as now; the finished phase is
      a copy with the same three version-1 AI seats and the same human.
    - `TestTheLobbyAndTheFinishedGamesSendNoAIVersion`: a copy with three
      AI seats.
    - `TestAnAISeatCarriesItsLabelAndNameEverywhere`: the finished part is
      a copy with three "random" AI seats.
    - `TestCompletedRoundsStateTheirHandSizeChooserAndMadeBids`, subtest
      "a finished game": a copy. The other subtests are unchanged.
    - `TestAHumanAloneCanPlayTheLastRoundWithThreeAIPlayersToTheFinish`: a
      copy at round 26 with the human and three AI seats of real
      personalities. As now, `storagetest.Advance` then moves it until a
      human is waited on, so no AI move is left for the runner to find,
      and the runner plays it to the finish.
19. `storagetest.Advance` stays, with its behaviour unchanged, for the API
    and game-service tests that move a game a short way.
20. Each changed test still fails when its case is broken: shown by
    planting faults one at a time (see Tasks).
21. The full integration run (`scripts/test backend --integration`) passes,
    and its time on the development machine, over at least three runs
    after a discarded first, is recorded in `docs/setup/test-speed.md`.
    The baseline, measured the same way before the change, was 23.7 to
    25.1 s for the run, with `internal/api` 20.5 to 21.9 s,
    `internal/storage` 14.9 to 15.3 s and `internal/gameservice` 11.9 to
    12.6 s.

## Decisions

1. **A copy of a fixture, not rows written in bulk.** ADR. The fixture's
   rows are written by `storage.Save`, so a copy can hold only rows that
   Save writes. Rejected: a helper that writes a game's rows in bulk,
   which is a second implementation of Save's rows and drifts silently
   when Save changes.
2. **Built every run, not stored in the repository.** ADR (with 1). Until
   go-live the schema is edited in place, and the fixture's rows depend on
   the schema, on Save and on the engine (the deal from the seed, the
   scores, the last trick). Load does not replay a game, so a stale stored
   fixture would still load and tests would pass on rows today's code
   could not write. Rejected: a committed SQL file, which would need a
   generate step and a CI check that plays the game anyway. Building costs
   one game per run before the tests start; if that is ever worth
   reducing, building it while `go test` compiles, or caching it by a hash
   of its inputs, comes first.
3. **Held in a schema of its own.** ADR (with 1). Tests count every user
   and list every game; a fixture in the game tables would change what
   they see. Rejected: the fixture in the game tables with those tests
   changed to filter it out, which touches about eight unrelated tests and
   every later test that lists everything.
4. **What a copy may vary:** name, host, seats, created, started and ended
   times, and the round it stops at. Every copy has the one deal and the
   one result. Rejected: several fixtures with different deals, a whole
   game each per run, for the one case of a list showing one game's scores
   against another's.
5. **No stand-in rows on a copy.** A copy with a human's seat left part-way
   has the seat row such a game has but not the record of the stand-in's
   moves. No test of a copied game reads those rows; the stand-in tests
   play their own games.
6. **A test keeps a whole game only if its case holds over all 26 rounds
   together and neither a copy nor a short stretch can show it.** Saving
   and loading every move is not such a reason: every kind of move and
   every boundary (a trick, a round, the next round, the finish) occurs in
   a short stretch, loading reads rows the same way in any round, and the
   whole-game API test saves and loads every move of one game. The
   stretches chosen cover the first round from the start, the last 2-card
   round (15) and the step out of it into round 16, and the last round to
   the finish.
   No storage test keeps a whole game.
7. **The copy helper has no tests of its own.** It is test support, like
   Advance, which has none. It guards itself: the fixture is checked once
   when built (criterion 2) and each copy is loaded and its phase checked
   (criterion 11). A copying fault shows up in the tests that use copies,
   chiefly the every-move stretches, which save and load on top of one.
8. **`TestTheRowsAreExactlyTheStandInMoves` keeps its schedule** (events in
   rounds 1 to 13) and only stops after it. Packing the schedule into
   fewer rounds would shorten each absence, and the test requires a
   stand-in to choose a trump, which needs it to win a bid while away: the
   seeds might then need choosing for the case to occur. Worth reopening
   only if `internal/storage` comes close to pacing the run.

## Affected

### Binding

- `internal/storage/storagetest`: `CopyFinished` and `Copy` as in the
  acceptance criteria, with this signature:

  ```go
  type Copy struct {
      Name    string
      Host    engine.PlayerID               // zero: nobody holds the host's powers
      Seats   [engine.Seats]engine.Occupant // engine.Human or engine.AI
      Created time.Time
      Started time.Time
      Ended   time.Time // ignored for a copy at a round
      Round   int       // zero: finished; N: the start of round N's bidding
  }

  // Beginner is what both *pgxpool.Pool and pgx.Tx provide. On a pgx.Tx,
  // Begin makes a savepoint, so the copy joins the test's transaction.
  type Beginner interface {
      Begin(ctx context.Context) (pgx.Tx, error)
  }

  func CopyFinished(t testing.TB, db Beginner, c Copy) storage.Game
  ```

  `Advance`, `RoundBegun` and `Finished` keep their signatures and
  behaviour.
- `scripts/test`: builds the fixture in `prepare_test_databases`, between
  migrating the template and creating the shared database.
- No production code changes: nothing under `internal/` outside test files
  and `internal/storage/storagetest`, nor any `cmd/` program, nor the
  schema.
- `TestAWholeGamePlayedThroughTheAPI` is not changed.
- The tests listed in criteria 14 to 18 are changed as stated there and no
  others, except where a shared test helper they call changes.
- Docs: `docs/testing.md` ("Integration tests"), the line on
  `storagetest.Advance` in the same document,
  `docs/architecture.md`'s row for `storage/storagetest`,
  `docs/setup/test-speed.md` and the handover's status line.

### Suggested shape

- **The builder.** An exported `storagetest.BuildFixture(ctx, conn
  *pgx.Conn) error` holds the logic, and a thin `package main` at
  `internal/storage/storagetest/buildfixture/main.go`, behind
  `//go:build integration`, takes the template's URL as its one argument,
  connects and calls it. It is not under `cmd/`, which the images build
  from. `scripts/test` runs
  `go run -tags integration ./internal/storage/storagetest/buildfixture "$TEST_DB_SERVER/${test_db_run}template"`
  and prints its output on failure, as it does for the migration.
- **What the build does**, in one transaction:
  1. Create one user and a game with a fixed seed
     (`engine.NewPregame`, `storage.CreateGame`), add three AIs, set ready
     and start, as `startedTable` in `internal/storage/helpers_test.go`
     does (one human, three AIs). Each AI's version is copied from its
     seat at the start, as that file's `startGame` does.
  2. Play with the loop Advance uses: first legal move, `storage.Save`,
     until `Finished`. Before the first save of each round's bidding,
     record the game's version for that round number.
  3. Load and `reflect.DeepEqual` against the game the moves made.
  4. `CREATE SCHEMA fixture`; `CREATE TABLE fixture.<t> AS SELECT … FROM
     <t> WHERE game_id = $1` for `rounds`, `bids`, `tricks`, `plays`,
     `round_scores` and `game_results`, the same from `games` with
     `WHERE id = $1`, and
     `fixture.round_versions (number, version)` from step 2. Seats are
     not kept: every copy brings its own.
  5. `DELETE FROM games` (cascading), `DELETE FROM users` (cascading to
     `user_settings`), then `ALTER TABLE games ALTER COLUMN id RESTART`
     and the same for `users`.

  Factor the move loop so that Advance and the builder share it (an
  unexported function over a `pgx.Tx`).
- **The copy.** One `INSERT … SELECT` per table from `fixture`, in the
  order the foreign keys need: `games` (returning the new id), the seat
  rows built in Go from `Copy.Seats`, `rounds` (`number <= N`, with
  `trump` null on round N), `bids`, `tricks`, `plays` and `round_scores`
  (`round < N`), and `game_results` for a finished copy only. For `Round`
  zero, treat N as 27 in those conditions. All of it, the load, the
  phase check and, for a copy at a round, setting `waiting_since` on the
  waiting humans' seat rows, runs in the one transaction `db.Begin`
  returns, committed at the end.
- **`TestEveryMoveRoundTrips`.** The existing `table` helper
  (`internal/storage/helpers_test.go`) needs a way to begin from a loaded
  copy: a `tableFrom(t, tx, game storage.Game)` that sets `g` and the
  saves count's base. `play` with a stop condition instead of a count
  serves all three stretches.
- **`TestTheLastTrickIsStoredAndLoadedBack`.** Read the final trick of
  round N−1 with a query over `tricks` and `plays` for the copy's id,
  ordered by position, and turn it into the model's type.
- **The marker tests** use the `run` helper in
  `internal/storage/waiting_marker_test.go`; it needs to begin from a
  copy, with its model of who is waited on since when taken from the
  copy's start time.
- **Game-service and API users.** Copies take the user ids the test
  already made through its environment (`e.acc.pool` in the API tests,
  the env's pool in the game service). The API's `finishedAt` helper in
  `internal/api/finished_integration_test.go` becomes a copy, keeping its
  signature: created, started and ended are all `at`, the four people in
  seats 0 to 3 with `Joined` 1 to 4, the first hosting.

## Open questions

None.

## Tasks

- [ ] Factor Advance's move loop so that the builder can share it.
- [ ] Write `storagetest.BuildFixture` and `buildfixture/main.go`.
- [ ] Run the builder from `scripts/test`'s `prepare_test_databases`.
- [ ] Write `storagetest.Copy` and `CopyFinished`.
- [ ] Run the integration tier unchanged: everything passes with the
      fixture in the template (criterion 3).
- [ ] Write the shared test helpers the changed tests need, in this
      session: `tableFrom` and a `play` with a stop condition in
      `internal/storage/helpers_test.go`, `run` beginning from a copy in
      `internal/storage/waiting_marker_test.go`, stop conditions for
      `siGame` in `internal/storage/standin_helpers_test.go`, and
      `finishedAt` in `internal/api/finished_integration_test.go`.
- [ ] Name the tests of criteria 14 to 18 to the `test-engineer`
      subagent, with this plan's path, to change as stated there. Check
      `git status` and the diff after each run.
- [ ] Plant faults, one at a time, and confirm the changed tests catch
      them:
      - Save writes no `game_results` rows: the finished-games tests fail.
      - Save writes stand-in rows for a human's own move: the stand-in
        tests fail.
      - Save leaves `waiting_since` unchanged on a round's first bid: the
        marker tests fail.
      - Load drops the last trick at a round boundary, for every game but
        the one the fixture builder plays (it is game 1 in the template;
        guard the fault with that id), since the builder's own check would
        otherwise stop the run first: the last-trick test fails, in a
        stretch from a copy.
      - The game service marks every move for the lobby: the lobby-mark
        test fails in its round-26 part.
      Revert each.
- [ ] Confirm no test but `TestAWholeGamePlayedThroughTheAPI` plays from a
      game's start to its finish (`grep` for `Finished`, `toEnd`, `-1`
      plays and `RoundBegun(engine.Rounds)`).
- [ ] Measure: three or more full integration runs after a discarded
      first, by package and in total; also the fixture build's own time.
- [ ] Write the ADR for decisions 1 to 3, as one record.
- [ ] Update `docs/testing.md`, `docs/architecture.md`,
      `docs/setup/test-speed.md` (current state, not history; the "Open"
      item removed and the times updated) and the handover's status line.
- [ ] `scripts/generate --check` and `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch.

## Notes
