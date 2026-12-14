# Real-browser tests of network faults

## Goal

The page's handling of a failing network is tested today only against a
fake server and a fake clock. This unit adds three tests that run a real
Chromium against local staging and cut one person's network path while
another person plays on. They are a final check of what a fake cannot show:
how the browser itself treats a connection that died without a word, and
whether the page then recovers unaided.

The unit adds test code and documents. It changes nothing in `web/src`,
`internal`, `cmd`, `proto` or `deploy`.

## Acceptance criteria

All run by `scripts/test e2e --browser`, in a new file
`web/e2e/networkFaults.spec.ts`, against local staging with two backends.

Terms used below:

- **The cut person** reaches the site through the forwarder (Decisions, 1).
  **The other person** reaches it directly and is never cut.
- **The status line** is the paragraph with role `status` that
  `web/src/table/GameStatus.tsx` draws, found with the helper
  `statusLine(page)` (Affected, Binding) and never by its text, since the
  indicator and some toasts share the role. It reads "Your turn to bid",
  "Your turn to choose trumps", "Your turn to play", or "Waiting for
  {name} to bid", "… to choose trumps", "… to play" (`table.status.yourTurn`
  and `table.status.waiting` in `web/src/i18n/messages/en-GB.json`).
  During a hold it reads "{name} won the trick", "You won the trick" or
  "Round {n} is over", and at times it is absent. Where a criterion says
  the line "reads" something, its whole text is meant. Other text of the
  page is similar and is not the status line: the bid panel's "Waiting for
  {name} to bid." and the setup screen's "Waiting for {name} to start the
  game".
- **The indicator** is the element with role `status` whose text holds
  "Reconnecting…".
- **An error toast** is an element with role `alert` inside the region
  named "Notifications".
- **The game goes on** means, in order:
  - if the cut person's status line does not already read "Your turn to
    …", both people's turns are played through the page's controls until
    it does. In tests 1 and 2 it already does, so nothing is played here;
  - the other person's status line reads "Waiting for {cut person} to
    {action}"; the test notes that text;
  - the cut person makes the one move their page asks for, with
    `makeMove` (Affected, Binding);
  - within 30 seconds the other person's status line is seen with a text
    other than the one noted, or absent. Any other text counts, a hold's
    included. Seeing it once is enough: if the cut person
    wins a trick and leads the next, the line returns to the same text
    after showing "{name} won the trick" for the two seconds of the hold.
    Nobody ends that hold with a key before the check has passed.

Each test starts a new game of the two people and two AI players, with
both people ready and the game started, and plays only as far as it says.

1. **A connection that dies without a word.**
   - Given: the other person's status line reads "Your turn to …" and the
     cut person's reads "Waiting for {other person} to …".
   - When: the forwarder strands the cut person's connections, its count
     of dead connections is then at least 1, and the other person then
     plays every turn they get until their status line
     reads "Waiting for {cut person} to …".
   - Then: within 60 seconds of that, with nothing restored by the test,
     the cut person's status line reads "Your turn to …". The game then
     goes on.
   - The indicator may or may not show; the test does not look for it.
   - This test runs wholly on real time: the page's clock is never
     jumped in it (Decisions, 8).
2. **A long outage, with moves missed and the turn arriving during it.**
   The cut person's page clock is jumped (Decisions, 8).
   - Given: as in 1.
   - When: the forwarder refuses the cut person's connections.
   - Then, in order:
     - the cut person's page clock is passed 5 seconds, and within 5
       seconds of real time the indicator shows on the cut person's page;
     - the other person plays every turn they get until their status line
       reads "Waiting for {cut person} to …";
     - the cut person's page clock is passed 40 seconds more, which makes
       at least 45 since the refusal began; the indicator still shows and the cut
       person's status line does not read "Your turn to …";
     - the forwarder restores the path, the cut person's page clock is
       passed 15 seconds, and within 15 seconds of real time the indicator
       is gone and the cut person's status line reads "Your turn to …";
     - the game goes on.
3. **A move made while the network is silent.** The cut person's page
   clock is jumped while the path is cut and once after it is restored;
   the browser's own noticing of a dead connection is waited for in real
   time (Decisions, 8).
   - Given: the cut person's status line reads "Your turn to bid", in the
     first round.
   - When: the forwarder silences the cut person's connections, and the
     cut person then submits a bid through the page.
   - Then, in order:
     - the cut person's page clock is passed 30 seconds, and within 5
       seconds of real time the indicator shows on the cut person's page;
     - the other person's status line still reads "Waiting for {cut
       person} to bid";
     - the forwarder restores the path, the cut person's page clock is
       passed 40 seconds, and then within 60 seconds of real time, with no
       further jump, the other person's status line no longer reads
       "Waiting for {cut person} to bid", the indicator is gone from the
       cut person's page and the cut person's page offers no enabled
       "Submit bid" button;
     - the game goes on.
4. **In every test,** at its end, counted from the test's own start: each
   test begins by loading the site's first page afresh in both people's
   pages (`page.goto("/")`), which starts the watch for trouble again with
   nothing noted (Decisions, 5):
   - the other person's page showed no error toast and never showed the
     indicator (`troubleOn` returns an empty list);
   - the cut person's page showed no error toast (`troubleOn` returns no
     note that starts with "error toast:").
5. **The existing whole-game test still passes,** unchanged in what it
   checks.
6. **Named checks:** `scripts/lint` and the front end's typecheck pass
   with the new files; `scripts/test frontend` passes.

Between them the tests cover the five failures the list started from: a
dead-but-open connection (1), a long outage (2), a reconnect while it is
the user's turn (2, where the turn arrives during the outage, and 3, where
the outage falls within the turn), a move made while offline (3) and an
update missed during a reconnect (1 and 2).

## Decisions

1. **The network is cut by a forwarder inside the test, for one person.**
   The cut person's browser reaches Caddy through a small TCP forwarder
   that the test starts on a free loopback port. It copies bytes both ways
   and reads none of them. That person's Chromium is launched with
   `--host-resolver-rules=MAP localhost:8443 127.0.0.1:<port>`, so the
   page's address, its cookies and sign-in are what they are for anyone
   else.
   - Reason: it cuts the path itself, as a real fault does, and leaves the
     proxy and the server alive. It cuts one person, so another can move
     meanwhile and a missed update is made to happen for certain. Both
     points were tried against local staging: a page loads through the
     forwarder, a call hangs while it is silent, and a new connection
     works afterwards.
   - Rejected: pausing Caddy's container (`docker pause`). Tried and it
     works, but it cuts every person at once, so nobody can move during
     the cut and a missed update cannot be made to happen for certain. It
     also ties the test to the Swarm container's name.
   - Rejected: both mechanisms. Two things to maintain, and a frozen
     proxy is not a fault production is expected to see.
   - Rejected: Chromium's offline emulation and Playwright's request
     routing. They fail new requests and leave an open stream receiving.
   - This replaces what D-39 says of the proxy's container. D-39 is
     removed in this change (Affected, Binding).
2. **The forwarder has three faults and one rule.**
   - `strand`: the connections open now go silent for good and stay open;
     connections made later pass. This is the dead-but-open connection:
     the path came back by another route and the old connection never
     learns.
   - `silence`: every connection, open now or made later, is silent and
     stays open. This is a blackhole.
   - `refuse`: every connection open now is closed, the silent ones
     included, and each later one is closed as soon as it is accepted.
     This is an outage that fails fast.
   - `restore`: connections made from now on pass.
   - The rule: a connection that has been silent once never carries
     another byte, in either direction, whatever is called later. It stays
     open until the browser or Caddy closes it, or `refuse` or `close`
     closes it with the rest. Bytes were dropped, so the
     TLS stream on it is broken; letting it flow again would not be a
     fault any network produces.
   - Reason: after `restore`, as after `strand`, recovery is the work of
     the page and the browser alone. The test never closes a dead
     connection for them.
   - Rejected: holding bytes and delivering them on `restore` (a stall).
     The page's fake-server tests already cover a stream that resumes, and
     it would not show whether a dead connection is ever abandoned.
3. **A test that shows the page failing to recover is a finding, not a
   test to adjust.** If a criterion cannot be met within its limit because
   of how the page or the browser behaves, the implementation stops and
   raises it with what was observed (times, the trace). It does not
   lengthen a limit, have the test close connections, or change
   `web/src`.
   - Reason: finding such a fault is what these tests are for. Two are
     plausible and not yet known. A move's call has no time limit of its
     own (`web/src/live/pendingMove.ts`), so under `silence` it hangs
     until the browser gives the connection up. And a stream opened again
     after the silence limit may be put on the same dead HTTP/2
     connection, which Chromium is expected to notice by its own ping
     within about ten seconds, but that has not been observed here.
   - The limits were set from the page's timings
     (`web/src/live/timings.ts`): 25 s of silence before a stream is torn
     down, 2 s before the indicator shows, 10 s as the longest wait
     between retries (12.5 s with jitter), and about 10 s for Chromium to
     give up a dead HTTP/2 connection. Each limit leaves a margin over
     their sum. Where a test jumps the page's clock (Decision 8), the
     amounts passed are those sums and the real limits are margins for
     the browser and the machine.
4. **Three tests, not one for each of the five failures.** Each real cut
   costs 30 to 60 seconds of real time, and the five failures overlap:
   the turn arriving during an outage needs the outage and the missed
   moves anyway.
   - Rejected: a move made during `refuse`. A call that fails fast and is
     sent again is what the fake server's outage already tests
     (`web/src/game/moves.test.tsx`).
   - Rejected: playing each game to its end. A whole game takes minutes
     and the whole-game test already plays one.
5. **The two people sign in once for the file, and each test creates a
   new game.** The sign-in endpoints allow a burst of ten requests from
   one address and every caller of local staging shares one address
   (`docs/api.md`, "Rate limits"; `docs/staging.md`). The whole-game test
   signs two people in; two more keep the run within the burst, and six
   more would not.
   - The games a test leaves unfinished are left: `scripts/test e2e`
     resets local staging before each run.
   - The people's pages outlive a test, and the watch for trouble
     (`watchForTrouble` in `web/e2e/players.ts`) notes each text once for
     a page's life. So each test starts with a full load of the site's
     first page in both pages, which runs the watch's script again from
     nothing. A toast in one test then cannot fail the next, and a
     repeated text is noted again.
6. **The tests run one at a time, after the whole-game test's file or
   before it, in whatever order Playwright takes the files.** `workers`
   stays 1. Neither file depends on the other.
7. **CI is not changed.** Its `staging` job takes about five and a half
   minutes of its fifteen; these tests are expected to add about a minute
   and a half. The implementation reports the measured time.
8. **Tests 2 and 3 jump the cut person's page clock; test 1 runs on real
   time.** Playwright's clock (`page.clock`) replaces the page's timers,
   which is where every wait of the page's live code runs
   (`web/src/live/clock.ts`). Time on it flows as usual until a test
   passes it forward.
   - Reason: waiting out each outage in real time would add about four
     minutes to every pull request's checks. The page's timing logic is
     already tested with a fake clock in `web/src`; what only a real
     browser shows is how the browser's own network code treats a dead
     connection, and that is still waited for in real time.
   - Test 1 keeps real time throughout, so one test shows the page's real
     timings and the browser's working together with nothing helped
     along.
   - A jump is made only at the points the criteria name: while the path
     is cut, and once just after it is restored. Never while a page has a
     working stream for longer than the jump itself takes: the server's
     heartbeat comes every 10 real seconds, so a page whose clock runs
     ahead would take a healthy stream for a silent one.
   - A jump is made in steps of one second of page time with a short real
     pause after each (`passTime`, under Binding), not at once: a retry's
     request must have the chance to fail before the next wait is jumped,
     as it would in real time.
   - The jump of 40 seconds after test 3's restore covers the silence
     limit of the attempt left hanging (25 s) and the longest wait before
     the next (12.5 s). What is left is the browser's work, in real time.
   - The other person's clock is never touched.
   - Rejected: every test on real time (the cost above). Rejected: every
     test jumped: nothing would then show the real timings in a real
     browser. Rejected: jumping until a condition holds: a clock running
     many times faster than the server's heartbeats tears down each new
     stream as silent.

No decision here is marked ADR: the choice is one file of test code and
cheap to change, and its reason is stated in that file's comment.

## Affected

### Binding

- **New: `web/e2e/forwarder.ts`.**
  ```ts
  export interface Forwarder {
    /** The loopback port it listens on. */
    readonly port: number;
    /** How many open connections are silent for good. */
    readonly dead: number;
    strand(): void;
    silence(): void;
    refuse(): void;
    restore(): void;
    /** Closes every connection and the listener. */
    close(): Promise<void>;
  }
  /** Listens on a free port of 127.0.0.1 and forwards to 127.0.0.1:8443. */
  export function startForwarder(): Promise<Forwarder>;
  ```
  It behaves as Decision 2 says. It uses `node:net` alone: no new
  dependency. Its comment says why the path is cut here and not by the
  browser's offline emulation, in a sentence that stands on its own.
- **`web/e2e/players.ts`** gains a way to launch the cut person's browser:
  ```ts
  /** A Chromium whose connections to the site go through the forwarder. */
  export function launchThrough(
    playwright: typeof import("@playwright/test"),  // or the `playwright` fixture: see Suggested shape
    forwarder: Forwarder,
    use: { headless?: boolean },
  ): Promise<Browser>;
  ```
  The exact parameters are the implementer's to settle before the test
  engineer starts; what binds is that the spec gets a `Browser` from one
  call and passes it to the existing `signIn(browser, label)`, which does
  not change. `troubleOn` does not change.
- **New in `web/e2e/players.ts`:**
  ```ts
  /**
   * Passes `ms` of the page's clock, a second at a time, with a real
   * pause of 100 ms after each second so that work a timer starts can
   * finish. Each second is passed with `page.clock.fastForward(1000)`,
   * which fires a timer that falls due once and none that its callback
   * starts; not `runFor`, which would fire those too, within the step.
   * The page's clock must have been installed.
   */
  export function passTime(page: Page, ms: number): Promise<void>;
  ```
  The cut person's clock is installed once, after sign-in
  (`page.clock.install()`); each test's fresh load of the first page
  (criterion 4) then runs the page's code on it. Whether it is installed
  in `launchThrough`'s caller or in a helper is the implementer's choice.
- **`web/e2e/play.ts`** gains
  ```ts
  /**
   * Plays the page's part as playGame does (ends each hold, makes each
   * move the page asks for) until `until` is visible.
   */
  export function playUntil(page: Page, until: Locator): Promise<void>;
  ```
  and
  ```ts
  /**
   * Makes the one move the page asks for (a bid, a choice of trumps or a
   * card) as playGame makes it, and returns once the page shows it made.
   * It ends no hold and makes no second move. The page must be showing
   * "Your turn to …".
   */
  export function makeMove(page: Page): Promise<void>;
  /** The game's status line (see the plan's terms), whatever it reads. */
  export function statusLine(page: Page): Locator;
  ```
  `playUntil` makes its moves with `makeMove`. How `statusLine` finds the
  paragraph without its text (the region it sits in, or the absence of
  the indicator's own text) is the implementer's to settle; if it cannot
  be found without a change to `web/src`, raise it.
  `playGame(page)` keeps its name and behaviour and becomes
  `playUntil(page, <the "Game complete" text>)`. `playUntil` checks
  `until` before every action, so a page whose `until` already shows makes
  no move.
- **New: `web/e2e/networkFaults.spec.ts`,** written by the `test-engineer`
  subagent from the acceptance criteria and the interfaces above, after
  those exist. The implementation session writes the helper files, since
  the test engineer writes test files only.
- **`web/e2e/wholeGame.spec.ts`** is not changed, and
  `web/e2e/playwright.config.ts` only if a task below shows it must be.
- **`docs/rewrite/decisions.md`:** D-39 is deleted, heading and all, with
  no note of where it went. Every citation of it goes too: the "(D-39)"
  under "Live state" in the same file, the range "D-39 to D-42" in the
  file's list of areas (it becomes the decisions that remain), and the
  three in `docs/setup/frontend-stream.md`.
- **Documents,** each saying how things are now and nothing of history:
  - `docs/testing.md`, "End to end": `--browser` runs the whole game and
    the network-fault tests.
  - `docs/live-state.md`, "Testing": what the three tests cover, how the
    path is cut (the forwarder, one person, its three faults and its
    rule), and that `SILENCE_LIMIT_MS` and the other timings bound the
    tests' limits, so a change to a timing may need a limit changed.
  - `scripts/test`: the help text's line on `--browser`.
  - `docs/setup/frontend-stream.md`: the seventh step is done; the eighth
    is next. Add what was learned the hard way.
  - `docs/setup/handover-to-claude-code.md`: the front end's status line
    and the order of work, and nothing else.
- **Must not change:** anything under `web/src`, `internal`, `cmd`,
  `proto`, `deploy`; `web/package.json` and the lockfile; the CI workflow.

### Suggested shape

None of this has been compiled or run, apart from the trial noted in the
forwarder's part.

- **The forwarder.** A `net.createServer` whose handler opens
  `net.connect(8443, "127.0.0.1")` and keeps the pair in a set. Each pair
  has a flag `dead`. A `data` handler on each socket writes to the other
  unless `dead`; when `dead` it drops the chunk, so the sockets are still
  read and stay open. A mode variable, `pass`, `silence` or `refuse`,
  decides what a new connection gets: a live pair, a pair born `dead`, or
  `destroy()` at once.
  - `strand`: mark every pair `dead`; mode stays `pass`.
  - `silence`: mark every pair `dead`; mode `silence`.
  - `refuse`: destroy every pair, dead ones too; mode `refuse`.
  - `dead`: the number of pairs in the set marked `dead`.
  - `restore`: mode `pass`.
  - When either socket of a pair closes or errors, destroy the other and
    drop the pair.
  - A trial of this shape, 15 lines, was run against local staging: the
    page loaded through it at `https://localhost:8443/`, a `GetMe` hung
    while chunks were dropped, failed on the same connection once they
    flowed again, and succeeded on a new connection.
- **Launching the cut person's browser.** The `playwright` fixture gives
  `playwright.chromium.launch({ headless, args: [
  "--host-resolver-rules=MAP localhost:8443 127.0.0.1:" + port ] })`.
  `headless` comes from `testInfo.project.use.headless`, so
  `scripts/test e2e --browser -- --headed` still shows both browsers.
  The site's address is `https://localhost:8443` (`baseURL`); the fake
  identity provider is on another port and is not forwarded.
- **The spec's layout.** `test.describe.configure({ mode: "serial" })` is
  not needed with one worker. A `beforeAll` starts the forwarder, launches
  the cut person's browser, signs the other person in with the `browser`
  fixture and the cut person in with the launched one; an `afterAll`
  closes the launched browser and the forwarder. An `afterEach` calls
  `restore()` so a failed test leaves the path open for the next. A
  helper in the spec sets a game up as `wholeGame.spec.ts` does (create,
  take a seat, add two AI players, both ready, start) without the part
  that moves a stream between backends, which these tests do not need.
- **Reaching a test's starting point.** For tests 1 and 2: after the
  start, `playUntil(cut.page, <"Waiting for {other} to">)` and
  `playUntil(other.page, <"Your turn to">)` together. One of them may
  have to make a bid first; whoever is asked plays until the other
  person's turn comes. If the cut person's turn comes first, the cut
  person plays it. For test 3: `playUntil(other.page, <"Waiting for
  {cut} to bid">)` beside waiting for the cut person's "Your turn to
  bid".
- **The limits** as named constants at the top of the spec, each with the
  sum it comes from.
- **Submitting the bid in test 3** as `play.ts` does: fill "Your bid" with
  1, then 0, then 2 until the field is not `aria-invalid`, and press
  "Submit bid".

## Open questions

None. The questions that only running the tests can answer are covered by
Decision 3: what is observed is raised, not worked around.

## Tasks

- [ ] List the open pull requests and report them.
- [ ] Write `web/e2e/forwarder.ts`.
- [ ] Add `launchThrough` and `passTime` to `web/e2e/players.ts`, and
      `playUntil`, `makeMove` and `statusLine` to `web/e2e/play.ts`;
      `playGame` uses `playUntil`.
- [ ] Run `scripts/test e2e --browser`: the whole-game test still passes
      (criterion 5).
- [ ] Give the test engineer the acceptance criteria and the helper
      interfaces, to write `web/e2e/networkFaults.spec.ts`. Afterwards
      check `git status`: only that file is new.
- [ ] Run `scripts/test e2e --browser`. For a criterion that fails, find
      whether the test, a helper or the page is at fault. A fault of the
      page or the browser is raised (Decision 3).
- [ ] Confirm that a failing test leaves a Playwright trace of the cut
      person's page in `web/test-results`, though its browser was launched
      by hand. If it does not, start and stop tracing for that context in
      the spec's hooks, keeping the trace only on failure.
- [ ] Confirm that the cut person's page, with its clock installed, still
      plays normally between jumps: holds end, toasts go, and the stream
      is not reopened outside a cut. Playwright's clock also replaces
      `Date` in the page, which a jump moves ahead of the server's; if
      anything in the page depends on that, raise it.
- [ ] Confirm that one person may hold three unfinished games at once. If
      the server refuses the second or third game, raise it.
- [ ] Plant faults, one at a time, and confirm a test catches each; undo
      each:
      - `SILENCE_LIMIT_MS` raised to ten minutes in
        `web/src/live/timings.ts`: test 1 fails.
      - `restore()` made to do nothing: tests 2 and 3 fail.
      - `strand()` made to do nothing: test 1 fails at the count of dead
        connections.
      Staging serves the built front end, so a fault in `web/src` needs
      `scripts/test e2e --browser` run again, which rebuilds it.
- [ ] Run the three new tests five times over
      (`scripts/test e2e --browser -- --repeat-each 5 networkFaults`) and
      report any failure and the longest time each wait took, so the
      margins are known.
- [ ] Delete D-39 and its citations; update the documents listed under
      Binding.
- [ ] `scripts/lint`, `scripts/test frontend`, `scripts/generate --check`,
      `scripts/vuln`, then the `code-reviewer` subagent with this plan's
      path and the branch.

## Notes
