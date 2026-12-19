# A deploy while a game is in play

The last unit of step 11 of the deployment track
(`docs/setup/deployment-stream.md`).

## Goal

Show, by an automated test, that a deploy replaces the backends under a game
in play with no harm: nobody is cut off for longer than a stream takes to
reconnect, no move is lost or made twice, old and new backends serve side by
side with no fault, and no call reaches a backend that is not yet ready or
is stopping.

The test is part of the release test, which runs only on a push to `main`.
It plays a game through a deploy that `TestReleaseDeployVersions` already
makes, and adds no deploy.

The unit also closes the one way a call could reach a stopping backend:
Caddy stops keeping connections to the backends open, so that Swarm chooses
a backend for every call.

Step 11 is a learning goal. When presenting the work, explain the reasoning
behind each choice in plain language, and do not assume familiarity with Go
or Swarm.

## Acceptance criteria

Terms used below:

- **The deploy** is the second one `TestReleaseDeployVersions` makes, from
  `v2030.1.1` (commit `c1`) to `v2030.1.2` (commit `c2`).
- **An old backend** is a task of the backend service whose image is
  `c1`'s; **a new backend** is one whose image is `c2`'s.
- **The two people** are two accounts the test signs in through the fake
  identity provider. Each plays one seat of a game whose other two seats
  hold AI players.
- **The window of both** runs from the first new backend's event of
  becoming healthy to the last old backend's event of exiting, both read
  from Docker's events.
- **The deploy's start** and **its return** are the instants, by the
  test's clock, just before `deploy-version` is run and just after it
  exits. The checks of the test's own records (criteria 6 to 13 and 17)
  use them as they are.
- **The logs read** are the backend service's log lines from 5 seconds
  before the deploy's start, by the test's clock, to the moment they are
  read, after criterion 5. The checks of the logs (criteria 14 to 16, 18
  and 19) cover all of those lines: the daemon's clock may differ a little
  from the test's, and a fault just outside the deploy is still a fault.
- **Answered by a backend** means the call succeeded, or failed with an
  error that carries the API's own detail (`nommie.v1.ErrorDetail`). Any
  other outcome, such as a 502, 503 or 504 written by Caddy or a broken
  connection, is not answered by a backend.

### The game during the deploy

1. A game with the two people and two AI players is started before the
   deploy begins and is in play when it begins. The AI players are the ones
   `AddAI` seats when none is chosen.
2. Each person holds one `WatchGame` stream on the game in play and one
   `WatchUser` stream for the whole of the deploy, and makes a move only
   from a snapshot that arrived on their own game stream and shows them to
   act. The move is the first allowed entry the snapshot offers: the first
   bid in `options` that is not refused, the first of `choices`, or the
   first of `playable`.
3. A person makes their move 100 ms after the snapshot that shows them to
   act arrives.
4. When a game finishes before the deploy returns, another is started at
   once with the same two people and two AI players, and play goes on in
   it.
5. When the deploy has returned, the people stop moving. The test then
   waits, for at most 10 seconds, until the game rests on a person's turn
   or is finished. A game that has not come to rest by then fails the
   test.

### Nobody is cut off

6. Each person's user stream, and each person's game stream, ends at least
   once during the deploy in the way a stopping server ends a stream: with
   no error and, for a game stream, no `deleted` message.
7. A stream that ends that way is opened again at once, a game stream with
   the last version the person holds and a user stream with the last token.
   The time from the end to the first message of the stream that replaces
   it is under 2 seconds, every time.
8. No stream ends with an error during the deploy, and no attempt to open
   one is refused. In particular none is answered `SERVICE_UNAVAILABLE`.
9. From the deploy's start to its return, the longest time between one
   snapshot with a new version and the next, on any game stream, is under
   2 seconds. Every snapshot counts, of a game not yet started too, and
   the time from the last snapshot of a finished game to the first of the
   game that follows it counts as any other.

### No move lost, none made twice

10. Every move a person sends is answered by a backend with success, and
    the version answered is the version sent plus one.
11. On each game stream the versions of one game never go down.
12. For each game played, the version at its end (criterion 5 for the last
    game, the finished state for an earlier one) less the version
    `StartGame` answered equals the number
    of moves the final snapshot shows: for each completed round, four bids,
    one choice of trump and four times its hand size in cards; for a round
    in progress, the bids made, plus one if trump is chosen, plus the cards
    played.
13. After criterion 5, `GetGame` answers each of the two people the same
    version as the last snapshot on that person's game stream.

### Old and new side by side, with no fault

14. In the window of both, at least 15 of the two people's moves (`Bid`,
    `ChooseTrump` and `PlayCard` request lines with status 200 in the
    logs read) were answered. A move is in the window when its request
    line's `time` is. With fewer, the test fails and its
    message says the run was inconclusive, with the count.
15. In the window of both, at least 5 of those moves were answered by an
    old backend and at least 5 by a new backend. With fewer of either, the
    test fails as inconclusive in the same way.
16. The logs read hold no
    request line with a status of 500 or above and no line at the level
    `ERROR`.

### No call to a backend that is not ready or is stopping

17. Every call the two people make from the deploy's start to its return
    is answered by a backend.
18. No new backend logged a request that began before the event of that
    backend becoming healthy. A request's beginning is the time of its
    request line less its `duration_ms`; a "stream opened" line counts by
    its own time.
19. The number of requests in the logs read that began on an old backend
    after the event of its stop signal is logged by the test, and fails
    nothing.

### What the test reports

20. On every run, pass or fail, the test logs: the longest gap of
    criterion 7, the longest stall of criterion 9, the counts of criteria
    14, 15 and 19, the number of games played and the length of the window
    of both.
21. The checks of criteria 6 to 19 are all made and every failure
    reported, not the first alone, so that one run shows everything that
    went wrong.
22. Every wait the test makes has a limit, and every goroutine it starts
    has ended before the test returns, whether it passed or failed.

### Calls spread over the backends

23. `TestCallsReachBothBackends` (`internal/stagingcheck/backends_test.go`)
    makes its 20 signed-out `GetMe` calls one after another, each begun
    only once the one before was answered, and each of the two running
    backends logs at least one of them. With Caddy keeping connections to
    the backends open, the test fails.
24. `deploy/Caddyfile` makes a new connection to the backends for every
    call under `/api/`, which criterion 23 shows, and a stream's messages
    still pass at once, which criteria 7 and 9 and the staging check's
    existing tests show. No further check is wanted.

### Time

25. `TestReleaseDeployVersions` takes at most 15 seconds longer than before
    the unit: the slower of two runs after, less the slower of two runs
    before, by the test's own line "release test took", which
    `--verbose` shows.

## Decisions

1. **The game rides the second deploy, and the version change is the one
   the test already makes.** `c2` is an empty commit over `c1`. Images are
   tagged by commit, so `c2`'s backend image has a new name, Swarm replaces
   both backends by a rolling update, and `relCheckBackend` already
   requires `/api/version` to answer `c2`. The second deploy has the
   ordinary order, backends then front end, as nearly every real deploy
   has, and its build is short because every layer is cached.
   - Rejected: the first deploy, which begins by building five images for a
     long and variable time.
   - Rejected: the third, a rollback, which has the unusual order and adds
     nothing about how backends are switched.
   - Rejected: making `c2` differ in code. It would add a second Go build
     and an invented change to maintain. The test proves the mechanism: two
     processes from different images on one database, switched under play.
     That differing code gets along is guarded by the removal check and the
     compatibility number.

2. **Two people and two AI players, each person driven by their own game
   stream.** A person's moves test the call path and its versions. An AI's
   move is made by the backend process that handled the move before it;
   told to stop, that process begins no further move, and the game is set
   going again by the next stream that opens on it (`docs/ai-turns.md`).
   Every stream reconnects during a deploy, so the game tests that rescue.
   Two people give two sets of streams.
   - Rejected: four people, which makes no AI move.
   - Rejected: one person, which has one person's streams alone.
   - The AI players are the default ones because real games hold them. The
     test checks that the game moves on and nothing about how they play.

3. **A Go client that behaves as a page does,** through Caddy at the site's
   address: streams held open, moves taken from the snapshot's offered
   entries, a cleanly ended stream opened again at once. No browser: the
   browser tests cover the page, and a Go client gives exact times.

4. **Three guarantees in place of a minimum of moves in the moment of
   stopping.** A stopping backend ends its streams, finishes its calls and
   exits within about a quarter of a second, and the instant that matters,
   when it closes what it holds, is far shorter, so at any pace the moves
   that fall in it are few and a matter of chance. What the test can require every run:
   - every stream is cut and comes back in time (criteria 6 and 7), which
     needs no luck, since every stream open before the deploy is on an old
     backend and both old backends stop;
   - the game never stalls (criterion 9), which also catches an AI move
     left unmade;
   - enough moves were answered while old and new served together, by
     each (criteria 14 and 15).
   - Rejected: timing a move to the moment of a stop. The test cannot know
     the moment before it happens.

5. **The figures.** Confirm each by measuring, and raise any that does not
   fit before changing it.
   - **100 ms** after a person's turn arrives: about 15 moves a second
     with the AI seats, so that every second holds several moves and a
     stall shows. A game is 866 moves, about a minute. The two people make
     about 8 calls a second, against a limit of 50 a second for an address.
     A faster pace would not reliably hit a moment of milliseconds, and
     CI's four cores are shared with the other release tests.
   - **15 moves** in the window of both, where about 45 of the people's
     moves are expected: the window measured 5.6 seconds on local staging
     (below), at about 8 of their moves a second. A third of what is
     expected is low enough to hold on a slow runner and high enough that a
     deploy with no game really in play fails. Old and new both take calls
     for only about 3 seconds of the window, which is why criterion 15 asks
     for 5 of each and no more.
     They are counted from the backends' request lines, since those and
     Docker's events share the daemon's clock, and the test's own clock may
     differ from it on the development machine.
   - **2 seconds** for a stream's gap and for a stall. About 20 ms is
     expected. A real fault is far larger: a stream not told that its
     server is stopping waits for a missed heartbeat, ten seconds or more.

6. **Caddy makes a connection for every call to the backends (ADR).**
   Caddy proxies to the service's name, one virtual address, and Swarm
   picks a backend when a connection is made. It picks only a backend whose
   health check has passed, and takes a backend off the address before
   signalling it to stop. A connection Caddy keeps open bypasses that
   choice: when an old backend closes its idle connections as it stops, a
   call Caddy writes onto one at that instant is lost, and Caddy answers
   502, because the HTTP client Caddy is built on resends by itself only
   calls that are safe to repeat and every call of the API is a POST. With
   no kept connection, Swarm chooses for every call, the instant cannot
   occur, and calls made in turn spread over the backends.
   - The cost: one connection made per call, on the host's own network.
     Streams are unaffected, each already having a connection of its own.
   - A deploy replaces Caddy only when its image or its Caddyfile changed,
     so the first deploy of this change to an environment restarts Caddy
     once, dropping every connection for a few seconds.
   - Rejected: Caddy retrying a failed call. A call that is not safe to
     repeat, such as creating a game, could be applied twice.
   - Rejected: only watching for the fault. It is too rare to catch by
     sampling, so a test could never show it absent.

7. **What fails the test and what is only reported.** A call not answered
   by a backend, a stream refused or ended with an error, and a request on
   a new backend before it was healthy each fail the test. A request that
   began on an old backend after its stop signal is counted and logged
   alone: the log's durations are whole milliseconds, too coarse to judge a
   call at the edge, and a call that was answered harmed nobody.

8. **A call whose answer is lost is not sent again.** Decision 7 makes any
   call without a backend's answer a failure, so a resend would decide
   nothing. That no move is made twice rests on criteria 10 and 12.

9. **`TestCallsReachBothBackends` makes its calls in turn.** At once, they
   force several connections and so pass whatever Caddy does. In turn, they
   pass only when Swarm chooses for every call. The test runs in the
   `staging` job on every pull request, which suits a property of the
   Caddyfile, and the change adds no time to that job.

10. **Extra time: 5 to 10 seconds expected on `TestReleaseDeployVersions`,
    15 at most.** No deploy is added. The additions are two sign-ins and
    the setting up of a game (1 to 2 s), stopping play (under 1 s), and
    reading Docker's events and the backends' logs (2 to 5 s). Over the
    limit, stop and raise it.

11. **`failure_action: rollback` stays out, and becomes a step of its
    own,** step 12, before production, which becomes step 13. It changes
    what a failed deploy leaves behind, where this unit is about a deploy
    that works. Its design starts from these findings, none of them tested:
    - a paused update leaves the service's definition naming the new image
      while the old backends run, so a later restart of a backend, after a
      crash or a reboot of the host, may start the broken version; test
      this first;
    - who started a deploy is a label on the same definition, so a
      rollback would put the label back too, and the hold with it;
    - the rollback itself replaces backends and needs its own order set to
      start a backend before it stops one;
    - it needs a test with a backend made to fail as it starts, and the
      nearest such test takes 25 seconds in a `staging` job near its
      budget.

12. **No run on public staging is part of this unit, and no result of one
    is recorded.** The automated test is the proof. A try by hand on public
    staging is left as one item in `docs/setup/deployment-stream.md`, to be
    removed when done. It needs two versions: the first tagged after this
    unit restarts Caddy, so the try is made with the deploy of a later one.

## Affected

### Binding

- `deploy/Caddyfile`: the `reverse_proxy` to the backends makes no kept
  connection (`transport http { keepalive off }`), keeps
  `flush_interval -1`, and its comment states the rule and its reason as
  decision 6 gives them, in a sentence or two, citing nothing.
- `internal/stagingcheck/release_test.go`: `TestReleaseDeployVersions`
  starts play before its second `deployVersion` call and checks it after
  that call returns. Its other checks, its three deploys, their limits and
  its cleanup do not change. The new code is behind the build tags
  `staging && release`, and no new test function deploys.
- `internal/stagingcheck/backends_test.go`: `TestCallsReachBothBackends`
  as criterion 23 says.
- The server's code does not change. If a criterion cannot be met without
  changing it, that is a finding to raise, not a change to make.
- The `staging` job gains no test.
- No change to `deploy/stack.yaml`'s `update_config`.
- Documents, each changed where this unit makes it wrong or incomplete:
  - `docs/staging.md`, "What Caddy serves": Swarm picks a backend for each
    call, with the reason; and "A deploy" where it describes how backends
    are updated, if the text needs it.
  - `docs/testing.md`, "End to end": the release test plays a game through
    one of its deploys, and what that checks, briefly.
  - `docs/adr/`: one record for decision 6, numbered as its `README.md`
    says.
  - `docs/setup/deployment-stream.md`:
    - the title and the introduction: steps 9 to 13, five steps;
    - step 11 finished, in the manner of steps 9 and 10, with its second
      open point (the first migration after go-live) kept;
    - a new "Step 12" holding decision 11's findings as what its design
      session starts from;
    - the production step renumbered 13 everywhere, confirming steps 10 to
      12 on production;
    - under "Points to raise", the try by hand of decision 12, in a few
      lines: two people in browsers with two AI players, one outside the
      home network, playing while a version deploys.
  - `docs/setup/handover-to-claude-code.md`: the deployment track's row
    and the order of work: step 12 the rollback setting, step 13
    production.
  - `docs/setup/monitoring-stream.md`: "the address check of step 12"
    becomes step 13. This one phrase and nothing else in that file.
  - `docs/setup/test-speed.md`: the measured time of
    `TestReleaseDeployVersions` and of `scripts/test e2e --release`, in
    place of the figures they replace, and the three figures of decision 5
    as measured.

### Suggested shape

None of this has been compiled or run. Two things were checked on the
development machine: the Caddyfile lines below, with the pinned Caddy's
`caddy adapt`, and Docker's events during one forced rolling update of
local staging's two backends (`docker service update --force`), which
gave these times, in seconds from the first new backend's start:

| Event | New 1 | New 2 | Old 1 | Old 2 |
|---|---|---|---|---|
| `start` | 0.0 | 2.2 | | |
| `health_status: healthy` | 1.0 | 3.2 | | |
| `kill`, `signal=15` | | | 4.2 | 6.4 |
| `die`, exit code 0 | | | 4.5 | 6.7 |

So the second new backend starts as soon as the first is healthy, without
waiting for the first old one to stop; an old backend is signalled about 3
seconds after its replacement is healthy; and it exits about 0.27 seconds
after the signal. The window of both was 5.6 seconds. No stream was open
and no call was being made, and a deploy by `deploy-version` may differ a
little.

**Files.** A new `internal/stagingcheck/releaseplay_test.go`, tagged
`staging && release`, holding the players, the recording of Docker's
events and the checks. `release_test.go` gains two calls around the second
deploy, roughly:

```go
play := startPlay(t)                 // signs in, starts a game, opens streams
out2 := deployVersion(v2, 100*time.Second)
play.finish(t, c1, c2)               // stops, gathers, checks criteria 5 to 22
```

`startPlay` must also stop the players when the test fails early: register
the stop with `t.Cleanup`, since `deployVersion` ends the test with
`t.Fatalf` on a failed deploy.

**The client.** The generated Connect clients in
`internal/gen/nommie/v1/nommiev1connect`, given an `*http.Client` that
shares the person's cookie jar. `signIn` in `helpers_test.go` signs a fresh
person in; use it twice, not `sharedSession`. Two points:

- The client `signIn` returns has `Timeout: 30 * time.Second`, which would
  end a stream after 30 seconds. Streams need a client with the same jar
  and transport and no timeout; bound each stream by its context.
- Every call must carry the compatibility number, as `sendCompatibility`
  does for the hand-written calls. A small `http.RoundTripper` that sets
  `api.CompatibilityHeader` covers unary calls and streams alike.

The sequence that makes a started game is in
`internal/api/gamehelpers_integration_test.go` (`fullPregame`,
`startedTable`): `CreateGame`, `JoinGame` by the second person, `AddAI`
twice by the host, `SetReady` by both, `StartGame`, each carrying the
version the call before answered. Picking a move from a snapshot is that
file's `move`. Neither can be imported from another package's test files;
write the few lines again.

**Goroutines.** One goroutine for each stream and one for each person's
moves, owned by a `sync.WaitGroup` and stopped by a context. A goroutine
must not call `t.Fatal`: Go allows that only from the test's own
goroutine. Each records what it saw (times, versions, errors) under a
mutex or sends it on a channel, and `finish` judges it all after
`wg.Wait()`.

**Telling a clean end from a fault.** With connect-go, a server stream's
`Receive()` returning false with a nil `Err()` is a clean end. An error
whose details hold a `nommie.v1.ErrorDetail` came from a backend; a 502
from Caddy arrives as an error with no such detail. Confirm both against
local staging before relying on them.

**Docker's events.** Start `docker events` before the deploy and stop it
after, as the spike did (`git show origin/spike-swarm:spike/watch/rolling`):

```
docker events --filter type=container \
  --filter label=com.docker.swarm.service.name=nommie-local_backend \
  --format '{{json .}}'
```

As seen in the run above: an action `health_status: healthy` when a
backend becomes healthy, `kill` with the attribute `signal=15` for the stop
signal, and `die` with `exitCode` for the exit, each with the task's id in
the attribute `com.docker.swarm.task.id` and a time in nanoseconds
(`timeNano`). The stream also holds an `exec_` event for every health
check, to pass over. `relTasks` gives
each task's image, which tells old from new.

**The backends' logs.** `docker service logs --since <5 seconds before the deploy's
start> nommie-local_backend`, through the `docker` helper with its limit: asked
for everything, the command has been seen to print and never exit. Each
line is a task's label and a JSON record; `getMeLines` in
`backends_test.go` shows the label's form, and `analyse.py` on the spike's
branch shows the arithmetic of criterion 18. A request line has `time`,
`path`, `status`, `duration_ms` and a trace id; a "stream opened" line has
its `procedure`. Stopped tasks' logs are still served, since Swarm keeps
them as history.

**Counting moves from a snapshot (criterion 12).** `GameProgress.completed`
holds each completed round's `hand_size`. A round in progress adds
`len(bids)` in bidding, 4 in trump selection, and in play
`4 + 1 + 4*len(tricks) + len(plays)`.

**The Caddyfile.**

```
reverse_proxy backend:8080 {
	flush_interval -1
	transport http {
		keepalive off
	}
}
```

`caddy adapt` of Caddy 2.11.9 turns this into
`"keep_alive":{"enabled":false}`.

**To confirm early, since the design rests on them:**

- Docker takes a task off the service's address before it signals it, and
  adds one only when healthy. The 3 seconds between a replacement turning
  healthy and the old backend's signal fit that, and do not prove it.
  Criteria 8, 17 and 18 show it; if they fail with the Caddyfile change in
  place, stop and raise it.
- The default AI player moves fast enough for the pace. If a stall near 2
  seconds or a count near 15 comes from the AI's thinking, raise it; do
  not choose another player alone.

## Open questions

None to ask before starting. Docker Desktop must be running on the
development machine before the first test run.

## Tasks

- [ ] List the open pull requests and report them.
- [ ] Measure the time before: `TestReleaseDeployVersions` and the whole
      `scripts/test e2e --release`, pinned to four cores as
      `docs/setup/test-speed.md` says under "Ways to measure", two runs.
- [ ] Change `deploy/Caddyfile`.
- [ ] Have the `test-engineer` subagent write the tests from the
      acceptance criteria, naming to it the two existing tests it changes:
      `TestReleaseDeployVersions` and `TestCallsReachBothBackends`. Check
      its diff as `docs/testing.md` says.
- [ ] Run `scripts/test e2e` and `scripts/test e2e --release`.
- [ ] Plant faults one at a time, run the test that should catch each, and
      revert each:
  - remove `keepalive off`: `TestCallsReachBothBackends` fails;
  - in `cmd/server/main.go`, make `serve` skip `endStreams()`: the release
    test fails on criterion 6, 7 or 8, or the deploy itself fails;
  - set the pace to several seconds: among the failures the release test
    reports is criterion 14's, saying the run was inconclusive, with its
    count. Criterion 9 fails beside it, which is expected.
- [ ] Measure the time after, in the same way; confirm criterion 25 and
      the three figures of decision 5 from the test's own log over the
      runs made.
- [ ] Write the ADR for decision 6.
- [ ] Update the documents listed under "Binding".
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch; fix what it finds.
- [ ] Run `scripts/lint`, `scripts/generate` twice (the second changes
      nothing), `scripts/vuln`, `scripts/test`, `scripts/test e2e` and
      `scripts/test e2e --release`.
- [ ] Stop with every change uncommitted and summarise, explaining the
      reasoning as "Goal" asks.
- [ ] After the merge, note the `release-test` job's time on `main` in the
      report; do not wait for it.

## Notes
