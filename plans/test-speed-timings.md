# Test timings script

## Goal

Test-speed work needs current timings for every CI job, both from CI and
from this machine, gathered the same way each time so that one set of
figures can be compared with the next. Today each session measures by
hand, by whatever method it picks, and copies the figures into
`docs/setup/test-speed.md`, where they go stale.

`scripts/test-timings` gathers them: `ci` from the latest qualifying run
of the CI workflow, and `local` by running each CI job's test steps on
this machine. Both write to one gitignored file in a fixed layout. The
track file explains how to read that file and holds no figures. A
test-speed session starts by generating it.

## Acceptance criteria

No automated tests. Each criterion is checked by the manual runs in the
Tasks, against what `gh` and the CI page show for the same run and what the
suites print. A criterion no run reaches (a failed step, `nproc` below
four) is checked by reading the script.

### CI

1. **Run selection, default.** `ci` reads the CI workflow's
   (`.github/workflows/ci.yml`) runs of `push` events on `main`, newest
   first, at most 20, and uses the newest that qualifies. A run qualifies
   when all of the following hold:
   - it has completed and its conclusion is not `cancelled`;
   - it is not documents-only: its `backend-tests` job has a step named
     `Run scripts/test backend` whose conclusion is not `skipped`;
   - its caches were warm: the `lint` job's log contains
     `Cache restored from key: go-lint-` and the `backend-tests` job's log
     contains `Cache restored from key: go-backend-tests-` (the `lint`
     job also restores pnpm's cache, under another key), and in
     the `staging` job the step whose name starts with `Run docker load`
     did not conclude `skipped` (that step runs only when Caddy's image
     was restored from the cache).

   A run that failed but otherwise qualifies is used. Each newer run that
   was passed over is listed in the output file with its id and one
   reason: the first that applies of `in progress` (any status other
   than `completed`), `cancelled`,
   `documents only` and `cold cache`, in that order. A documents-only run
   restores no cache, so it is reported as `documents only`.
2. **Run selection, by branch.** `ci --branch NAME` does the same over
   runs of `pull_request` events whose head branch is `NAME`.
3. **Run selection, by id.** `ci --run ID` uses that run whether or not it
   qualifies. The output file lists every reason of criterion 1 that
   applies to it, if any. `--branch` and `--run` together are a usage
   error (exit 2).
4. **Nothing qualifies.** If none of the 20 newest runs qualifies, `ci`
   exits 1, prints each run's id and reason, and changes no file. If
   there are no runs at all (a branch with no pull request run, say), it
   exits 1 saying so, and changes no file.
5. **Rows.** For the chosen run, each job whose conclusion is not
   `skipped` gives one row for the whole job (started to completed, in
   whole seconds), and one row for each step whose name starts with
   `Run scripts/` and whose conclusion is not `skipped`. A row is named by
   the step's name without `Run `, cut before the first argument that
   starts with `"`, `'`, `$` or `>` (`scripts/test backend`,
   `scripts/test e2e --release`, `scripts/publish-images`). The step
   `Run scripts/ci-docs-only >> "$GITHUB_OUTPUT"` gives no row: it takes
   no time, and its name carries the workflow's redirection. Each row
   carries its conclusion. A row whose
   conclusion is not `success` shows it after its time in brackets:
   `168 s (failure)`.
6. **Header.** The CI section names the run's id, its URL, its event and
   branch, its head commit (short) and when it started.

### Local

7. **What runs.** `local` with no arguments runs every job below, in this
   order and one at a time, and each step in its order. `local JOB...`
   runs only the jobs named, in the same order. A name that is not one of
   these exits 2 and lists the valid names.

   | Job | Steps |
   |---|---|
   | `backend-tests` | `scripts/test backend --verbose` |
   | `lint` | `scripts/lint`, then `scripts/test frontend` |
   | `vulnerabilities` | `scripts/vuln` |
   | `staging` | `scripts/test e2e --verbose` |
   | `release-test` | `scripts/test e2e --release --verbose` |
   | `monitoring` | `scripts/test e2e --monitoring --verbose` |

   Each step's row is named as in CI, without `--verbose`
   (`scripts/test backend`), so that the CI and local times of a step
   share a row.
8. **Four cores.** `backend-tests` runs under `taskset -c 0-3` when the
   machine has four or more cores (`nproc`). Otherwise it runs unpinned.
   Which of the two is shown in the note under the table (criterion 17),
   not in the row. No other job is pinned.
9. **Timing.** A step's time is its wall-clock time, in whole seconds. A
   job's time is the sum of its steps' times.
10. **Failure.** A step that exits non-zero is recorded as `failed` with
    its time, shown as `168 s (failed)`, and its job's row shows its
    summed time with `(failed)` too. The job's later steps do not run, as
    in CI, and have no local figure (`—`). Later jobs still run, and
    `local` exits 1 at the end.
11. **Partial runs.** A job not run this time keeps its earlier local rows
    and slowest-test lists, with the date and commit they were taken at.
    A job run this time replaces all of its earlier local rows and
    lists.
12. **Commit.** Each local job records when it ran and the short commit
    of `HEAD`, followed by `+ uncommitted` when `git status --porcelain`
    is not empty.
13. **Raw output.** Each step's combined output is written to
    `.test-timings/logs/<job>--<step slug>.log`, replacing that file's
    earlier copy. The slug is the row's name (criterion 7) without its
    leading `scripts/`, each run of characters other than letters and
    digits replaced by one `-`, and no `-` at either end:
    `backend-tests--test-backend.log`,
    `release-test--test-e2e-release.log`, `lint--lint.log`.
14. **Slowest Go tests.** From the output of a Go step
    (`scripts/test backend --verbose` and the three `scripts/test e2e`
    steps), the 10 slowest top-level tests, taken from unindented lines
    `--- PASS|FAIL|SKIP: Name (12.34s)`, each with its package, and the
    10 slowest packages, from `ok`/`FAIL` lines
    (`ok  <package>  12.345s`). A test's package is the package of the
    next `ok`/`FAIL` line after it, since `go test -v` prints a package's
    test lines before its result line. Subtests (indented lines) are not
    listed, nor packages whose line says `(cached)` in place of a time.
15. **Slowest browser tests.** From the output of
    `scripts/test e2e --verbose`, the 10 slowest tests in Playwright's list
    reporter's lines (`✓  3 [chromium] › file.spec.ts:10:5 › title (1.2m)`),
    with durations given in `ms`, `s` or `m`.

### Output

16. **Files.** Everything goes under `.test-timings/` at the repository
    root, which `.gitignore` lists: `ci.json` and `local.json` hold each
    half's latest results, `timings.md` is rendered from both, and `logs/`
    holds the raw output. `ci` rewrites `ci.json`, `local` updates
    `local.json`, and both render `timings.md` again. Either half
    renders without the other's file: its column is then empty.
17. **Layout of `timings.md`.**
    - The CI header (criterion 6) and any runs passed over (criterion 1).
    - One table with the columns Job, Step, CI and Local. The six jobs of
      criterion 7 come first, in that order: a row for the job (Step
      empty), then its steps. Within a job the steps follow CI's order,
      and a local step CI lacks follows them in the order of criterion 7.
      So `lint` lists `scripts/check-no-plans`,
      `scripts/fetch-release-tag`, `scripts/lint`,
      `scripts/generate --check`, `scripts/test frontend`, and
      `staging` lists `scripts/build-images` before `scripts/test e2e`.
      Then come the jobs CI has and the list does not (`checks`, `scope`,
      `publish`), in the order of the jobs API, each with its steps. A
      cell with no figure shows `—`. Times are in whole seconds
      (`168 s`).
    - Under the table, for each local job: when it ran, its commit, and
      whether it was pinned.
    - Then, for each Go or browser step run locally, its slowest packages
      and tests.
18. **Exit codes.** 0 done, 1 a suite failed or no CI run qualified, 2 a
    usage error, 3 GitHub could not be consulted. With 3 no file changes.
    `scripts/test-timings --help` describes both commands, the files and
    the exit codes.

## Decisions

- **Not committed.** The output is gitignored. Test-speed work comes in
  bursts, and between them the figures go stale. A session starts by
  generating them anew, and a committed file would only look like the
  current figures. Rejected: a committed generated file refreshed by each
  unit.
- **Latest run, no averaging.** The CI half reports one run, the newest
  that qualifies, and excludes runs that change nothing measurable
  (documents only) or that started cold (a missed Go or Caddy cache).
  Rejected: a median over several runs. It blurs a change into the runs
  before it, and run-to-run noise is judged by whoever reads the file, as
  "Ways to measure" in the track file says.
- **`main` by default, a branch or run by name.** `main` is the shared
  baseline and the only place `release-test` runs. Naming a branch
  compares a test-speed branch's pull request run with it before the
  merge.
- **Local rows mirror CI's jobs.** One table with CI and local side by
  side, row for row. Each job runs alone and in series, since the suites
  would otherwise compete for the CPU and for local staging. Only the
  backend is pinned to four cores: the end-to-end suites wait on Docker,
  not on the CPU, and pinning the Docker side needs a background watcher
  that is out of proportion here.
- **Local staging builds its own images.** Locally, `scripts/test e2e`
  builds images through `scripts/staging up` (`build-images
  --allow-dirty`, a new tag each time, from a warm layer cache). In CI the
  images are built in a step before the tests. So the local `staging` row
  includes a build, and `scripts/build-images` has no local row. The track
  file says so. Rejected: running `scripts/build-images` locally as a
  step. It would be built again by the e2e run, and it skips a commit
  already built, so its time would mean nothing.
- **Caches as they are.** Local runs take Go's build and test caches as
  they find them, so a repeated `local backend-tests` on unchanged code
  replays stored unit results and runs fast. CI restores the cache the
  last push to `main` saved, and is slower when it misses (such a run is
  passed over by default). Rejected: clearing the test cache before the
  local backend step, which would time work CI does not do either.
- **Per-test times locally only.** CI's logs give no time by test, because
  `scripts/test` prints only its summary. Saving `go test -json` output as
  a CI artifact is a separate change, left for later.
- **Parsing `--verbose` output, not `-json`.** `scripts/test` takes runner
  arguments only with one area and one tier or part, so `-json` would mean
  running `backend` as two commands and `e2e` as two, which starts staging
  twice. That is not what CI runs. `--verbose` runs the same scopes and
  prints each test's time.
- **Bash, with `gh`, `jq` and `awk`; no tests.** The output is read by a
  person, during a burst of test-speed work, beside the CI page and the
  suites' own output, so a wrong figure shows at once, and a fault in the
  tool ships nothing wrong. Tests of it would add to the suites whose time
  this work cuts. A single script matches the rest of `scripts/` and adds
  nothing to the lint, vulnerability or test runs. Rejected: a Go program
  with fixture tests.
- **No ADR.** A development tool. Its choices are in its help and in the
  track file.

## Affected

### Binding

- `scripts/test-timings`: the commands, flags, files and exit codes of
  the criteria above.
- `.gitignore`: `/.test-timings/`.
- No change to `scripts/test`, to CI or to any test.
- `docs/setup/test-speed.md`:
  - The table and the figures in "Where the time goes" go. The section
    keeps what does not go stale with each run: what gates a merge and a
    publish, which jobs wait on which, why local runs are a fair proxy,
    and what paces each suite, in words.
  - It says to run `scripts/test-timings ci` and `scripts/test-timings
    local` before a test-speed session's work, and to read
    `.test-timings/timings.md`, with what it does not show: CI's per-test
    times and local staging's image build (Decisions).
  - "Next" no longer waits for CI's `monitoring` time to be recorded,
    since the script reads it.
  - "Ways to measure", **CI step times**: replaced by a pointer to the
    script. The other items stay.
  - The note that times vary by several seconds and need more than one
    run stays, as guidance on reading a single run.

### Suggested shape

- One Bash file, `scripts/test-timings`, in the form of the other scripts:
  `set -u`, `cd "$(dirname "$0")/.."`, a `usage` heredoc for `--help`,
  and a `case` on the command.
- `ci`: `gh api` for the runs
  (`repos/{owner}/{repo}/actions/workflows/ci.yml/runs?event=push&branch=main&per_page=20`,
  or `event=pull_request&branch=NAME`, or `.../actions/runs/<id>` for
  `--run`), the jobs (`.../actions/runs/<id>/jobs`) and, for a candidate
  run only, the `lint` and `backend-tests` logs
  (`.../actions/jobs/<id>/logs`, `grep -q`). Any `gh` failure exits 3
  before a file is written. `jq` turns the jobs response into the rows of
  criterion 5 and writes `ci.json`.
- `local`: a fixed list of jobs and their steps in arrays; each step run
  with its output to its log file, timed with `$SECONDS` or `date +%s`.
  The slowest lists come from `awk` over the log files (criteria 14 and
  15), sorted with `sort -rn | head -n 10`. The new jobs' results are
  merged into `local.json` with `jq` (`.jobs + $new`, keyed by job).
- Rendering: one `jq -r` program over both JSON files (`--slurpfile`,
  allowing for either missing) that prints `timings.md`.
- Write each JSON file to a temporary file in `.test-timings/` and `mv`
  it into place, so that a run stopped part-way leaves the earlier file.
## Open questions

None.

## Tasks

- [ ] `.gitignore`.
- [ ] `scripts/test-timings`: usage, argument checks, `ci`.
- [ ] `scripts/test-timings`: `local`, its logs and slowest lists.
- [ ] `scripts/test-timings`: rendering `timings.md`.
- [ ] Manual checks:
  - `ci`, then `ci --run <id>` for the newest run on `main` (a
    documents-only one at the time of writing), then `ci --branch` for a
    merged test-speed branch: compare each table's figures with the jobs
    and steps `gh run view <id>` shows, and the runs passed over with
    their reasons.
  - `ci --branch x --run 1` and `local nosuchjob` exit 2.
  - `local`, then `local backend-tests`: the other jobs keep their
    earlier figures and commit, and the slowest lists match the top of
    the log files.
  - Read `timings.md` against criterion 17.
- [ ] `docs/setup/test-speed.md`, as "Binding" says.

## Notes
