# Faster monitoring tests

## Goal

CI's `monitoring` job takes about 10.5 minutes, nearly all of it the Go
tests of `scripts/test e2e --monitoring` (`internal/stagingcheck`, build
tags `staging,monitoring`, the files `monitoring*_test.go`). Monitoring is
optional and secondary, so that is several times too long. This unit cuts
the suite to about a fifth of its time: it merges or drops tests that
repeat others, restructures the rest so that monitoring is brought up cold
only twice and nothing waits on a fixed sleep, deletes the tests whose
coverage is not worth their cost, and makes Loki report ready without its
default 15-second delay.

Baseline, measured locally on 2026-12-20 with
`scripts/test e2e --monitoring --verbose`: 44 tests, 547 s for the package,
plus about 40 s to reset and start local staging. A monitoring `up` from
nothing takes about 20 s, a `down` about 7 s, an `up` with everything
already running about 2 s. Per test, in seconds:

| Test (`TestMonitoring…`) | s | Test | s |
|---|---|---|---|
| LinesSurviveDownAndUp | 55.8 | EveryServiceHasLines | 6.7 |
| ResetRemovesTheSharedNetwork | 39.7 | LogsWhenNotRunning | 6.5 |
| OnlyTheEnvironmentsStacksArrive | 37.5 | GrafanaLogsHoldNoEmail | 6.5 |
| StartsWithNoSite | 32.2 | GrafanaReadsTheSitesLogsThroughLoki | 3.0 |
| SiteGoesDownAndComesBackUnderRunningMonitoring | 31.5 | GrafanaLinesReachLoki | 2.1 |
| UpMakesTheMissingSecret | 29.1 | UpTwiceReplacesNothing | 2.0 |
| SiteDeployReplacesNoMonitoringTask | 28.2 | UpTwiceReplacesNoGrafanaTask | 1.9 |
| LogsThroughTheDeployer | 28.1 | UsageErrorsExit2AndChangeNothing | 1.5 |
| UpThroughTheDeployer | 27.4 | CheckEnvironmentsChecksTheStackFile | 1.4 |
| GrafanaDashboardSurvivesDownAndUp | 26.9 | ContainersJoinExactlyTheirNetworks | 1.4 |
| AutomaticDeployContainer | 25.9 | HasMemoryLimitsAndBoundedLogs | 1.1 |
| UpDeploysTheStack | 22.3 | PublishesNoPortAndJoinsNoSiteNetwork | 1.1 |
| GrafanaNameDoesNotReachTheBackends | 20.4 | GrafanaSignsInTheAllowedEmail | 1.1 |
| LinesSurviveAnAlloyRestart | 18.4 | GrafanaHasOneProvisionedDataSource | 1.1 |
| LinesSurviveABackendReplacement | 17.9 | GrafanaRefusesAnyOtherEmail | 1.0 |
| BackendLineArrivesOnceWithItsTask | 15.5 | CheckEnvironmentsChecksTheLocalDifferences | 1.0 |
| TakesNoDeployLock | 12.6 | GrafanaIsHardened | 1.0 |
| LogsPrintsServiceAndQueryLines | 9.6 | GrafanaAnswersHealthy | 1.0 |
| DownLeavesTheSiteAndGrafanaAnswers502 | 8.4 | LokiIsHardened | 0.9 |
| SiteDeployWithMonitoringStopped | 8.4 | AlloyIsHardened | 0.9 |
| | | GrafanaHasNoOtherWayIn | 0.9 |
| | | GrafanaIsDormantInTheStackFileAlone | 0.0 |
| | | LokiRetentionIsThirtyDays | 0.0 |

The time is in cold `up`s that follow some test's `down` (about 210 s),
tests that take the site or a second stack down and up (about 140 s), and
fixed sleeps and restarts (about 130 s).

## Acceptance criteria

1. **The tests that remain.** After the unit, the `TestMonitoring…` tests
   are exactly these, each in the file named:
   - `monitoringchecks_test.go`: `CheckEnvironmentsChecksTheStackFile`.
   - `monitoringgrafanarender_test.go`: `GrafanaIsDormantInTheStackFileAlone`,
     `CheckEnvironmentsChecksTheLocalDifferences`.
   - `monitoringcommand_test.go`: `UpDeploysTheStack`,
     `UpTwiceReplacesNothing`, `UsageErrorsExit2AndChangeNothing`.
   - `monitoringgrafana_test.go`: `GrafanaSignsInTheAllowedEmail`,
     `GrafanaRefusesAnyOtherEmail`, `GrafanaHasNoOtherWayIn`,
     `GrafanaHasOneProvisionedDataSource`,
     `GrafanaReadsTheSitesLogsThroughLoki`,
     `ContainersJoinExactlyTheirNetworks`,
     `GrafanaNameDoesNotReachTheBackends`, `GrafanaLogsHoldNoEmail`.
   - `monitoringhardening_test.go`: `LokiIsHardened`, `AlloyIsHardened`,
     `GrafanaIsHardened`, `PublishesNoPort`,
     `HasMemoryLimitsAndBoundedLogs`.
   - `monitoringlogs_test.go`: `LogsPrintsServiceAndQueryLines`,
     `LogsThroughTheDeployer`, `BackendLineArrivesOnceWithItsTask`,
     `EveryServiceHasLines`, `OnlyTheEnvironmentsStacksArrive`.
   - `monitoringstopped_test.go` (new), in this order:
     `DownKeepsTheVolumes`, `LogsWhenNotRunning`,
     `DownLeavesTheSiteAndGrafanaAnswers502`, `UpMakesTheMissingSecret`.

   `monitoringsitedown_test.go` no longer exists. The checks of each test
   are those it has today, except as criteria 2 to 9 say.
2. **`UpDeploysTheStack`** also requires Grafana's `/api/health` to answer
   200 with `"database": "ok"`, the check `GrafanaAnswersHealthy` made.
3. **`UpTwiceReplacesNothing`** requires the tasks of Loki, Alloy and
   Grafana to be unchanged by a second `up`.
4. **`GrafanaHasOneProvisionedDataSource`** checks the data source's type,
   URL, `isDefault` and `readOnly`, and no longer sends a DELETE.
5. **`GrafanaIsHardened`** checks that Grafana's container runs as a user
   that is not root, has a read-only root filesystem, drops capability
   `ALL` and has no bind mount. Its memory limit, log settings and ports
   are checked by `HasMemoryLimitsAndBoundedLogs` and `PublishesNoPort`,
   not again here.
6. **`PublishesNoPort`** requires, for Loki, Alloy and Grafana, that the
   service publishes no port and the container has no port binding and no
   published port. Which networks a container joins is checked by
   `ContainersJoinExactlyTheirNetworks` alone.
7. **`BackendLineArrivesOnceWithItsTask`** requires the marked line to be
   in Loki exactly once in the first answer that holds it, with no fixed
   wait before counting. Its labels, task and "task is not a label" checks
   are unchanged.
8. **`OnlyTheEnvironmentsStacksArrive`** starts the two containers outside
   the environment's stacks (one with no stack label, one labelled
   `com.docker.stack.namespace=nommie-local-other`), and then a container
   named `nommie-local-automatic-deploy` logging a marker of its own. It
   waits, polling, up to 30 s for that marker's line; requires it exactly
   once in the first answer that holds it, with labels `stack=nommie-local`
   and `service=automatic-deploy`; and then requires that neither outside
   marker is in Loki under `{stack=~".+"}` or `{service=~".+"}`. Last, it
   makes today's check that every stream's stack is one of the
   environment's four and has a service label, so that the check also
   covers the streams of the three containers. No fixed sleep.
9. **`DownKeepsTheVolumes`** is today's test unchanged in what it checks.
   `UpMakesTheMissingSecret` is today's test unchanged in what it checks,
   and is the last test of the package.
10. **No fixed waits.** No `time.Sleep` in the monitoring test files
    except as the interval of a loop that polls for a condition with a
    deadline.
11. **Each test runs alone.** Every test that needs monitoring running
    starts with `monUp`; every test that needs it stopped starts with
    `monDown`. Shown by running, each alone with `-run '^…$'`, once after
    a full run (monitoring down): `GrafanaNameDoesNotReachTheBackends`,
    `OnlyTheEnvironmentsStacksArrive`, `LogsWhenNotRunning`; and once with
    monitoring up: `DownKeepsTheVolumes`.
12. **Loki reports ready at once.** `deploy/loki-config.yaml` sets
    `ingester.lifecycler.min_ready_duration` to `0s`. Checked by timing
    `deploy/monitoring local up` from nothing (no stack, volumes removed),
    twice, discarding a first run after an image pull: each at most 17 s,
    against about 20.6 s with the default (measured 2026-12-20, when the
    setting gave 15.4 to 15.6 s). Above 17 s, stop and raise it.
13. **The suite's time.** `scripts/test e2e --monitoring --verbose` passes
    locally with the package taking at most 150 s (estimate: 80 to 110 s).
    Above 150 s, stop and raise it before going on.
14. **The documents** match: `docs/testing.md`'s `--monitoring` entry, and
    the test speed track as "Tasks" says. `docs/monitoring.md` does not
    change: its statement that lines arrive through a rolling replacement
    of the backends and a restart of Alloy describes behaviour this unit
    leaves as it is, shown by the tests when they last ran; only the test
    that would catch a regression is removed.

## Decisions

- **Duplicates merged or dropped.** `UpTwiceReplacesNoGrafanaTask` into
  `UpTwiceReplacesNothing`; `GrafanaAnswersHealthy` into
  `UpDeploysTheStack`; `GrafanaLinesReachLoki` dropped, since
  `EveryServiceHasLines` covers Grafana; Grafana's memory, log and port
  checks in `GrafanaIsHardened` dropped, being in
  `HasMemoryLimitsAndBoundedLogs` and `PublishesNoPort`; the network half
  of `PublishesNoPortAndJoinsNoSiteNetwork` dropped, as
  `ContainersJoinExactlyTheirNetworks` checks every container's networks
  exactly; `UpThroughTheDeployer` dropped, as `LogsThroughTheDeployer`
  shows the same pass-through; `AutomaticDeployContainer` merged into
  `OnlyTheEnvironmentsStacksArrive` (criterion 8). Reason: each repeats a
  check another test makes.
- **What tests Grafana or Loki rather than this repository is dropped.**
  The refused DELETE of the data source (Grafana enforcing `readOnly`) and
  `LokiRetentionIsThirtyDays` (two lines of a YAML file checked against
  themselves). `GrafanaHasNoOtherWayIn` stays: it is a security check of
  this repository's settings, and costs under a second.
- **Monitoring is brought up cold twice per run.** Tests that need it
  stopped are in one file, `monitoringstopped_test.go`, which sorts last,
  so a run is one cold `up` (`UpDeploysTheStack`), every test that needs
  monitoring running, then the stopped window, and the second cold `up` in
  `UpMakesTheMissingSecret`, which must start from a `down`. Go runs a
  package's tests in file-name order, then source order. Each test still
  sets its own state with `monUp` or `monDown`, which cost about 2 s when
  nothing changes, so a test run alone passes and order affects only
  speed. Rejected: one `up` in `TestMain` with tests assuming it, since a
  test run alone would then depend on state it does not set.
- **Fixed sleeps are replaced by a condition.** Alloy discovers containers
  every 5 s (`deploy/alloy-config.alloy`), so once a container started
  after the outside ones has its line in Loki, a discovery has seen the
  outside ones too. The "arrives once" checks count the first answer that
  holds the line instead of waiting 5 or 10 s for a doubled line: a
  doubled line from the same source arrives in the same or the next push,
  and catching a late duplicate is not worth the wait.
- **Deleted for their cost** (the coverage they hold is not worth it for
  an optional service): `ResetRemovesTheSharedNetwork`,
  `SiteGoesDownAndComesBackUnderRunningMonitoring` and `StartsWithNoSite`
  (the whole site or a second stack down and up, for how the two stacks
  treat a shared network; `GrafanaIsDormantInTheStackFileAlone` still shows
  Grafana at 0 replicas outside local staging);
  `SiteDeployReplacesNoMonitoringTask`, `SiteDeployWithMonitoringStopped`
  and `TakesNoDeployLock` (that code which never touches monitoring leaves
  it alone; the `staging` job deploys with monitoring stopped on every
  change); `LinesSurviveAnAlloyRestart` and
  `LinesSurviveABackendReplacement` (no line lost or doubled through a
  restart: a loss of coverage, accepted, and mostly Alloy's behaviour;
  the behaviour itself is unchanged); and the
  reading back of a log line (`LinesSurviveDownAndUp`) and a dashboard
  (`GrafanaDashboardSurvivesDownAndUp`) after `down` and `up`, leaving
  `DownKeepsTheVolumes` to show the volumes remain. Rejected: keeping the
  backend-replacement test, the most often exercised restart, at 18 s.
- **Loki's `min_ready_duration` is `0s` in every environment.** The 15 s
  default lets an instance settle into a ring shared with others; this Loki
  is one instance on an in-memory ring. Measured: a cold `up` falls from
  about 20.6 s to about 15.5 s. It shortens every real restart too, which
  is why it goes in the shared config rather than a test-only one.
  Rejected: shortening the health checks' 5 s interval, which would mean
  more frequent checks in production for a test's sake.
- No decision here needs an ADR: test layout and one Loki setting are no
  lasting architectural choice.

## Affected

### Binding

- The test inventory and checks of criteria 1 to 9.
- `deploy/loki-config.yaml`: the one setting of criterion 12, with a
  comment giving its reason in a sentence. Nothing else in `deploy/`
  changes.
- `scripts/test`'s monitoring flags (`-p 1 -parallel 1`, `-timeout 20m`)
  do not change.
- `TestMain` in `monitoringhelpers_test.go` still leaves monitoring
  stopped with its volumes removed.
- `docs/testing.md`, the `--monitoring` entry: no longer says the tests
  run through a rolling replacement of the backends and a restart of
  Alloy, or take the site down and up under a running Grafana.

### Suggested shape

- `monitoringsitedown_test.go`: delete the file. Its helpers
  `runStagingScript`, `leaveTwoBackendsAtEnd` and `requireSiteAnswers` go
  with it unless another file uses them (check with `grep`).
- `monitoringcommand_test.go`: delete `TakesNoDeployLock`,
  `SiteDeployWithMonitoringStopped`, `SiteDeployReplacesNoMonitoringTask`,
  `LinesSurviveDownAndUp`; move `DownKeepsTheVolumes` to the new file.
  `stackListed`, `networkExists` and `volumeExists` stay where they are.
- `monitoringgrafana_test.go`: delete `GrafanaAnswersHealthy`,
  `UpTwiceReplacesNoGrafanaTask`, `UpThroughTheDeployer`,
  `GrafanaDashboardSurvivesDownAndUp`, `GrafanaLinesReachLoki`; move
  `GrafanaIsHardened` to `monitoringhardening_test.go`, and
  `DownLeavesTheSiteAndGrafanaAnswers502` and `UpMakesTheMissingSecret` to
  the new file. `removeWithin` and `removeError` stay (used by
  `UpMakesTheMissingSecret`).
- `monitoringlogs_test.go`: delete `AutomaticDeployContainer`,
  `LinesSurviveABackendReplacement`, `LinesSurviveAnAlloyRestart`; move
  `LogsWhenNotRunning` to the new file.
- `monitoringhelpers_test.go`: delete what no test uses any more, likely
  `monCaller`, `monCall`, `startCalls`, `stop`,
  `requireEveryAnsweredCallOnce` and `ensureTwoBackendsAtEnd`. `go vet`
  with the tags (`-tags staging,monitoring`) shows what is unused only
  partly; search each name.
- `monitoringchecks_test.go`: delete `LokiRetentionIsThirtyDays`.
- The comments `// Criterion N.` above tests cite the criteria of a plan
  no longer in the repository. Remove the comment from every test this
  unit changes in what it checks (the seven named to the test engineer
  under "Tasks"); a test moved to another file unchanged, or not touched,
  keeps its comment, to avoid churn.
- `deploy/loki-config.yaml`:
  ```yaml
  ingester:
    lifecycler:
      # One instance on an in-memory ring has no ring to settle into:
      # report ready as soon as it is.
      min_ready_duration: 0s
  ```

## Open questions

None.

## Tasks

- [ ] Delete the tests and the file listed under "Suggested shape", and
      the helpers left unused; move the tests named there to their new
      files unchanged.
- [ ] Add the Loki setting to `deploy/loki-config.yaml`.
- [ ] Name to the `test-engineer` subagent the tests that change in what
      they check, with this plan's path: `UpDeploysTheStack`,
      `UpTwiceReplacesNothing`, `GrafanaHasOneProvisionedDataSource`,
      `GrafanaIsHardened`, `PublishesNoPort` (renamed from
      `PublishesNoPortAndJoinsNoSiteNetwork`),
      `BackendLineArrivesOnceWithItsTask`, `OnlyTheEnvironmentsStacksArrive`
      (criteria 2 to 8, 10). Check its diff touches only those.
- [ ] Plant faults one at a time and confirm a test fails for each, then
      revert: `deploy/monitoring` `down` removing the Loki volume
      (`DownKeepsTheVolumes`); Alloy's keep rule in
      `deploy/alloy-config.alloy` widened to any stack beginning
      `nommie-local` (`OnlyTheEnvironmentsStacksArrive`); Grafana's
      `cap_drop` removed from `deploy/monitoring.yaml`
      (`GrafanaIsHardened`).
- [ ] Run `scripts/test e2e --monitoring --verbose`; record the package's
      time and the slowest tests (criterion 13). Run the tests of
      criterion 11 alone.
- [ ] Time a cold `deploy/monitoring local up` (criterion 12); leave
      monitoring stopped with its volumes removed afterwards.
- [ ] Update `docs/testing.md`'s `--monitoring` entry.
- [ ] Update `docs/setup/test-speed.md`:
      - the `monitoring` row of the table: the new local time in
        "Locally", and "not yet measured" in "CI"; and in "What gates a
        run", drop "about 11 minutes" for `monitoring`, saying only that
        nothing waits on it;
      - the "**Monitoring:**" paragraph of "Where the time goes": the
        new package time, the slowest tests, and that monitoring comes up
        cold twice per run;
      - "Next": the first item becomes "The end-to-end jobs, after CI's
        `monitoring` time is measured on a run of `main` and recorded";
      - "Open": remove the monitoring item;
      - "Tried and set aside": two entries, "Keeping the
        backend-replacement monitoring test (18 s): the one restart a
        deploy makes every time, set aside with the other tests of lines
        through a restart" and "Shorter health-check intervals for
        monitoring, to come up faster: more frequent checks in production
        for a test's sake". The other deleted tests are not listed.
      - In `docs/setup/handover-to-claude-code.md`, the track's status
        line becomes "Next: the end-to-end jobs (`test-speed.md`)".
- [ ] `scripts/test e2e`, since the unit changes `deploy/`;
      `scripts/generate --check` (or a second `scripts/generate` changing
      nothing) and `scripts/vuln`; then the `code-reviewer` subagent.

## Notes
