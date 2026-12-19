# A game stream starts an AI's move after a silence

## Goal

An AI player's move is started by the handler of the call that left the AI
to act, after the change commits. That hand-over can be lost while the
change stands, and a game then waits at an AI's turn until someone reopens
it or a server starts. Two ways it is lost:

- A call's three seconds run out while its commit is in flight. Postgres
  completes the commit; the driver stops waiting, closes the connection and
  returns the deadline's error. The handler returns that error before it
  announces the change or hands the game to the runner
  (`gameService.move`, `changeTable` and `DeleteGame` in
  `internal/api/game.go`). The page is answered `ERROR_CODE_TIMEOUT`, sends
  the move again, is answered `VERSION_CONFLICT` and drops the move quietly,
  which is right. The AI is never started. This was seen once, in
  `web/e2e/wholeGame.spec.ts` on a heavily loaded machine.
- A server ends outright between a commit and the hand-over, while the
  people watching hold streams on another server.

This unit gives the open game stream a second occasion to start the move:
a stream that reaches its silence check holding a game in which an AI is to
act hands the game to the runner, once for each version. AI players move at
once, so a game silent for ten seconds at an AI's turn was left behind,
however the hand-over was lost.

Nothing else changes. A call whose commit outlives its deadline still
answers `ERROR_CODE_TIMEOUT`, and the handlers are not changed.

## Acceptance criteria

All are behaviours of `gamestream.Streams.Run`, shown by unit tests in
`internal/gamestream` with the fakes already in
`internal/gamestream/gamestream_test.go` under `testing/synctest`.

Terms used below:

- "The silence" is `liveness.HeartbeatInterval` (10 seconds) in which the
  stream sent nothing; "the silence check" is what the stream does when it
  ends.
- "Handed over" means one call of `AITurns.Play` with the stream's game.
- Whether an AI is to act is what `Games.View` said (`Viewed.AIDue`) in the
  last read whose version the stream then held. It is fixed for a version:
  a test that changes it also changes the version, and has the stream read
  the game.

1. **An unannounced change that leaves an AI to act.** A stream is open on
   a game at version 5 with no AI to act, and nothing has been handed over.
   The game moves to version 6 with an AI to act, and no announcement
   arrives. After the silence the stream has sent the snapshot of version 6
   and the game has been handed over exactly once.
2. **An announced change after which the AI does not move.** A stream is
   open on a game at version 5 with no AI to act. The game moves to version
   6 with an AI to act and the announcement arrives. The stream sends the
   snapshot of version 6 and nothing is handed over at that moment. After
   the silence, with the game still at version 6, the stream has sent a
   heartbeat of version 6 and the game has been handed over exactly once.
3. **Once for each version.** In criteria 1 and 2, after two further
   silences with the game unchanged, the game has still been handed over
   exactly once.
4. **The opening counts.** A stream opens on a game at version 5 with an AI
   to act, holding nothing or holding version 5: the game is handed over at
   the opening, as now. After two silences with the game unchanged it has
   still been handed over exactly once.
5. **A later version is handed over again.** After criterion 4's opening,
   the game moves to version 6, still with an AI to act, and the
   announcement arrives. After the silence that follows the snapshot of
   version 6, the game has been handed over exactly twice.
6. **No AI to act, nothing handed over.** A stream open on a game with no
   AI to act hands nothing over at any silence check, whether the check
   finds the version unchanged or finds an unannounced change to a version
   with no AI to act.
7. **A run of AI moves that proceeds is left alone.** A stream is open on a
   game at version 5 with no AI to act. The game moves to version 6 with an
   AI to act and is announced; five seconds later it moves to version 7
   with no AI to act and is announced. After the silence that follows the
   snapshot of version 7, nothing has been handed over.
8. **A check that ends the stream hands nothing over.** When the silence
   check finds the game gone, when its read fails or outlasts its three
   seconds, or when the sink returns an error for the check's message, the
   stream ends as it does now and that check hands nothing over, even when
   an AI was to act in the game the stream held.
9. **The messages are unchanged.** The stream sends the messages it sends
   today. The check is that every existing test in
   `internal/gamestream/gamestream_test.go` and
   `internal/gamestream/disagree_test.go` passes with no edit, and that the
   new tests of criteria 1, 2 and 7 assert the messages those criteria
   name. No further test is written for this criterion.
10. `scripts/test backend --unit` passes.

`TestAStreamLooksForAnAIMoveOnlyWhenItOpens` in
`internal/gamestream/aiturns_test.go` asserts the rule this unit replaces,
and both of its subtests now fail by design. It is named to the test
engineer for replacement by tests of criteria 1 to 8. No other existing
test changes.

## Decisions

1. **A stream that reaches its silence check holding a game in which an AI
   is to act hands the game over, once for each version.** (ADR, amends
   record 55)
   - Reason: an AI moves as soon as its turn comes, so ten seconds of
     silence at an AI's turn means the hand-over was lost, whatever lost
     it. The rule needs no knowledge of the cause and covers both causes in
     the goal.
   - It adds a fourth occasion to the three that record 55
     (`docs/adr/0055-ai-moves-are-set-going-by-events-never-by-a-sweep.md`)
     says are the only ones. The decision is extended, not reversed: moves
     are still set going by events, never by a sweep, since no query is
     added and no timer, and the stream's silence check already runs. So
     record 55 is amended in place to name four occasions.
   - Rejected: **only when the silence check itself finds an unannounced
     change.** A stream can learn of an unannounced change another way:
     when a server's listening connection is replaced, every watcher is
     woken (`wakeAll` in `internal/notify/notify.go`), reads the game and
     sends the snapshot through the announcement path. The next silence
     check then finds nothing new and the AI is never started. A database
     in trouble is when the listener is replaced.
   - Rejected: **at every snapshot that shows an AI to act.** It adds one
     transaction for each watcher to every ordinary human move, competing
     with the runner for the game's lock, to save ten seconds in a rare
     failure.
   - Rejected: **the handler hands the game over, or announces, when its
     call times out.** It is faster, but does nothing for a server that
     ends outright, touches every handler, and cannot know who the change
     kept waiting or whether it altered the lobby.
   - Rejected: **finding out after a timeout whether the commit landed,**
     or wrapping `pgx.BeginFunc`. The check needs time the call has spent,
     against a database that has just been slow, and can itself time out,
     so a fallback is needed regardless. The page's repeat of the move at
     the same version already settles the doubt for the move itself.
2. **Once for each version, kept by the stream.**
   - Reason: the runner keeps no record of the games it is playing, and a
     task whose attempts cannot use the database tries again until the
     server stops. Without the limit, a game whose AI move keeps failing
     would gain a task from every stream every ten seconds.
   - The version at which the stream last handed the game over is held in
     the stream, in memory, and goes with it. A stream opened anew hands
     over at its opening, as now.
   - Rejected: a record in the runner of the games in hand. Record 55
     rejects it, and its reasons stand.
3. **Whether an AI is to act is remembered from the stream's own reads.**
   - Reason: the silence check reads only the game's version when nothing
     has changed, and stays that cheap. `Viewed.AIDue` depends on the
     game's state alone, so what the stream read at the version it holds is
     still true while the version stands.
   - Rejected: reading the whole game at every silence check.
4. **A fault in an AI's move may be attempted once more by each stream.**
   - The runner ends a task on a fault and does not try again. A stream
     that was sent the version at which the fault arose, and did not open
     at it, hands the game over once at its next silence check, and the
     fault is logged again. This is accepted: it is bounded by decision 2,
     and the rule does not tell a fault from a lost hand-over.
5. **No test reproduces a commit that outlives its call.**
   - Reason: the stream's rule does not depend on the cause, and the fakes
     show every case in fake time. Reproducing the cause needs a seam in
     `internal/gameservice` that only a test would use, and would show the
     behaviour of the driver and of Postgres.

## Affected

### Binding

- `internal/gamestream/gamestream.go`: the behaviour in the acceptance
  criteria. `Streams`, `New`, `Run` and the `Games`, `Notifier`, `AITurns`
  and `Sink` interfaces keep their signatures.
- The hand-over is made after the silence check has sent its message, with
  the stream's context, as the opening's is. `Play` returns at once, by
  its own contract, so the stream does not wait for the move. No test
  shows this: the fake's `Play` returns at once too.
- Not changed: `internal/api` (handlers and interceptor),
  `internal/gameservice`, `internal/aiturns` apart from comments, the
  page, the protobuf API, and what any call answers.
- Comments made true, each standing on its own and citing no record:
  - `internal/gamestream/gamestream.go`: the comment at the opening's
    hand-over, and a comment where the new hand-over is made giving its
    reason.
  - `internal/aiturns/aiturns.go`: the package comment's list of what
    notices a move is due; `Runner.Recover`'s "nothing else would move it
    until someone opened it", since a stream already open on the game now
    moves it too; `Runner.Play`'s "waits for a server to start or
    for someone to open it"; the comment in `play` on a fault, "until it is
    opened or a server starts"; and `Runner.announce`'s "at its next
    heartbeat", which is in fact the stream's check after ten seconds in
    which it sent nothing.
  - `internal/api/game.go`: `announce`'s "at its next heartbeat", for the
    same reason.
- Documents made true in the same change:
  - `docs/ai-turns.md`:
    - "The shape of it": "There is no timer and no repeated query" no
      longer holds as written; say that nothing searches for work and that
      the one timed occasion is the silence check a stream already makes.
    - "What sets a game going": a fourth row for the stream after a
      silence; the bullet "A stream looks only when it opens" replaced by
      the rule, once for each version; the bullet on what the other
      occasions recover extended to a hand-over lost while the change
      stands, naming a call whose commit landed after its time ran out.
    - "When an attempt fails": the fault bullet's "waits until someone
      opens it or a server starts" gains the stream's one further attempt
      (decision 4).
    - "What can leave a game waiting": now also needs nobody to be
      watching the game.
  - `docs/live-updates.md`, "The game stream", "While open": a bullet for
    the hand-over at the silence check, pointing to `docs/ai-turns.md`.
- `docs/adr/0055-ai-moves-are-set-going-by-events-never-by-a-sweep.md`:
  amended for decision 1 as `docs/adr/README.md` says. Its context,
  decision and consequences name four occasions, the fourth being an open
  stream's silence check, once for each version. What it says leaves a
  game waiting ("until someone opens it", "the next person to open it",
  "a server ended outright") is made true: a stream already open on the
  game now moves it too, and may make one further attempt after a fault
  (decision 4). Its alternatives gain the rejected options of decision 1.
  Its title and number are kept. No new record is written.
- No handover or track file needs a change: the fault is listed in none,
  and no next unit follows from this one.

### Suggested shape

In `internal/gamestream/gamestream.go`:

- `stream` gains two fields: `aiDue bool`, whether an AI is to act in the
  game at the version held, and `handed int64`, the version at which the
  stream last handed the game over (0 for never; a version is never 0).
- At the opening, set `st.aiDue = viewed.AIDue`; where `Play` is called
  there, set `st.handed = viewed.Version`. The opening may send a heartbeat
  and so not pass through `snapshot`, which is why `aiDue` is set there.
- `snapshot` sets `st.aiDue = viewed.AIDue` beside `st.held`.
- In `Run`'s loop, after the `silence.C` case has run `check` and the
  `err` and `gone` tests have passed:

  ```go
  if silent && st.aiDue && st.handed != st.held {
      s.aiTurns.Play(ctx, id)
      st.handed = st.held
  }
  ```

  where `silent` records that the `silence.C` case was taken. The
  announcement case never hands over.
- `check` needs no change: when it finds the version moved on it calls
  `update`, which sends through `snapshot` and so refreshes `aiDue`. When
  the game read whole is no newer than what is held
  (`internal/gamestream/disagree_test.go`), nothing is refreshed and what
  was remembered for the version held still applies.

## Open questions

None.

## Tasks

- [ ] Read `docs/ai-turns.md`, `docs/live-updates.md` ("The game stream"),
      record 55 and `docs/testing.md`.
- [ ] Change `internal/gamestream/gamestream.go`.
- [ ] Have the test engineer write the tests of criteria 1 to 8 in
      `internal/gamestream`, naming
      `TestAStreamLooksForAnAIMoveOnlyWhenItOpens` to it for replacement;
      then check its diff and plant faults as `docs/testing.md` says
      (for example: hand over at every silence check; hand over in the
      announcement case; never set `handed` at the opening).
- [ ] Run `scripts/test backend --unit`.
- [ ] Make the comments true (`internal/gamestream/gamestream.go`,
      `internal/aiturns/aiturns.go`, `internal/api/game.go`).
- [ ] Update `docs/ai-turns.md` and `docs/live-updates.md`.
- [ ] Amend record 55 for decision 1.
- [ ] Request the `code-reviewer` subagent and fix what it finds.
- [ ] Run `scripts/generate --check` and `scripts/vuln`.

## Notes
