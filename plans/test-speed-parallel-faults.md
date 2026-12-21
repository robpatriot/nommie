# Run the network-fault browser tests at once

## Goal

The three tests in `web/e2e/networkFaults.spec.ts` run one after another,
about 74 s in all, and set the pace of the `staging-browser` job. Run at
once, the file takes about as long as its slowest test, about 36 s. A local
trial (parallel mode in the file and four workers) passed four runs in four,
with each test's time unchanged, and cut the browser step from 119 s to
71–87 s.

What stands in the way is the sign-in rate limit. Run at once, the browser
tests sign in eight people, 16 requests to the sign-in endpoints from one
address within seconds. Each backend process counts them apart, with a
burst of 10, and the two backends of local staging share the requests by
connection, so a run passes only when they split evenly enough. The burst of
the sign-in limit becomes a setting; local staging sets it high enough that
the split never matters. The setting also serves a crowd behind one address,
such as a club or an event, signing in together.

## Acceptance criteria

1. With `SIGN_IN_BURST` unset or empty, `config.Load` gives a
   `SignInBurst` of 0, and the limits the server builds from a burst of 0
   are `api.DefaultLimits`: sign-in 10 at once then one every 6 s; calls
   300 at once then 50 a second.
2. With `SIGN_IN_BURST` set to a whole number of 1 or more, written in
   decimal digits only, `config.Load` gives that number as `SignInBurst`,
   and the limits the server builds from it have that sign-in burst, the
   sign-in rate of one every 6 s, and the calls limit of
   `api.DefaultLimits`.
3. With `SIGN_IN_BURST` set to anything else (`0`, `-1`, `abc`, `1.5`,
   `+5`, ` 5`, or a number too large for an `int`), `config.Load` fails,
   and its error names `SIGN_IN_BURST` alongside any other setting that is
   wrong, as it does for the others. The error does not repeat the value.
4. Local staging's backends run with `SIGN_IN_BURST` set to 40; the base
   stack (`deploy/stack.yaml`), and so public staging and production, does
   not set it.
5. The tests of `web/e2e/networkFaults.spec.ts` run at once, each in a
   Playwright worker of its own with its own two people, forwarder and
   cut-off browser, beside the file `twoBackends.spec.ts`: `playwright.config.ts`
   allows four workers.
6. `scripts/test e2e` passes locally with the fault tests at once. CI's
   `staging-browser` job runs them once the pull request is up; a failure
   there that needs more than a re-run is handled as CLAUDE.md says for a
   fix that changes behaviour: the merge is cancelled and the work stops
   for review.

## Decisions

- **Only the sign-in burst is a setting, `SIGN_IN_BURST`. ADR, amends
  record 20.** Record 20 says the limits are constants in code. The burst
  is the part that a crowd signing in together, or a test run, presses on.
  Rejected: making all four numbers (burst and rate of both limits)
  settings, which adds settings nothing needs; a switch that turns the
  limits off for tests, which removes a protection if it ever reached
  production; a retry in the browser tests' `signIn` that waits out a
  refusal, which puts real waits in the run; signing the people in one
  after another before the tests, which must assume every request reaches
  one backend and so waits up to about 36 s each run; sharing one person
  across the three fault games, which changes what the tests do and still
  needs 12 requests.
- **An invalid value stops the server starting**, as every other setting
  does, so that a typo does not quietly leave the default in force. Unset or
  empty is the default, as `TRUSTED_PROXIES` and `ALLOWED_EMAILS` treat it.
  No upper bound: the operator sets the number.
- **`SIGN_IN_BURST` is an allowed difference between local staging and
  the public stack.** `scripts/check-environments` fails on any difference
  not on its list, so that what local staging shows is what runs in
  public; the raised burst is deliberate, like the address and the
  provider's settings already listed, and the list is where each such
  difference is named. Local staging then signs in under a looser limit
  than public, and no test there checks the limit. Rejected: a separate
  file of test-only settings, which would escape the check unnamed; the
  same value in the public stack, which loosens production for a test.
- **Local staging sets 40.** That is more than twice the 16 requests a
  browser run makes, even if all of them reach one backend, and leaves room
  for the staging check's own sign-ins and for more people later.
- **Parallel mode for the fault file, not a rewrite of its setup.** In
  Playwright's parallel mode each worker runs the file's `beforeAll` and
  `afterAll` for itself, so each test already gets its own people,
  forwarder and cut-off browser from the code as it stands. A test that
  fails restarts its worker, which runs `beforeAll` again.
- **Four workers**: one for each fault test and one for the two-backend
  test, so nothing waits for a free worker.

## Affected

### Binding

- `internal/config`: `Config` gains the sign-in burst, read from
  `SIGN_IN_BURST` by `Load`, checked as the criteria say, with a
  `SignInBurstVar` constant beside the others.
- `cmd/server/main.go`: the limits passed to `api.NewHandler` come from a
  function of the burst, `serverLimits(signInBurst int) api.Limits`:
  `api.DefaultLimits` with the sign-in burst replaced when it is above 0.
  Its test is in `cmd/server` (package `main`), written by the lead
  session from criteria 1 and 2.
- `api.DefaultLimits` keeps its values; `internal/api/limits_test.go`
  stays as it is.
- `deploy/stack.local.yaml`: the backend's environment gains
  `SIGN_IN_BURST: "40"`, with a comment saying why (the browser tests sign
  in many people at once from one address). `deploy/stack.yaml` and
  `deploy/stack.public.yaml` are not changed.
- `scripts/check-environments`: `SIGN_IN_BURST` joins the backend's
  settings in `ALLOWED`, and nothing else in the check changes.
- `web/e2e/networkFaults.spec.ts`: `test.describe.configure({ mode:
  "parallel" })`, with a comment that each worker runs `beforeAll` for
  itself and so each test has its own rig. The tests themselves do not
  change.
- `web/e2e/playwright.config.ts`: `workers: 4`, and its comment rewritten:
  each fault test and the two-backend file in a worker of its own; local
  staging raises the sign-in burst so that their sign-ins at once fit.
- Documents:
  - `docs/adr/0020-rate-limits-count-by-address-in-memory.md` amended in
    place: the sign-in burst is a setting, the rest constants in code;
    status line gains "amended on" with the date.
  - `docs/api.md`, "Rate limits": the table's sign-in burst is the default,
    `SIGN_IN_BURST` changes it, with what values it takes and that anything
    else stops the server starting; the line "The limits are
    `api.DefaultLimits`" says the setting replaces the burst.
  - `.env.example`: `SIGN_IN_BURST=` with a comment, beside
    `TRUSTED_PROXIES`.
  - `docs/testing.md`, the paragraph on the browser tests' files and
    workers: the fault file's tests run at once, each in a worker; the
    sign-in limit no longer bounds the workers on local staging because
    it sets the burst; `-- --workers=1` still gives a serial run.
  - `docs/setup/test-speed.md`: "What paces each suite" and "Next" for the
    browser job, and the latest measurements as `.claude/rules/docs.md`
    says. The track file records no figures (they are generated into the
    gitignored `.test-timings/timings.md`): it updates what paces the
    browser job and removes the done item from "Next". The handover's
    status line for test speed.
  - `docs/deployment.md`: the row for `stack.local.yaml` in the table of
    files of differences names the raised sign-in burst.

### Suggested shape

- In `internal/config/config.go`, `SignInBurst int` in `Config`, 0 when
  unset, documented as "the sign-in limit's burst, or 0 for the default".
  Parsed with `strconv.Atoi` after checking the value is digits only (Atoi
  accepts a sign), and joined into `Load`'s `errors.Join` as
  `fmt.Errorf("%s is malformed", SignInBurstVar)`.
- In `cmd/server/main.go`:

  ```go
  func serverLimits(signInBurst int) api.Limits {
      limits := api.DefaultLimits
      if signInBurst > 0 {
          limits.SignIn.Burst = signInBurst
      }
      return limits
  }
  ```

- Config tests in a new file `internal/config/config_signinburst_test.go`,
  in the style of `config_proxies_test.go`, written by the test engineer
  from criteria 1–3 as far as `config.Load` shows them.

## Open questions

None.

## Tasks

- [ ] `SIGN_IN_BURST` in `internal/config` and its use in `cmd/server/main.go`.
- [ ] Config tests from criteria 1–3, by the test engineer; check its diff
      and plant faults. The test of `serverLimits` in `cmd/server`, by the
      lead session.
- [ ] `deploy/stack.local.yaml` sets 40; `scripts/check-environments`
      allows it.
- [ ] Parallel mode in `networkFaults.spec.ts`; four workers in
      `playwright.config.ts`, with its comment.
- [ ] `scripts/test backend`, `scripts/test e2e`, and
      `scripts/test-timings local staging-browser` for the new times.
- [ ] ADR 20 amended; `docs/api.md`, `.env.example`, `docs/testing.md`
      updated.
- [ ] Track file `docs/setup/test-speed.md` and the handover's status line.
- [ ] Code review; `scripts/generate --check` and `scripts/vuln`.

## Notes
