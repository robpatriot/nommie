# Fold `deploy/deploy-version` into the release test

## Goal

`deploy/` has two ways to deploy a version: the deployer image
(`nommie-deployer:<version> deploy <environment>`, `deploy/deployer`) and
`deploy/deploy-version`, which does the same from a checkout. The only
thing `deploy-version` does that nothing else does is serve the release
test (`internal/stagingcheck/release_test.go`), which deploys a series of
versions, with a rollback among them, to local staging.

This unit makes the release test deploy each version the way a host
does: through that commit's own deployer image, started under the
version's name. It then removes `deploy/deploy-version` and its unit
tests, so `deploy/` has one way to deploy a version. The release test
must still prove that a deploy keeps games playing.

## Acceptance criteria

1. `deploy/deploy-version` no longer exists. No script, workflow, test or
   document names it, with three exceptions that may keep historical
   mentions: `docs/rewrite/`, `docs/setup/`, and the "Context" sections
   of ADRs 46 and 48, which say what came before the decision. A
   `git grep deploy-version` shows nothing else.
2. `scripts/test e2e --release` passes, and `TestReleaseDeployVersions`
   deploys each of its three versions by running a `docker run` of
   `nommie-deployer` under the version's name (`nommie-deployer:v2030.1.1`
   and so on) with the command `deploy local`. It does not call
   `deploy/deploy` for those three deploys.
3. The release test keeps every check it makes today about the deploys
   themselves:
   - after each deploy, the backend service runs the version's commit and
     every answer of `/api/version` is that commit;
   - the second deploy keeps games playing (`startPlay` and
     `players.finish`), is not reported as a rollback, leaves Caddy's tasks
     alone, ends with two running backends on the second commit, and makes
     a publish task after every new backend task is running;
   - the third deploy (the first commit under a new version) is reported as
     a rollback, leaves Caddy's tasks alone, and its publish task completes
     before the first new backend task is created;
   - for the third deploy nothing is built: the backend image of the first
     commit has the same image ID as after the first deploy, and the build
     reports five images already built and builds none;
   - no deploy leaves the lock of `local` behind.
4. After each of the three deploys, the label `nommie.version` of the
   backend service is the version deployed (`versionOf` in
   `internal/stagingcheck/deployerhelpers_test.go`). This is new: it shows
   the deployer recorded the name it was started under.
5. At the end of the release test, pass or fail, staging runs again the
   tag it ran at the start, with two backends, as today. No image tag the
   test added for a version (`nommie-deployer:v2030.1.*`) is left on the
   host.
6. The unit tests in `internal/deployscripts` (`scripts/test backend
   --unit -- ./internal/deployscripts`) pass with no test of
   `deploy-version` left. Every helper that other tests in the package
   still use is kept.
7. `scripts/generate --check` and `scripts/vuln` pass.

## Decisions

- **The release test deploys through the deployer image, started under
  the version's name.** This is the path a host takes, by hand or through
  the poller, so the test proves the deploy that is actually used. It
  also covers the deployer's recording of the version from its image name.
  Rejected: the test runs the commit's `deploy/deploy` with `IMAGE_TAG` and
  `DEPLOY_VERSION` set, as `deploy-version` did. It is simpler, but it
  proves a path no host takes and skips the deployer's own steps.
- **The test builds each commit with that commit's own
  `scripts/build-images`, in a repository of its own made from the working
  tree.** The order of a deploy (ordinary or rollback) comes from commit
  times, which the build records. So each version needs a real commit with
  its own time, as today. The test checks that the tag `build-images`
  prints is the commit.
- **No git remote, no git tags, no second checkout.** `deploy-version`'s
  checks (the tag on `origin`, a local tag that names another commit, the
  commit on `origin/main`, a clean copy whatever the checkout holds) guard
  a deploy from a checkout. With that path gone, nothing needs them:
  - a version's deployer exists only if CI published images for its
    commit, which it does only for commits on `main`;
  - `scripts/publish-version` adds the version to those images, and a tag
    in the registry is written once.

  The release test gives a version its name with `docker image tag`, the
  way the poller and `TestDeployAgainWithNothingChanged` do. The test's
  checks that the checkout and the temporary folder are left untouched
  tested `deploy-version`'s clone, and go with it.
- **The restore at the end of the test is unchanged**: `deploy/deploy
  local` from the repository root with `IMAGE_TAG` set to the starting tag.
  It restores whatever staging ran, which may be a dirty build, and it is
  not a deploy of a version.
- **Unit tests of `deploy-version` are removed, not moved.** Each
  behaviour they cover that still exists is covered by the deployer's own
  tests in `internal/deployscripts/deployer_test.go`: images brought
  before the deploy, an image absent or denied, the registry unreachable,
  the lock, and the version passed on. The rest (tag refusals, usage, no
  file of values linked into a clone, the old GitHub gate) is about
  `deploy-version` alone.
- **A deploy to another machine from this one is documented through the
  deployer.** `deploy-version` supported `DOCKER_HOST=ssh://<host>`.
  `docs/staging.md` instead says that the deployer's `docker run` with
  `DOCKER_HOST=ssh://<host>` runs on that host's Docker: the socket path
  in `-v` is resolved on the host that runs the container. This cannot be
  proved on this machine, so it is written as how Docker behaves, with no
  claim that it was tested.
- ADR, amends record 48: the deployer is the one way to deploy a version.
  The release test deploys through it. `deploy/deploy-version` is
  removed. The "Context" keeps its history; "Decision" and "Consequences"
  describe what is built now.
- ADR, amends record 45: the decision bullet names the deployer
  (`nommie-deployer:<version> deploy <environment>`) instead of
  `deploy-version`. The consequence about a moved tag says that the
  registry writes a version's tag once, so moving the git tag does not
  change what that version deploys.
- ADR, amends record 46: the deployer (through `deploy/pull-images`) asks
  the registry for a commit's images, not `deploy-version`. As with 48,
  the "Context" keeps its history and only "Decision" and "Consequences"
  change.
- ADR, amends record 49: the consequence about older versions says they
  have no deployer and cannot be deployed, without naming
  `deploy-version`.

## Affected

### Binding

- `deploy/deploy-version`: removed.
- `internal/deployscripts/deployversion_test.go`: removed.
- `internal/deployscripts/publicversion_test.go`: its `TestDeployVersion*`
  tests are removed. The rule for its helpers, and for those in
  `deployversion_test.go`: keep what a remaining test needs, and remove
  the rest. Specifically:
  - `fakeRegistry`, `newFakeRegistry` and their methods stay: the
    deployer, poll, list-tags and publish tests use them.
  - `newPublished`, `published`, `imageNames`, `hash12` (if defined there)
    and the constant `version` stay: `publishscripts_test.go` uses them.
    `deployRepo` (from `deployversion_test.go`) stays too if
    `newPublishedWith` still needs it, minus its
    `installScript(..., "deploy-version")`. `newPublishedWith` no longer
    installs or adds `deploy-version`.
  - Within those, remove each piece of setup that no remaining test
    fails without. Likely candidates are the GitHub stub (`github`,
    `githubMu`, `GITHUB_API_URL`), `publishedOpts.noLock` and
    `publishedOpts.realDeploy`, `fakeDeploy`, `stubDeployOfVersion`,
    `wantRefusal`, `wantEmptyTmp`, `wantNothingDone`, `deploy`, `deployed`
    and `taggedDigest`. Check each one against the remaining tests
    rather than this list. Keep anything `publish-version` reads,
    including the version tag on `origin` and `check-version`.
  - Survivors move to whichever file suits, for example
    `publishscripts_test.go` or a helpers file, so that
    `publicversion_test.go` and `deployversion_test.go` can be deleted
    when nothing is left in them.
- `internal/deployscripts/helpers_test.go`: the comment on `repo.name`
  that names `deploy-version` is reworded for the tests that still use the
  field, or the field is removed if none does.
- `internal/stagingcheck/release_test.go`: `TestReleaseDeployVersions`
  as the acceptance criteria say. It stays the one release test that
  touches staging, run in parallel with the other release tests for the
  reason its comment gives.
- Documents that name `deploy-version` change to match:
  - `docs/staging.md`: the table of commands, the `BACKEND_REPLICAS`
    sentence, the paragraph on clean builds, "Deploying", and the
    paragraph on `DEPLOY_VERSION`;
  - `docs/testing.md`: the `--release` entry;
  - `scripts/test` (its help text for `--release`);
  - `.github/workflows/ci.yml` (the comment on the publish job);
  - ADRs 45, 46, 48 and 49, as the decisions say.
- Must not change: `deploy/deployer`, `deploy/deploy`,
  `scripts/build-images`, and how CI runs the release test.

### Suggested shape

In `TestReleaseDeployVersions`:

- Keep making `work` with `relCopyWorkingTree`, `git init`, `git add -A`
  and the two commits at fixed times (`relGitAt`). Drop `origin.git`, the
  tags, the `checkout` clone with its branch and uncommitted changes,
  `snapshot`, and the `tmp` folder with its check.
- Replace `deployVersion(version, limit)` with a helper that takes the
  commit and the version:
  1. `git -C work checkout -q --detach <commit>`;
  2. run `work/scripts/build-images` with `relRun` (limit as today's
     deploy limits), take its last line as the tag, and fail unless it
     is the commit;
  3. `docker image tag nommie-deployer:<commit> nommie-deployer:<version>`,
     with a `t.Cleanup` that removes that tag;
  4. `runDeployerAs("nommie-deployer:"+version, limit, nil, "deploy",
     "local")` (it already passes `BACKEND_REPLICAS=2` and the socket);
  5. check `versionOf(t) == version`;
  6. return the build's output and the deploy's output separately: the
     "is already built" and "build-images: building" checks read the
     build's output, and the "rollback from" checks read the deploy's.
- Today's per-deploy limits (150 s for the first, 100 s for the others)
  covered build and deploy together. Keep that total split between the
  two steps, or give each step the whole limit. The 8-minute timeout for
  the whole test in `scripts/test` stays.
- `relEnv` still isolates git. `build-images` needs the normal
  environment for Docker; pass `relEnv()` as today's `env` did, without
  `TMPDIR`.
- Renumber or drop the comment labels ("15", "16", "20") left from the
  old criteria as needed. Keep the comments that explain why.

## Open questions

None.

## Tasks

- [ ] Rewrite `TestReleaseDeployVersions` to build and deploy through the
      deployer, per the criteria.
- [ ] Remove `deploy/deploy-version` and
      `internal/deployscripts/deployversion_test.go`.
- [ ] Remove the `deploy-version` tests from
      `internal/deployscripts/publicversion_test.go`, keeping the helpers
      that others use and removing those that no test uses.
- [ ] Update `docs/staging.md`, `docs/testing.md`, `scripts/test`'s help
      and the comment in `.github/workflows/ci.yml`.
- [ ] Amend ADRs 45, 46, 48 and 49.
- [ ] Run `scripts/test backend --unit -- ./internal/deployscripts` and
      `scripts/test e2e --release`.
- [ ] Check `git grep deploy-version` shows only `docs/rewrite/` and
      `docs/setup/`.
- [ ] Update `docs/setup/deployment-stream.md`: remove the "Ideas"
      section, which this unit empties, and rewrite the status paragraph
      to say that the improvements to the deployment process are done
      and that step 13 comes next, waiting on access to the production
      host. In `docs/setup/handover-to-claude-code.md`, set the
      deployment row's status line to match, and drop the item from the
      order of work.

## Notes
