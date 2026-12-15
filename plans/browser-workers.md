# Browser tests on two workers

## Goal

Run the two files of browser tests in `web/e2e/` at the same time instead
of one after the other, so that CI's `staging` job, the longest of the
run, takes about a minute less. The whole-game test
(`wholeGame.spec.ts`, about 78 s) and the network-fault tests
(`networkFaults.spec.ts`, about 66 s) are each about half of the browser
part, and neither uses anything of the other's.

This is the last of three units on the time CI's end-to-end run takes. The
other two, the deploy script's own wait and the faster image builds, have
merged. So has the fault tests' silent-network follow-up (#140), which this
unit waited for.

## Acceptance criteria

Each is shown by a run or a check. No new test is written: the subject is
how the existing ones run.

1. `scripts/test e2e --browser -v`, with no further arguments, reports
   `Running 4 tests using 2 workers`, and all four pass.
2. The three fault tests still run one after another, in the order of their
   file, on one worker. Shown by the configuration, where `fullyParallel`
   stays unset (Playwright then gives a whole file to one worker), and by
   their order in the output of the runs below.
3. Five consecutive runs of `scripts/test e2e --browser -v`, pinned to four
   cores as CI has ("Measuring", below), all pass. In each, the total on
   Playwright's last line, which it prints in minutes, is `1.8m` or less. It
   was 2.4 to 2.5 with one worker, and 1.3 to 1.6 in ten trial runs with two.
4. One full pinned run of `scripts/test e2e -v`, both parts, passes. It
   shows that the sign-ins of the staging check and of both browser files
   together stay within the sign-in limit.
5. The whole-game test lets the guest move their game stream up to 20
   times, and still fails with "both game streams stayed on backend …" if
   the two people's streams never part. Shown by a trial that is not kept:
   with the loop's condition `guestBackend === hostBackend` replaced by
   `true`, `scripts/test e2e --browser -v -- wholeGame.spec.ts` fails with
   that message, and before the test's six-minute limit.
6. The pull request's own CI run passes, and the time of its
   `scripts/test e2e` step is reported beside the earlier figures
   ("CI's figures", below). This is reported, not a limit: the step varies
   by 50 s between runs of the same code.

## Decisions

**Two workers, set in the Playwright configuration, everywhere.** CI and
local runs use the same setting, so a fault of running the files together
can be met locally. `--workers=1` after `--` still gives a serial run for
telling such a fault from others.
- Rejected: two workers on CI alone, which would hide those faults locally.
- Rejected: more than two. Playwright gives each file to one worker and
  there are two files, so a third worker would have nothing to do.
- Rejected: `fullyParallel`, or splitting the fault file. The fault tests
  share one forwarder, two people and a page clock. Giving each test its own
  would sign in too many people at once (the sign-in limit, below). The gain
  would be nothing: the whole-game test alone is already the longest.

**`MOVES` goes from 8 to 20.** The whole-game test needs the two people's
game streams on different backends, and moves the guest's until they are.
Swarm places each new connection on the next backend in turn. Alone, the
test gets the other backend within a move or two. With the other file
opening connections in between, a landing is closer to a coin toss. The
trial runs needed 0 to 2 moves. If every landing were a fair toss, 8 moves
would fail about one run in 500 for no fault, and 20 about one in two
million. A run that needs few moves takes no longer. If balancing is really
broken the test fails some tens of seconds later than now, well inside its
six-minute limit.
- Rejected: leaving 8. The cost of a false failure is a blocked merge on
  every stream of work, and the cost of the headroom is nothing.
- Rejected: choosing the backend for the test. Nothing in the site offers
  that, and the test is there to use the site as deployed.

**Trust on CI comes from the runs that follow the merge, not from extra
runs before it.** Before the merge: the five pinned local runs, the full
run, and the pull request's own CI run. After it: the first ten full CI
runs, on any branch, are looked at by whoever next works on this track.
If a browser test fails in any of them and the cause is not shown to be
something else, the setting goes back to `workers: 1` while the cause is
found. `retries` stays 0, so that no failure is hidden.
- Rejected: re-running the `staging` job several times before the merge.
  Each takes about five minutes with the automatic merge held by hand, and
  three or four runs would show only a fault that strikes often, which the
  ten trial runs already make unlikely. Going back is a change of one line.

**The sign-in limit is left alone, and its margin written down.** The server
allows each network address 10 requests to the sign-in endpoints at once and
one more every 6 s (`DefaultLimits` in `internal/api/api.go`), counted in each
backend's memory. A sign-in makes two. Both files sign in two people as they
start, so running together they make 8 requests within seconds, and one
backend may take them all (seen in the log of a serial run). The staging
check's one sign-in adds 2 and comes before its deploys, long enough before
to be regained. So the suite fits, with room for one more person and no more. A
third file on two workers is no trouble: it waits for one of the first two to
end, over a minute later, when the allowance is back. A third file on a third
worker could be refused with 429; the answer then is to sign in fewer times,
by saving signed-in sessions and using them again, not to raise the limit.
- Rejected: raising the limit, or a setting for tests. It is a protection of
  the site, and the tests fit within it.

None of these is for `docs/adr/`: each is cheap to change.

## Affected

### Binding

- `web/e2e/playwright.config.ts`: `workers: 2`. `fullyParallel` stays unset
  and `retries` stays 0.
- `web/e2e/wholeGame.spec.ts`: `MOVES` is 20. Nothing else in the file
  changes.
- No change to what any test checks, to its time limits, to
  `networkFaults.spec.ts`, to `scripts/test`, to
  `.github/workflows/ci.yml`, or to any code outside `web/e2e/`.
- The documents say what "Documents" under "Suggested shape" lists.

### Suggested shape

`web/e2e/playwright.config.ts`, in place of `workers: 1`:

```ts
  // One for each file: a file's own tests run one after another. The files
  // run at once against one site, so they share no person or game. They also
  // share the site's sign-in limit: 10 requests at once from one address, two
  // for each person who signs in (internal/api/api.go). Two files fit at
  // once; a third worker would not.
  workers: 2,
```

`web/e2e/wholeGame.spec.ts`:

```ts
/**
 * How many times the second person may move their game stream. Tests running
 * beside this one open connections too, so where a move lands is close to
 * chance: the number makes it all but impossible to run out by bad luck.
 */
const MOVES = 20;
```

The comment at the loop, "each new connection goes to one in turn", stays
true.

Documents:

- `docs/testing.md`, "End to end", the `--browser` part: the two files run at
  once, each on a worker of its own, and the tests of one file in order; a
  new file must share no person or game with the others, and a third worker
  would not fit the sign-in limit (the figures above); `scripts/test e2e --browser -- --workers=1`
  gives a serial run.
- `docs/setup/test-speed.md`:
  - "Done" gains this unit with its measured times, and the entry on image
    builds gets CI's figures (below) in place of its last sentence, which
    says that they are still to be read;
  - "Next" loses "E2E and CI time";
  - "Open" gains the look at the first ten full CI runs after the merge, with
    what to do if one fails (the decision above); how to list them is the
    "CI step times" entry that "Ways to measure" takes in, below;
  - it takes in the two parts of `test-speed-e2e-findings.md` that outlive
    the unit: "Not to pursue" into "Tried and set aside", and "How to
    measure" into "Ways to measure", each reworded where it speaks of
    "unit 3" as still to come.
- `docs/setup/test-speed-e2e-findings.md` is deleted, with no note of where
  its content went. Its only other mentions are in `test-speed.md` and the
  handover.
- `docs/setup/frontend-stream.md`, "Learned the hard way", the entry that
  begins "Swarm places each new connection on the next backend in turn": its
  second sentence, that one return to the game's page moves the second
  stream to the other backend, holds only when the test runs alone. Say that
  the fault tests' connections, made at the same time, make it close to
  chance. Change nothing else in that file.
- `docs/setup/handover-to-claude-code.md`: the "Test speed" row of the tracks
  table. All three units are done; next is the look at the ten CI runs, then
  the integration tier's test AI player. Keep the row no longer than it is.

### CI's figures

Read on 2026-12-15 from GitHub, for `docs/setup/test-speed.md`:

| Step of the `staging` job | Before the first unit | After the deploy wait | After the image builds too |
|---|---|---|---|
| `playwright install` | 15–39 s | 16–44 s | 14 s at most |
| `scripts/build-images` | 60–89 s | 60–100 s | 42–56 s |
| `scripts/test e2e` | 236–292 s | 213–264 s | 216–251 s |
| The whole job | about 7 min | 332–422 s | 302–338 s |

The second column is 7 runs and the third is 3. The image builds do not touch
`scripts/test e2e`, so its last two figures are one range, 213 to 264 s. The
`checks` job took 190 to 280 s over the first nine of those ten runs. With
about a minute off `scripts/test e2e`, the `staging` job should take about
four to five minutes, close to `checks`.

### Measuring

Local staging is one for the whole machine, and `scripts/test e2e` resets it:
make sure that no other checkout is using it before starting, and run nothing
else heavy beside it. To pin a run to four cores:

1. In the background, for as long as the runs last:

   ```
   docker events --filter type=container --filter event=start \
     --filter label=com.docker.stack.namespace=nommie-local \
     --format '{{.Actor.ID}}' |
     while read -r id; do docker update --cpuset-cpus 0-3 "$id"; done
   ```

2. `taskset -c 0-3 scripts/test e2e --browser -v`, and for criterion 4
   `taskset -c 0-3 scripts/test e2e -v`.
3. After a run, `docker inspect --format '{{.HostConfig.CpusetCpus}}'` on a
   backend's container prints `0-3`.

Stop the background command at the end.

## Open questions

None.

## Tasks

- [ ] Set `workers: 2` in `web/e2e/playwright.config.ts`, with its comment.
- [ ] Set `MOVES` to 20 in `web/e2e/wholeGame.spec.ts`, with its comment. The
      implementation session makes this edit: it is a limit, not a test, so
      the `test-engineer` subagent is not needed.
- [ ] Run `scripts/lint`.
- [ ] Make the five pinned browser runs (criteria 1 to 3) and note each
      run's total and per-test times. If one fails, find the cause before
      running again; do not count past it.
- [ ] Make the full pinned run (criterion 4).
- [ ] Make the trial of criterion 5, then undo its edit and confirm with
      `git diff` that only `MOVES` and its comment differ in the file.
- [ ] Update the documents, and run `scripts/check-doc-paths`.
- [ ] Request the review, then run `scripts/generate --check` and
      `scripts/vuln`.
- [ ] Stop for approval with the changes uncommitted.
- [ ] After approval and `scripts/pr`, report the time of the pull request's
      `scripts/test e2e` step and of its `staging` job (criterion 6). The
      figures go in the report only; the next session on this track adds
      them to `docs/setup/test-speed.md` with the look at the ten runs.

## Notes
