# Staging built once, tested by two jobs at once

## Goal

CI's `staging` job takes about 290 s: setup, an image build of about 45 s,
then the Go deploy check (about 100 s) and the browser tests (about 90 s),
one after the other on one local staging. It is no required check because
of that time, so a failure shows only on `main`.

This unit builds the images once, in a job of their own, and runs the
deploy check and the browser tests in two jobs at once, each on its own
staging started from those same images. A gate job named `staging` passes
only when all three have passed; it becomes a required check. `publish`
pushes the images that both test jobs tested, as it pushes today the
images the single job tested. The budget for the whole becomes about 3.5
minutes, from the start of the run to the gate passing; the first layout
may not reach it, and further speed work follows if it does not.

## Acceptance criteria

1. On a pull request that changes code, CI runs `staging-build`,
   `staging-deploy` and `staging-browser`. The two test jobs start only once
   `staging-build` has passed, and run at the same time as each other.
2. `staging-build` builds the five images that local staging runs
   (backend, frontend, deployer, fake identity provider, Caddy) once, and
   hands them to the test jobs and to `publish` as one artifact.
3. `staging-deploy` runs `scripts/test e2e --deploy` and nothing else of
   the end-to-end suite; `staging-browser` runs `scripts/test e2e --browser`
   and nothing else. Each loads the artifact's images first.
4. Neither test job builds an image. After loading the artifact and before
   its tests, each job runs a check that builds nothing itself: it fails
   the job if the checkout has uncommitted changes or untracked files, or if
   any of the five tags `scripts/build-images` would ask for on that clean
   checkout (`nommie-<image>:$GITHUB_SHA`, and `nommie-caddy:` the first 12
   characters of `deploy/Dockerfile.caddy`'s SHA-256) is not loaded, naming
   the one missing; and it prints the five tags it found. With a clean
   checkout and every tag loaded, `scripts/staging up` finds each image
   already built and builds none.
5. The gate job `staging` runs whatever the others' results, fails when
   any of `staging-build`, `staging-deploy`, `staging-browser` did not
   succeed (failed, cancelled or skipped), names each one that did not, and
   passes when all three succeeded.
6. On a pull request that changes documents alone, the three jobs run and
   skip their steps, as every other job does today, and the gate passes.
7. On a push to `main` that changes code, `publish` waits on `staging`
   (the gate) beside `checks`, `vulnerabilities` and `release-test`, loads
   the artifact `staging-build` uploaded in the same run, and pushes the
   four published images from it. No other job of the run builds those
   images for `staging-deploy`, `staging-browser` or `publish`.
8. When `staging-browser` fails, Playwright's traces are uploaded as the
   artifact `browser-test-results`, as today.
9. Caddy's image cache is saved by `staging-build`; `release-test` and
   `monitoring` restore it as today.
10. `scripts/test-timings ci` reads a run of the new layout: it judges the
    Caddy cache warm from `staging-build`, and lists the rows of the four
    new jobs. `scripts/test-timings local` knows the local jobs
    `staging-deploy` (`scripts/test e2e --deploy`) and `staging-browser`
    (`scripts/test e2e --browser`) in place of `staging`, and runs them
    when no job is named. Its help text says so.
11. Locally, starting from the five images saved, removed and loaded again
    as the artifact would carry them, `scripts/test e2e --deploy` and
    `scripts/test e2e --browser`, each run alone on a freshly started
    staging, pass three times each, and neither builds an image.
12. The ruleset on `main` requires `staging` beside `checks` and
    `vulnerabilities` (see Decisions for when and how).
13. The documents describe the new layout: `docs/testing.md` (the jobs and
    a budget of about 3.5 minutes), `docs/staging.md` ("Publishing"),
    `docs/setup/test-speed.md` ("What gates a run", "What paces each
    suite", and the open point on a required, split `staging` removed),
    ADR 46 amended, and the comments in `.github/workflows/ci.yml` and
    `scripts/test` that name the `staging` job or its fifteen minutes.

## Decisions

- **Build once, test the same images in two jobs; publish those images.**
  Every published image keeps passing both the deploy check and the
  browser tests. Rejected: two test jobs each building its own images,
  with one job's build published. It is about 40 s faster, but the
  browser tests would pass on a build that is never published, and base
  images are pinned by tag, so two builds can differ. Rejected: keeping
  one job, which leaves the critical path at about 290 s. ADR, amends
  record 46.
- **The gate keeps the name `staging`.** The required check and `publish`'s
  `needs` then name one job whose meaning does not change, and the ruleset
  can require `staging` before this unit merges, since today's job already
  reports under that name. A gate is needed because a skipped job counts as
  passed for a required check: without it, a failed build would skip both
  test jobs and pass. Its script is the `checks` job's. Rejected: requiring
  the three jobs by name, which a skipped job would pass.
- **One artifact for every event,** holding all five images, uploaded on
  pull requests too, since the test jobs need it there. Retention: 7 days
  on a push to `main`, so that a failed `publish` can be run again, as
  today; 1 day on a pull request. `publish` loads the fake identity
  provider's image with the rest and does not push it:
  `scripts/publish-images` names the four it pushes. Rejected: a second
  artifact for `publish` alone, a second upload of the same images.
- **Require `staging` before the pull request goes up.** Only `checks` and
  `vulnerabilities` are required today, so `scripts/pr`'s automatic merge
  would merge this unit before its own new jobs finished. Today's `staging`
  job has passed every recent run and already reports under the name, so
  requiring it first holds every pull request to it from then on and
  makes this unit's merge wait on its new gate. The change is to a GitHub
  setting, outside the repository: it is made only with explicit approval
  at the time, after the review approves the diff and before `scripts/pr`.
- **The test jobs check that they build nothing,** rather than trusting
  that `scripts/staging up` finds the loaded images: a checkout made dirty
  by a step would give `scripts/build-images` a `-dirty-` tag and a silent
  rebuild, and the published images would not be the tested ones.
- **No change to `release-test` or `monitoring`** beyond the comments that
  name the job saving Caddy's cache. Both build their own images, as
  today; giving them the artifact is a separate change.
- **No new tool** to lint the workflow; CI's own run is its check.
- **The browser tests run alone on a fresh staging.** `docs/testing.md`
  and the comment in `scripts/test` above the order of the parts say the
  browser test reads the backend tasks the deploy check left. That is an
  order on one shared staging: the deploy check redeploys the backends, so
  the browser tests must not run before or during it. The browser tests
  find their backend by reading the logs of the tasks running
  (`web/e2e/backends.ts`), and a freshly started staging has its two. Both
  texts stay as they are, since they describe `scripts/test e2e` running
  both parts, which keeps its order; criterion 11 proves the part alone.
- **Timeouts:** `staging-build` 10 minutes, `staging-deploy` and
  `staging-browser` 12 each, the gate 5. The deploy check's `go test
  -timeout 8m` in `scripts/test` stays, below its job's twelve minutes,
  which also cover setup and starting staging; the comment above it is
  reworded to say that and no longer to mention building the images.
- **ADR 46 is amended only for the layout:** where it says the `staging`
  job built and tested the images, it says that one job builds them and
  two test them, and `publish` pushes those. Its count of the published
  images is outside this unit.

## Affected

### Binding

- `.github/workflows/ci.yml`: the job `staging` is replaced by
  `staging-build`, `staging-deploy`, `staging-browser` and the gate
  `staging`, as the criteria say. `publish`'s `needs` keeps `staging`.
  The artifact `images` is uploaded by `staging-build` on every event,
  before any test. No other job changes, but for comments.
- `scripts/test-timings`: the job names, as criterion 10 says. Nothing
  else in its output changes.
- `docs/testing.md`, `docs/staging.md`, `docs/setup/test-speed.md`,
  `docs/adr/0046-…md` (amended under its own rules in
  `docs/adr/README.md`), comments in `scripts/test`.
- Unchanged: `scripts/build-images`, `scripts/publish-images`,
  `scripts/staging`, `scripts/test`'s behaviour, the tests themselves.
- The ruleset on `main`: `staging` added to the required checks, at the
  moment the Decisions give.

### Suggested shape

- `staging-build`: today's checkout (`fetch-depth: 2`), `scope`, Go setup
  if `scripts/build-images` needs it (it reads `go.mod` with `awk`, so it
  may not), swarm init not needed, the Caddy cache restore and load, then
  `scripts/build-images`, then
  `docker save --output ~/images.tar` of the five tags (the four of today
  plus `nommie-fakeidp:$GITHUB_SHA`), then the upload, with
  `retention-days: ${{ github.event_name == 'push' && 7 || 1 }}`, and the
  Caddy cache save as today. Output `docs_only` for the jobs after it.
- `staging-deploy` and `staging-browser`: `needs: staging-build`, steps
  guarded by `needs.staging-build.outputs.docs_only != 'true'`; checkout,
  Go setup (both run `scripts/test`, which starts staging), swarm init,
  download the artifact, `docker load`, the build check, then the test.
  pnpm, Node, the front-end install and Chromium only in
  `staging-browser`, unless `scripts/staging up` needs pnpm.
- The build check, for example:
  ```
  test -z "$(git status --porcelain --untracked-files=normal)"
  caddy=$(sha256sum deploy/Dockerfile.caddy | cut -c1-12)
  for image in nommie-backend:$GITHUB_SHA nommie-frontend:$GITHUB_SHA \
      nommie-deployer:$GITHUB_SHA nommie-fakeidp:$GITHUB_SHA nommie-caddy:$caddy; do
    docker image inspect "$image" >/dev/null || { echo "not loaded: $image" >&2; exit 1; }
    echo "loaded: $image"
  done
  ```
- Gate `staging`: `needs: [staging-build, staging-deploy, staging-browser]`,
  `if: always()`, the `checks` job's `jq` step.
- Local proof for criterion 11: `scripts/build-images` on a clean
  checkout, `docker save` the five, `docker rmi` them, `docker load`, run
  the build check, then each part. Note that local staging is one for the
  whole machine; ask before using it.
- Ruleset: `gh api repos/{owner}/{repo}/rulesets` to find the ruleset on
  `main`, then a `PUT` of it with `staging` added to its required status
  checks, changing nothing else; read it back.

## Open questions

- None known.

## Tasks

- [ ] Split the job in `.github/workflows/ci.yml`: `staging-build`,
      `staging-deploy`, `staging-browser`, gate `staging`; `publish`'s
      artifact; comments.
- [ ] Update `scripts/test-timings` (jobs, warm-cache check, help).
- [ ] Reword the comment in `scripts/test` on the job's minutes (see
      Decisions, "Timeouts").
- [ ] Local proof of criterion 11.
- [ ] `scripts/test-timings local staging-deploy staging-browser`, and
      report the times.
- [ ] Amend ADR 46; update `docs/testing.md`, `docs/staging.md`,
      `docs/setup/test-speed.md`.
- [ ] `code-reviewer`; fix what it finds.
- [ ] `scripts/generate --check`, `scripts/vuln`.
- [ ] Stop for review.
- [ ] After approval, with explicit approval for it: require `staging` in
      the ruleset on `main`; read it back.
- [ ] `scripts/pr`; watch the checks; report the new jobs' times
      (`scripts/test-timings ci --branch test-speed-staging-split`) and the
      merge.
- [ ] After the merge, confirm on the run on `main` that `publish`
      passed with the artifact from `staging-build`.

## Notes
