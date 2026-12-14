# The complete game in a real browser

## Goal

Play one complete game in a real browser against local staging, with two
people and two AI players, each person's game stream held by a different
backend. It proves that the page and the server agree over a whole game,
and that a game served by two backends at once plays to its end. It also
brings in Playwright and the wiring every later browser test uses.

It also reshapes `scripts/test` around what each kind of test needs. The
backend and the front end are areas of code, each with a unit and an
integration tier. End to end is the whole app as deployed, tested from
outside; it needs the whole stack, which is local staging, so it is an
area of its own, `e2e`, with two parts: the Go staging check and the new
browser test. With no tier or part named, a run covers everything in the
area it names.

The real-browser tests of network faults are a separate, later unit with
its own design session. Nothing here cuts a network.

## Acceptance criteria

The test command:

1. `scripts/test e2e` resets local staging, starts it with two backends
   from the working tree, runs the Go staging check (the tests of
   `internal/stagingcheck`) and then the browser test against it, and
   leaves staging running. Staging is reset and started once. Both parts
   run even when the first fails; the command exits 1 if either failed and
   names each failed scope, `e2e/deploy` or `e2e/browser`, as the script
   does for any two scopes.
2. `scripts/test e2e --deploy` resets and starts staging and runs the
   staging check alone, as `scripts/test staging --integration` does
   before this unit, with the same flags, timeout and "no tests matched"
   rule. `scripts/test e2e --browser` resets and starts staging and runs
   the browser test alone. `scripts/test e2e --browser -- <arguments>`
   passes the arguments to Playwright; `scripts/test e2e --deploy --
   <arguments>` passes them to `go test` as the staging check's scope
   does before this unit.
3. With no tier named, `scripts/test backend` runs the unit and the
   integration tier, and `scripts/test frontend` both of its tiers.
   `scripts/test` and `scripts/test all` run both tiers of both areas. A
   tier that has no runner wired, which is the front end's integration
   tier when this unit ends, is skipped without a word when no tier was
   named: `scripts/test` then passes, exit 0, when every scope that ran
   passed, and its line counts only those. Named, as in
   `scripts/test frontend --integration`, an unwired tier still exits 3.
4. `--unit` and `--integration` each name one tier, and both together run
   both; `--deploy` and `--browser` together run both parts, as `e2e`
   alone does. They go with `backend`, `frontend` and `all`; `--deploy` and
   `--browser` go with `e2e` alone. Any other pairing exits 2 with a
   message. `--all-tiers`, `--e2e` and the area `staging` no longer exist:
   each exits 2 as an unknown argument.
5. Runner arguments need one area and one tier or part named:
   `scripts/test backend -- -run TestX ./internal/engine`,
   `scripts/test e2e -- x` and `scripts/test e2e --deploy --browser -- x`
   each exit 2 with the message
   `runner arguments need one area and one tier or part (see --help)`, and
   `scripts/test backend --unit -- -run TestX ./internal/engine` runs as
   `scripts/test backend -- -run TestX ./internal/engine` does before this
   unit.
6. `scripts/test`, `scripts/test all`, `scripts/test frontend` and
   `scripts/test frontend --unit` do not run the browser test or the
   staging check, and Vitest does not collect the browser test's files.

The browser test:

7. Two people sign in, each in a browser context of their own, through the
   site's "Sign in" link and the fake identity provider's form. No session
   cookie is planted and no call is made by the test itself.
8. The first person creates a game from the home page. The second opens
   the game's address and takes a seat. The first adds two AI players.
   Both mark themselves ready, and the first starts the game.
9. Before the first person starts the game, the test shows from
   `docker service logs nommie-local_backend` that the two people's open
   `WatchGame` streams are held by different backend tasks. If they are
   held by one task, the second person leaves the game's page by the
   header's link to the home page and returns to the game with the
   browser's back, which loads no new page, and the test looks again; at most eight times. If the
   streams are still on one task, the test fails and says so. The game is
   never started on one backend.
10. Both people play all 26 rounds through the page's own controls: the bid
    field and "Submit bid", a trump tile and "Confirm trumps", a playable
    card and "Play card". The test holds no rule of the game: it plays the
    first card the page offers as a button, chooses the first trump tile,
    and bids 1, then 0, then 2, taking the first the page does not mark
    invalid.
11. Both pages reach the Game Over page, and its "Scores" table gives each
    of the four players the same final score on both pages. The players
    are compared by name, whatever the order of the rows, which differs
    between the pages, and without the marks a page adds to a name ("you",
    "leading").
12. When the game is over, each person's game stream is still the one whose
    backend criterion 9 established: no `WatchGame` request was made by
    either page after that check.
13. During the game neither page showed an error toast or the reconnecting
    indicator. An error toast is an alert inside the toasts' region; the
    bid form's own alert, which a refused bid of the test raises, is not
    one.
14. The test waits out no pause: it ends each held trick with a key or a
    press, as a person may. It never sleeps for a fixed time: each wait is
    Playwright's own (an auto-waiting action or assertion, or
    `expect.poll`), each with a limit, and the whole test has a limit of
    six minutes.
15. When the browser test fails, a Playwright trace of each page is left
    under `web/test-results/`, and CI's `staging` job uploads that folder
    as an artifact.

The server:

16. When a stream's caller has been admitted (signed in and within the
    rate limit), and before its handler runs, the server logs one line at
    info level with the message `stream opened` and the attribute
    `procedure`, the stream's procedure as the other lines of the
    interceptor name it. The line carries the request's trace id as every
    line logged with the request's context does. A stream that is refused
    logs no such line. A unary call logs no such line.
17. The line holds no user id, game id, address or other personal data.

The repository:

18. `scripts/lint` checks the browser test's files: formatting, ESLint and
    the type check.
19. `scripts/worktree clean` treats `web/test-results/` as a folder a run
    recreates: it does not refuse a worktree for holding it.
20. CI's `staging` job installs the browser and passes, within its limit.

## Decisions

- **Playwright Test, in TypeScript, in `web/`.** `@playwright/test` is a
  development dependency of the front end, with Chromium alone. Reason:
  it is the library already chosen for real-browser tests, its supported
  form is the Node one, and `web/` already holds the Node toolchain, lint
  and type check. Rejected: a Go library driving the browser from
  `internal/stagingcheck` (the Go ports are not the project's supported
  form, and a second browser library would follow for the front end); a
  package of its own beside `web/` (a second lockfile and toolchain for
  one test).
- **Two areas of code, and end to end as an area of its own.** The
  backend and the front end each have a unit and an integration tier.
  End to end means the whole app as deployed, tested from outside, so it
  can run only where the whole stack runs: local staging. It is the area
  `e2e`, and the Go staging check is one of its two parts, beside the
  browser test: the check also deploys the whole stack and tests it from
  outside. Reason: each tier name then means one thing in every area. A
  test of the backend or the front end alone against real neighbours,
  such as the page against a fake server or a whole game over Connect
  against a real server and Postgres, is that area's integration tier,
  so neither area has an end-to-end tier. Rejected: the browser test as
  the end-to-end tier of a `staging` area whose integration tier is the
  staging check ("integration" would mean real services in two areas and
  the deployed stack in the third, and backend and front-end end-to-end
  tiers would remain as slots no test could fill); a second part of the
  integration tier chosen by a marker among the runner arguments; a Go
  test that starts Playwright (its output and its arguments would be
  nested inside `go test`).
- **The area is named `e2e`, not `staging`.** Reason: it names what the
  tests are; local staging is where they run now. `--help` and
  `docs/testing.md` say that it resets local staging and takes minutes,
  which the old name signalled.
- **The parts are chosen by `--deploy` and `--browser`,** in the place
  tiers take for the other areas. Reason: a quicker loop on one part, and
  runner arguments need one runner. Each flag names what its part checks,
  not its tool. Staging is reset and started once for a run of the
  command, however many parts it runs.
- **With nothing named, a run covers everything in the area; `--all-tiers`
  goes.** Reason: one rule for every area, and the fuller run is the
  safer default, since most runs are sessions checking their own work.
  Cost: a plain `scripts/test` needs Docker and runs the backend's
  integration tier, which Go never caches, so it is slower; `--unit` is
  the quick run. Rejected: the unit tier as the default for the code
  areas (two rules: one tier by default there, every part in `e2e`).
- **An unwired tier is skipped quietly when no tier was named.** Reason:
  a plain run must pass while the front end has no integration tests;
  naming the tier still reports it, exit 3.
- **Before review, a unit that changes how staging is built or deployed
  runs `scripts/test e2e`,** both parts: a change there can break the
  browser game as well as the staging check. The reviewer's
  `scripts/test` for the areas a diff touches now runs their integration
  tier, so the checks a session runs before presenting no longer list
  `scripts/test backend --integration`.
- **CI's job keeps the name `staging`.** It is not a required check, so
  the name binds nothing, and it describes what the job sets up.
- **A player on each backend by observing and correcting.** Nothing can
  choose a backend: Caddy sends to the service's name and Swarm picks a
  task for each new connection, so two people can land on one task. The
  server logs a stream's opening; the test reads which task holds each
  person's game stream before the game starts, moves one person until the
  two differ, and only then starts. Every move of the game then reaches a
  page through the other backend. Reason: the outcome is the same every
  run, on the stack production will run. Rejected: a header naming the
  backend on every answer (every client would see it for good); a
  test-only stack with a backend service and a front door for each person
  (no longer the stack production runs, and it stops testing Caddy and
  Swarm spreading calls); showing after the fact, from the line a stream
  logs when it closes, that some round was split (it proves one round,
  and leans on chance).
- **The correction is an in-app return, not a reload.** Leaving the game's
  page closes its `WatchGame` stream and returning opens one new
  connection. A reload opens two, `WatchUser` and `WatchGame`, which under
  Swarm's turn-by-turn placement could put the game's stream back on the
  same task every time.
- **Pauses are ended, not waited out.** A game has 184 tricks and each is
  held for two seconds by default, about six minutes if waited for. A key
  or a press ends a hold, which the page allows anyone. The timer of a
  hold is covered by the front end's unit tests.
- **The test plays without knowing the rules.** It takes what the page
  offers. Of the bids 1, 0 and 2 one is always allowed: the limit on bids
  of 0 bars only 0, the dealer's sum bars one value, and the smallest
  hand has two cards.
- **The staging check runs before the browser test.** It redeploys the
  backends, so the browser test finds the tasks it left; the placement
  check of criterion 9 reads the tasks as they then are.
- **The stream's backend is read from the response's `X-Trace-Id`
  header,** which every answer of the server carries, not from the header
  the page sends.

None of these needs a record in `docs/adr/`.

## Affected

### Binding

- `internal/api/interceptor.go`: the `stream opened` line of criteria 16
  and 17. Nothing else the interceptor logs or answers changes.
- `scripts/test`: criteria 1 to 6. What each existing scope runs, and how
  it reports, does not change: the backend's two tiers, the front end's
  unit tier and the staging check, now `e2e/deploy`. The exit codes keep
  their meanings. The usage text and its examples describe the areas, the
  tiers and the parts as criteria 1 to 6 do, and say that `e2e` resets
  local staging, needs an active swarm and takes minutes.
- `CLAUDE.md`, under "How we work": the checks run before presenting
  become `scripts/generate --check` and `scripts/vuln`, and a unit that
  changes `deploy/`, a Dockerfile, `scripts/staging` or
  `scripts/build-images` also runs `scripts/test e2e`. Under "Gotchas",
  the sentence reads "Arguments for the test runner go after `--`, with
  the area and one tier or part named first:", and the example becomes
  `scripts/test backend --unit -- -count=1 -run TestName ./internal/engine`.
  Nothing else in the file changes.
- CI's `checks` job runs `scripts/test` once, in place of `scripts/test`
  and `scripts/test backend --integration`. Its other steps stay.
- CI's `staging` job runs `scripts/test e2e`.
- `.claude/hooks/subagent-bash-guard.sh` and the agents' definitions do
  not change: subagents run the code areas, and the hook checks only the
  runner arguments.
- The browser test opens the site only at `https://localhost:8443`,
  accepting its certificate; sign-in takes the browser on to the fake
  provider at `http://fakeidp.localhost:8091` and back, which the test
  follows and does not restrict, with the browser's locale set to `en-GB`. It
  finds controls by role and by the en-GB text of a message, as the front
  end's other tests do, never by a class name. No `data-testid` is added
  to the app.
- The browser test adds nothing to the app's own code: no test hook, no
  setting, no change under `web/src`.
- `@types/node` is a second new development dependency: the test runs in
  Node and starts `docker`. The app's own `web/tsconfig.json` keeps its
  `types` as they are, so that the app's code still cannot use Node's
  interfaces; the browser test's files are type-checked under a
  configuration of their own, which `pnpm run typecheck` also runs.
- Prettier and ESLint ignore `web/test-results/`.
- Each person is a fresh one for each run, with a random part in the
  email and a display name of at most 20 characters.
- `docker service logs` is run with a limit and its output used as far as
  it arrived: it has been seen to print and never exit.
- The browser test's files are in `web/e2e/`, and Playwright's
  configuration is `web/e2e/playwright.config.ts`, inside that folder so
  that the browser test's TypeScript configuration, not the app's, covers
  it for the type check and ESLint. Playwright's output goes to
  `web/test-results/`, which `.gitignore` ignores.
- `.github/workflows/ci.yml`, the `staging` job: sets up pnpm and Node as
  the `checks` job does but with no cache, since only the `checks` job
  saves one, installs the front end's dependencies with
  `--frozen-lockfile`, installs Chromium with its system libraries, and
  uploads `web/test-results/` when the job fails. A new action is pinned
  by its commit, with its version in a comment, as the others are. The
  job's `timeout-minutes` stays at 15 unless a measured run of the job
  needs more; it then rises to the measured time plus five minutes,
  without stopping to ask, and the comment in `scripts/test` that relates
  the staging check's `go test` timeout to the job's limit is corrected.
  The staging check's own timeout of eight minutes stays. Only a game
  over five minutes (see "Open questions") stops the work.
- `deploy/Dockerfile.frontend` still builds without downloading a
  browser.
- The production dependencies are unchanged, so `scripts/vuln` checks
  what it did.

### Suggested shape

- **The log line.** In `WrapStreamingHandler`, the closure given to
  `guard` runs only after `admit` has passed, so the line goes at its
  start:
  `i.log.InfoContext(ctx, "stream opened", "procedure", conn.Spec().Procedure)`.
- **`web/e2e/playwright.config.ts`:** `testDir: "."`, one worker, no
  retries, `timeout` of six minutes, `outputDir: "../test-results"`
  (both relative to the configuration's folder), `reporter: "line"`, and
  `use: { baseURL: "https://localhost:8443", ignoreHTTPSErrors: true,
  locale: "en-GB", trace: "retain-on-failure" }`, with Chromium as the one
  project.
- **Keeping Vitest away:** in `web/vite.config.ts`,
  `test.exclude: [...configDefaults.exclude, "e2e/**"]`.
- **Types:** `web/e2e/tsconfig.json`, extending `../tsconfig.json` with
  `types: ["node"]` and `include: ["."]`; the
  `typecheck` script becomes `tsc --noEmit && tsc --noEmit -p e2e`.
  ESLint's project service then finds the nearer configuration for the
  test's files. Add `test-results` to `globalIgnores` in
  `web/eslint.config.js` and to Prettier's ignore file.
- **The return of criterion 9:** the second person reached the game by
  `page.goto`, so after a press on the header's "Nommie" link the game is
  the entry before in the history: `page.goBack()` returns to it through
  the router, with no page load.
- **`web/e2e/wholeGame.spec.ts`,** with helpers beside it:
  - `signIn(browser, name)`: a new context and page; open `/`; press
    "Sign in"; on the provider's form fill "Email" and "Name" and press
    "Sign in"; wait for the heading "Welcome, {name}".
  - `gameStreams(page)`: listens with `page.on("response")` and keeps the
    `x-trace-id` of each response whose address ends in
    `/nommie.v1.GameService/WatchGame`, in order. Its last entry is the
    page's open game stream; its length shows whether one was reopened.
  - `backendOf(traceId)`: runs
    `docker service logs nommie-local_backend` through `execFile` with a
    limit of ten seconds, and finds the line that holds
    `"msg":"stream opened"` and the trace id. The task is the last part,
    split on `.`, of the line's label before `@`, as
    `internal/stagingcheck/backends_test.go` reads it. A line may take a
    moment to arrive: ask again under `expect.poll`, with intervals of a
  second and a limit of ten.
  - `play(page)`: a loop until the Game Over page shows, known by its
    line "Game complete", which is a paragraph and not a heading. Each turn it waits, with `locator.or`, for whichever comes
    first of: the status of a hold ("… won the trick", "Round N is
    over"); an enabled "Submit bid"; "Confirm trumps"; a card button in
    the hand ("Your hand"); the "Game complete" line. Then it acts:
    - a hold: press Escape, which ends it and does nothing else;
    - a bid: fill "Your bid" with 1 and press "Submit bid"; if the field
      then has `aria-invalid="true"`, try 0, then 2;
    - trumps: press the first tile, then "Confirm trumps";
    - a card: press the first card button, then "Play card".

    After acting it waits until that control is gone or no longer
    enabled before looking again, so one turn is never acted on twice:
    "Submit bid" stays on the page, disabled, until bidding ends. The two people's loops run together
    under `Promise.all`.
  - The final scores: the test knows the two people's names and reads the
    two AI players' names from the first page. On each page it finds the
    row of the "Scores" table that holds each name and reads its score.
  - Criterion 13: a check after the game that neither page ever held the
    text "Reconnecting…" or an error toast, kept by a `MutationObserver`
    added with `page.addInitScript`, or by checking at each turn of the
    loop.
- **`scripts/test`:** the areas are `all`, `backend`, `frontend` and
  `e2e`. Collect the tier and part flags as now, then check them against
  the area. With none named, the tiers are `unit integration` for a code
  area and `deploy browser` for `e2e`, and a flag records that none was
  named, so the loop drops a scope that returns 3 instead of listing it
  as unwired. The runner-arguments check counts tiers after the defaults
  are set, so arguments with no tier named fail it. Rename the scope
  `staging/integration` to `e2e/deploy`. Move the reset and start of
  staging out of it into a function that does nothing on its second call
  in a run, and call it first in both `e2e` scopes. A start that failed
  prints its log and `starting local staging failed` once, in the first
  scope that asked; each later scope fails without trying again and
  without printing, and appears in the `FAIL:` line. Add the scope
  `e2e/browser`:
  `pnpm --dir web --silent exec playwright test --config e2e/playwright.config.ts "$@"`,
  with `--reporter=list` added before `"$@"` under `--verbose`, its output
  kept and printed on failure or under `--verbose`, as the Go scope's is.
  The runner-arguments message becomes
  `runner arguments need one area and one tier or part (see --help)`.
- **Elsewhere:** `web/test-results/` in `.gitignore` and in
  `is_disposable` of `scripts/worktree`. In CI,
  `pnpm --dir web exec playwright install --with-deps --only-shell chromium`
  and `actions/upload-artifact` with `if: failure()`.
- **Documents:** `docs/testing.md`: every `scripts/test backend -- …` and
  `scripts/test frontend -- …` in it gains `--unit`, the example under
  "Property tests" included; "Tiers" gives the two code areas' tiers, that
  a plain run covers every tier and needs Docker, that `--unit` is the
  quick run, and that a tier with no runner yet exits 3 only when named;
  under "Writing tests", the one exception to waiting on real time
  becomes the `e2e` area, each wait with a limit; "The staging check"
  becomes the `e2e` area: end to end defined as the whole app as
  deployed, tested from outside, its two parts and their flags, that
  staging is reset and started once for both, that it runs only when
  named, and that a developer installs the browser once with
  `pnpm --dir web exec playwright install chromium`. Its integration
  section notes that a plain run also runs the unit tests of the packages
  that hold integration tests twice. `docs/staging.md`: the table's row
  becomes `scripts/test e2e` and `--deploy` and `--browser`.
  `internal/stagingcheck/doc.go`: the command becomes
  `scripts/test e2e --deploy`. `docs/walkthrough.md`: each
  `scripts/test backend -- …` and `scripts/test frontend -- …` gains
  `--unit`, and the testing step's "`scripts/test` and
  `scripts/test backend --integration`" becomes `scripts/test`. `docs/setup/frontend-stream.md`, where it names the staging
  check's command;
  `docs/api.md`, where it describes what is logged for a call, for the
  `stream opened` line; `docs/web-app.md` or `docs/game-room.md`
  ("Testing") for where the browser test is and what it covers.
  `docs/rewrite/decisions.md`: under the required tests, delete the "Not
  yet built" paragraph on the complete game; under the front end's
  tests, delete the bullet on keeping real-browser tests against the
  real backend; in the scaling decision, reword the game room's bullet
  of the two tests as built, removing why it waited and naming
  `scripts/test e2e` as where it runs, and change nothing
  else there. The decision on time and network faults is left whole. `docs/setup/frontend-stream.md` and the handover's
  status line and order of work: the next unit is the real-browser tests
  of network faults.

## Open questions

None. Two things were not run during design and are to be measured first,
before the rest is built; each has a stated course if it turns out
otherwise.

- **That an in-app return moves the game's stream to the other backend.**
  It rests on Swarm placing new connections in turn and on Caddy opening a
  new connection for a new stream. If eight returns never separate the two
  people, stop and raise it: do not raise the number, and do not fall back
  to a reload or to chance.
- **How long the game takes.** The estimate is two to three minutes. If it
  is over five on the development machine or in CI, stop and raise it
  before raising any limit.

## Tasks

- [ ] Add `@playwright/test` to `web/`, with the configuration, the
      TypeScript and ESLint coverage and the Vitest exclusion; confirm
      the front end's image still builds without downloading a browser.
- [ ] Add the `stream opened` line. The test engineer writes its tests
      from criteria 16 and 17.
- [ ] With staging running on two backends, measure the two points under
      "Open questions" with a short script or a first cut of the test.
- [ ] Write the browser test and its helpers. It is written by the
      implementation session, not the test engineer: it is the unit's
      deliverable, and its fixtures and helpers are files the test
      engineer cannot write.
- [ ] Reshape `scripts/test` (criteria 1 to 6) and its usage text, and
      check each criterion by hand, exit codes included; change the lines
      of `CLAUDE.md`.
- [ ] `.gitignore` and `scripts/worktree` for `web/test-results/`.
- [ ] CI: the `checks` job's one `scripts/test`; the `staging` job's
      command, the browser, the dependencies, the artifact.
- [ ] Plant faults and confirm the browser test catches them: skip the
      correction so that both people may share a backend; have the server
      drop the announcement between processes; break a move's control on
      the page.
- [ ] Update the documents listed under "Suggested shape".
- [ ] Run `scripts/lint`, `scripts/test`, `scripts/generate` twice,
      `scripts/vuln` and `scripts/test e2e`; request the code review.

## Notes
