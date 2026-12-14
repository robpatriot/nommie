# Faster recovery from a silent network

## Goal

A stream attempt that starts on a network path already dead receives
nothing, and the page waits out the full 25 s silence limit and then a
back-off wait before it tries again. After a silent outage this holds
recovery up by as much as 37.5 s once the network is back, and the browser
test of a bid made during silence sometimes takes 41 s of its 60 s limit.

This unit makes the page give up sooner on an attempt that has delivered
nothing, and open a stream again at once after any teardown for silence.
It changes the page's stream loop, its unit tests, the limits of the
browser tests and the documents. It changes nothing on the server and
nothing about moves.

### Background the rest depends on

- Chromium checks an HTTP/2 connection only when a request starts on it
  more than 10 s after the last byte was received. It then sends a ping,
  and 10 s later, if still nothing has been received, drops the connection
  and fails every request on it with a network error. Aborting a request
  neither triggers nor cancels this. A page cannot make the browser open a
  new connection any other way.
- So recovery from a dead connection needs one request started more than
  10 s after the last byte, then 10 s, then one more attempt, which opens a
  new connection.
- Every stream's first message is sent as soon as the stream opens
  (`docs/live-updates.md`): a snapshot or heartbeat on `WatchGame`, the
  account on `WatchUser`, the lists or a heartbeat on `WatchLobby`. Each
  read the server makes for it has three seconds. An attempt that has
  delivered nothing after 12 s is therefore dead.
- In the browser tests the page's clock is jumped forward while Chromium's
  runs in real time. The page's 25 s then passes in about 3 s of real time,
  so its retries can all start within Chromium's 10 s and trigger no check.
  That is why the slow case shows in about one run in five there. In real
  time the same fault needs an attempt that starts within 10 s of a silent
  death, such as a game's page opened just after it, or an attempt left
  hanging when the network returns.

## Acceptance criteria

Unit tests, on the fake clock, through `watchGame` with `driveStreams()`
(`web/src/test/drivenStreams.ts`) as `web/src/live/liveGame.test.ts`
already does. "At once" means with no further time passed on the clock. The fake
clock's `advance` lets the work a timer starts finish before it returns,
so a teardown that reopens at once shows as one more entry in
`streams.requests` when the `advance` that reaches the limit returns, with
`streams.open()` still 1. "Torn down" below is shown that way, and "still
open" by `streams.requests` not having grown.
`FIRST_MESSAGE_LIMIT_MS` is the new constant, 12 000.

1. An attempt that delivers no message is still open
   `FIRST_MESSAGE_LIMIT_MS - 1` after it was opened, and is torn down at
   `FIRST_MESSAGE_LIMIT_MS`.
2. After that teardown the next stream is opened at once, asking for the
   version held.
3. Five attempts in a row that deliver nothing are opened exactly
   `FIRST_MESSAGE_LIMIT_MS` apart: the wait between them does not grow.
4. A teardown for silence leaves the back-off as it was. A stream that
   fails with `SERVICE_UNAVAILABLE` is retried after `FIRST_RETRY_MS`; that
   attempt delivers nothing, is torn down and reopened at once; that one
   fails with `SERVICE_UNAVAILABLE` and is retried after
   `2 * FIRST_RETRY_MS`, not sooner and not after `FIRST_RETRY_MS` or
   `4 * FIRST_RETRY_MS`. Jitter is off in these tests (`random` returns
   0.5).
5. A stream that has delivered a message is not held to the shorter
   limit: it is still open `SILENCE_LIMIT_MS - 1` after its last message,
   and torn down `SILENCE_LIMIT_MS` after it.
6. A first message that arrives `FIRST_MESSAGE_LIMIT_MS - 1` after the
   attempt opened keeps it: the stream is then still open
   `SILENCE_LIMIT_MS - 1` after that message.
7. After the teardown of a stream that had delivered, the next stream is
   opened at once, asking for the version held. No `FIRST_RETRY_MS` wait
   comes first.
8. A teardown for silence, at either limit, is reported to the indicator
   as `NETWORK_ERROR`: with an attempt that never delivers,
   `connectivity.get().failure?.code` is `"NETWORK_ERROR"` once
   `FIRST_MESSAGE_LIMIT_MS` has passed.
9. A live game closed while an attempt is silent opens no further stream,
   however far the clock is advanced.
10. A stream that fails with an error, or that the server ends before its
    first message, waits by the back-off as before: the existing tests of
    both still pass unchanged. The one existing test that changes is "is
    torn down after the silence limit, not before, and reopened from the
    version held".

Browser tests, `web/e2e/networkFaults.spec.ts`, run as configured
(`trace: "retain-on-failure"` in `web/e2e/playwright.config.ts`), without
`--trace on`, which slows a run enough to hide a timing fault:

11. "a connection that dies without a word is left by the page unaided"
    passes with `STRAND_RECOVERY_MS` at 45 000.
12. "a move made while the network is silent is not lost" passes with
    `SILENT_RECOVERY_MS` at 30 000.
13. Named check: the file's three tests pass five times in a row,
    `scripts/test e2e --browser -v -- --repeat-each 5 networkFaults.spec.ts`.
    `-v` shows each test's whole duration; record the five durations of
    the silent-bid test in Notes.

## Decisions

1. **An attempt has a shorter limit for its first message: 12 s.** The
   server answers a new stream at once, so nothing after 12 s means the
   path is dead, and waiting 25 s gains nothing. 12 s is above the 10 s
   after which Chromium checks a connection, so the attempt that follows a
   silent one always starts the browser's check, and it leaves room for the
   server's three-second reads and a slow connect.
   - Rejected: lowering `SILENCE_LIMIT_MS` for the whole stream. An open
     stream is silent for 10 s between heartbeats by design, and the limit
     of two missed heartbeats is what keeps a slow network from tearing
     down a working stream.
   - Rejected: 10 s or less. The next attempt could start within
     Chromium's 10 s and trigger no check.
   - Rejected: leaving the page alone and recording the slow case as the
     test's own doing. The real cases above would stay as they are.
2. **A stream torn down for silence, at either limit, is opened again at
   once, and the back-off is neither advanced nor reset.** The silence was
   itself the wait: such attempts are at least 12 s apart, which is longer
   than the back-off's cap, so there is no tight loop to guard against.
   Without this the shorter limit gains little: more attempts fail during
   an outage, the back-off reaches its cap sooner, and its 10 s waits use
   up what the limit saved. One rule covers both limits so there is one
   thing to state and to test; for a stream that had delivered, the only
   change is the loss of a 0.5 s wait.
   - Rejected: reopening at once only after the first-message teardown.
     Two rules for one event.
   - Rejected: resetting the back-off on a silent teardown. A server that
     fails fast between silent attempts would then be retried at the
     shortest wait for ever.
3. **Moves are left alone.** A move's call has no limit of its own and
   hangs on a dead connection, but it is freed with a network error when
   Chromium drops the connection, and its own back-off then starts at
   0.5 s. A limit on the call would send a move again while its first
   attempt may still land, for a gain of a few seconds in one case.
4. **No ADR.** This refines how the page decides a stream is dead, which
   record 18 already settles; it is one constant and one branch, cheap to
   change, and the code's comments carry the reason.

## Affected

### Binding

- `web/src/live/timings.ts`: a new exported constant
  `FIRST_MESSAGE_LIMIT_MS = 12_000`. Its comment says why it is above 10 s
  and that it relies on every stream's first message being sent at once.
  `SILENCE_LIMIT_MS` and every other timing keep their values.
- `web/src/live/liveStream.ts`, the behaviour of `startLiveStream`:
  - Until an attempt delivers its first message, it is torn down after
    `FIRST_MESSAGE_LIMIT_MS`. From the first message on, it is torn down
    after `SILENCE_LIMIT_MS` with nothing received, as now.
  - After a teardown for silence the next attempt starts with no wait. The
    `Backoff` is not touched: no `next()`, `after()` or `reset()`.
  - The teardown is still reported with `source.down(error)`, the error
    being `NETWORK_ERROR`, and `isFinal` is not consulted for it.
  - Every other outcome behaves as now: an error waits by the back-off, a
    stream ended before its first message waits by the back-off, one ended
    after it reopens at once, and the back-off is reset only by a first
    message.
  - `LiveStreamOptions`, `LiveDeps`, `LiveStream` and `Receipt` do not
    change, so `liveGame.ts` and `liveUser.ts` are not edited.
- `web/src/live/pendingMove.ts`, `backoff.ts`, `pause.ts` and
  `connectivity.ts` do not change.
- Nothing under `internal/`, `proto/` or `web/src/gen/` changes.
- `web/e2e/networkFaults.spec.ts`: `STRAND_RECOVERY_MS` is 45 000 and
  `SILENT_RECOVERY_MS` is 30 000. Each limit's comment gives its sum from
  the timings, as the file's comments do now, and the opening comment
  names `FIRST_MESSAGE_LIMIT_MS`. The three tests still check what they
  check now; no assertion is weakened or removed. `web/e2e/forwarder.ts`
  does not change.
- Documents:
  - `docs/live-state.md`: "Keeping a stream open" states both limits and
    that a teardown for silence reopens at once and leaves the back-off
    alone; "The back-off" no longer says a wait follows a failure
    "whatever the failure"; "In a real browser" matches the tests as they
    then stand. Add `FIRST_MESSAGE_LIMIT_MS` and `SILENCE_LIMIT_MS` where
    the timings are listed.
  - `docs/live-updates.md`: under "The game stream", "Opening", state that
    the first message is sent as soon as the stream opens and that the
    page's limit for a first message depends on it; the user and lobby
    streams follow the game stream in this.
  - `docs/setup/frontend-stream.md`: remove the paragraph and bullet of
    the network-fault follow-up under "The steps left" and the sentence
    in part 1 that says the follow-up's stream changes `web/e2e` too. Add
    to the list near the end of the file, beside the entry on
    `DEBUG=pw:api`: Chromium's rule for a dead HTTP/2 connection (the
    first two bullets of "Background" above); that Playwright's clock
    jumps the page's time and not the browser's, so a page limit passed
    in a jump does not bring the browser's check any nearer; and anything
    found during implementation.
  - `docs/setup/handover-to-claude-code.md`: the front end's status line
    and "The order of work from here" no longer name the follow-up.

### Suggested shape

`web/src/live/liveStream.ts`:

- In `attempt`, `listen` takes the limit:
  `listen(FIRST_MESSAGE_LIMIT_MS)` before the loop and
  `listen(SILENCE_LIMIT_MS)` on each message.
- `Outcome` gains `{ kind: "silent"; error: ApiError }`, returned from the
  `catch` when `silence.fired`, in place of the `failed` outcome it
  returns there now.
- In `run`, a `silent` outcome calls `source.down(outcome.error)` and
  leaves `wait` at zero. The `failed` branch is as now.
- The function's doc comment gains the two rules.

`web/src/live/liveGame.test.ts`:

- The existing test "is torn down after the silence limit, not before,
  and reopened from the version held" changes: the reopen follows
  `clock.advance(0)`, not `advance(FIRST_RETRY_MS)`. Its
  `expect(s.streams.open()).toBe(0)` after `advance(1)` no longer holds,
  since the next stream is open by then: replace it and the lines after
  it with a check that `versionsAsked()` is `[0n, 3n]` once `advance(1)`
  returns. It then covers criteria 5 and 7.
- New tests for criteria 1 to 4, 6, 8 and 9 beside it, in the block "a
  connection that is dead but open". `driveStreams()` leaves each stream
  silent until the test acts, and `streams.fail(serverError(...))` fails
  the latest.

`web/e2e/networkFaults.spec.ts`:

- `STRAND_RECOVERY_MS`: 25 s silence + about 10 s for the browser to drop
  the connection + 0.625 s, the first retry wait with jitter = about
  35.6 s, with a margin: 45 s.
- `SILENT_RECOVERY_MS`: 12 s for the attempt left hanging + about 10 s
  for the browser + 0.625 s = about 22.6 s, with a margin: 30 s.
- `SILENT_RESTORED_JUMP_MS` (40 s) was the 25 s of a hanging attempt plus
  the longest retry wait. Neither applies now. Reduce it to 15 s: the
  12 s first-message limit of the attempt left hanging, with a margin.
  The jump stays, so `docs/live-state.md` still says the clock is passed
  once after the path returns.
- The other constants (`REFUSED_JUMP_MS`, `OUTAGE_JUMP_MS`,
  `RESTORED_JUMP_MS`, `RESTORED_RECOVERY_MS`, `SILENT_JUMP_MS`) come from
  timings that do not change. In the second test the path is refused, so
  attempts fail fast and wait by the back-off as now.

## Open questions

None.

## Tasks

- [ ] Add `FIRST_MESSAGE_LIMIT_MS` to `web/src/live/timings.ts`.
- [ ] Change `attempt` and `run` in `web/src/live/liveStream.ts`.
- [ ] Have the test engineer write the unit tests of criteria 1 to 9 in
      `web/src/live/liveGame.test.ts`, naming to it the existing test
      that changes. Check its diff, then plant faults: the first-message
      limit set to `SILENCE_LIMIT_MS`; a back-off wait after a silent
      teardown; `backoff.next()` called on a silent teardown;
      `backoff.reset()` called on one.
- [ ] `scripts/test frontend --unit`.
- [ ] Change the limits and comments of `web/e2e/networkFaults.spec.ts`.
- [ ] Run the named check of criterion 13 and record the times in Notes.
      If any run of any of the three tests fails, stop and raise it, and
      do not raise a limit to make it pass: the reckoning behind the
      limits was made from reading Chromium's source and has not been
      measured. Setting `DEBUG=pw:api` for a further run prints the time
      each wait took, which shows where the time went.
- [ ] Update `docs/live-state.md` and `docs/live-updates.md`.
- [ ] Update `docs/setup/frontend-stream.md` and
      `docs/setup/handover-to-claude-code.md`.
- [ ] `scripts/generate` changes nothing; `scripts/vuln`.
- [ ] Request the code review.

## Notes
