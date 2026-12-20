# The deployed version, recorded at deploy time

## Goal

An operator on the host cannot tell which version runs: `deploy/status`
shows the backend's commit, and nothing on the host maps a commit to the
version tag it was deployed as. Each deploy records the version it deployed
as a label of the backend service, beside `nommie.started-by`, and
`deploy/status` prints it on a line of its own.

`docs/operator-guide.md`, the task-by-task guide to running a public
environment, is brought in line with the new `version:` line: its "See
what runs" says today that `status` shows the commit, not the version.

## Acceptance criteria

The label is `nommie.version`, on the backend service of the main stack
(a label under `deploy:`, like `nommie.started-by`). A *version name* is
a name `deploy/highest-version candidates` accepts: `vYYYY.M.N` or
`vYYYY.M.N-rc.N`. Both `deploy/deploy` and `deploy/deployer` test a name
by passing it alone to that script and comparing what it prints with the
name, so no further copy of the pattern is written (`deploy/check-version`
is not in the deployer's image).

1. `deploy/deploy` reads `DEPLOY_VERSION`. Unset or empty, the label is
   `none`. A version name, or the word `none` or `unknown`, is the label
   as given.
   Anything else is refused with exit 2 before anything changes, naming
   the variable, as `DEPLOY_STARTED_BY` is refused today.
2. The deployer's `deploy` reads the image reference its own container was
   started under from Docker, and passes `DEPLOY_VERSION` to
   `deploy/deploy`:
   - the reference's tag is a version name: that name
     (`…/nommie-deployer:v2027.3.1` gives `v2027.3.1`);
   - the tag is anything else, such as a commit, or the reference has no
     tag: unset, so the label is `none`;
   - Docker cannot say (the inspection fails): `unknown`, and the deploy
     goes on.
   The container is found by bash's `$HOSTNAME`, which Docker sets to the
   container's short ID (the `hostname` program is not relied on).
   `DEPLOY_VERSION` set by the caller of the deployer is not used: the
   deployer's own reading replaces it.
3. A deploy started by the poller records the version it started, by
   criterion 2, with no change to `deploy/poll` (it starts the deployer's
   image by its version name).
4. `deploy/deploy-version <environment> <version>` passes the version as
   `DEPLOY_VERSION` to the clone's `deploy/deploy`.
5. `deploy/status` prints `version: <value>` directly after `running:`:
   - the backend service's `nommie.version` label when the service exists
     and has one;
   - `unknown` when the service exists with no such label (deployed before
     this change), or Docker cannot be read;
   - `-` when no backend service exists (`running: nothing`).
   It asks no registry for this line, and the rest of its output and its
   other rules are unchanged.
6. End to end, in `TestDeployAgainWithNothingChanged`
   (`internal/stagingcheck/deploy_test.go`): the test tags the local
   deployer image `nommie-deployer:<commit>` also as
   `nommie-deployer:v2099.1.1`, starts the deployer under that name for its
   deploy, and removes the extra tag when it ends (`t.Cleanup`, `docker
   image rm` of that tag alone). After the deploy the backend service's
   `nommie.version` label, read with `docker service inspect`, is
   `v2099.1.1`. This shows that the deployer reads its own name under real
   Docker. The test's existing check that no task was replaced then also
   shows that a deploy changing only the label replaces no task.
7. `docs/operator-guide.md`'s "See what runs" names the `version:` line;
   `docs/staging.md` documents the label, `DEPLOY_VERSION` and the new
   line of `status`.

## Decisions

- **Record the version on the host at deploy time, as a service label.**
  ADR, amends record 45. Its Decision gains a bullet: a deploy records the
  version it was started as in the backend service's label
  `nommie.version`, `none` when it was started by commit. Its first
  Decision bullet ("written in no file and no image") stays true and is
  kept. Its last Consequence, which says that which version runs is read
  from git, is rewritten: `deploy/status` reads it from the label; git
  still lists every tag of a commit. Its Alternatives are unchanged. Reason: the host has no git, and the
  label sits with what it describes: a rollback by Swarm restores the
  service's definition before the deploy, labels included, so the label
  goes back with the image. Rejected:
  - *Asking the registry which version tag has the running commit's
    digest.* The registry answers only tag to image, so finding the version
    means asking about version tags one by one, and an untagged commit means
    asking about every one to print "none". It also fails when the registry
    cannot be reached.
  - *Writing the version into the image or a file at release.* An image is
    built once for its commit before any version names it (record 45);
    rebuilding it would deploy an image CI did not test.
  - *The operator typing the version* into an environment variable: it can
    be wrong. The name the deployer was started under is the tag Docker
    pulled it by.
- **The deployer reads its own image reference** with
  `docker container inspect` on its own container, found by `$HOSTNAME`,
  which Docker sets to the container's short ID unless `--hostname` or
  `--network host` is given. Neither the poller nor the operator's guide
  gives either. When the reading fails the deploy still runs: the label
  is informative only, and nothing else reads it.
- **`none` and `unknown` are distinct.** `none`: the deploy was not of a
  version (started by commit, from a checkout, or `scripts/staging up`).
  `unknown`: it was not or could not be recorded.
- **One version per deploy.** Where one commit carries several versions,
  the label is the one the deploy was started as.
- **The same commit deployed again under another version name replaces
  no backend task.** A label under `deploy:` belongs to the service, not
  its tasks, as `deploy/stack.yaml` already says of `nommie.started-by`.
  Criterion 6 observes it.
- **ADR 36's consequence is amended here.** ADR, amends record 36: its
  consequence "a failed update pauses with the old backends serving" is
  rewritten to say that every service of the main stack rolls back a
  failed update (record 64). This is the first plan to touch deployment
  since record 64 merged, and a merged record changes only by a decision
  in an approved plan.

## Affected

### Binding

- `deploy/stack.yaml`: the backend's `deploy.labels` gains
  `nommie.version: ${DEPLOY_VERSION:-none}`; its header comment lists
  `DEPLOY_VERSION` among the variables read.
- `deploy/deploy`: validates and exports `DEPLOY_VERSION` (criterion 1);
  its header documents it beside `DEPLOY_STARTED_BY`.
- `deploy/deployer`: sets `DEPLOY_VERSION` for `deploy` (criterion 2); its
  header says so, and the comment in the `deploy)` case that says "The
  name the container was started under plays no part" is rewritten: the
  name plays no part in what is deployed, which is the tag in
  `built-from`, and gives only the version recorded.
- `deploy/deploy-version`: passes the version (criterion 4).
- `deploy/status`: the `version:` line (criterion 5); header updated.
- `deploy/poll`: unchanged.
- `scripts/check-environments` must still pass: the label is in the shared
  `stack.yaml`, so both environments render it.
- Tests: `internal/deployscripts/status_test.go` (every expected output
  gains the line), `deployer_test.go` (criterion 2),
  `deploysteps_test.go` beside the `DEPLOY_STARTED_BY` refusals
  (criterion 1, and the label each value gives), `publicversion_test.go`
  beside `TestDeployVersionPublicPullsAndDeploys`, whose stub stands in
  for the clone's `deploy/deploy` (criterion 4; `deployversion_test.go`
  only covers refusals before the clone), and
  `internal/stagingcheck/deploy_test.go` (criterion 6). The stagingcheck
  helper `deployerArgs` (`deployerhelpers_test.go`) takes the image as
  `deployerImage(t)`; the test needs a way to give another name, such as a
  variant taking the image.
- Documents: `docs/staging.md` ("The hold", which already describes the
  label `nommie.started-by`, gains a paragraph on `nommie.version` and
  `DEPLOY_VERSION`; the commands table's `status` row; "Deploying": "written nowhere else" is
  qualified by the label), `docs/operator-guide.md` (criterion 7),
  `docs/adr/0045-…` and `docs/adr/0036-…` amended.
- Must not change: the hold, the lock, the order of a deploy, the poller's
  choice of what to deploy (it compares commits), and `GET /api/version`,
  which still answers the commit.

### Suggested shape

- In `deploy/deployer`, before `exec ./deploy`:

  ```
  if ref=$(docker container inspect --format '{{.Config.Image}}' "$HOSTNAME" 2>/dev/null); then
    ref_tag=${ref##*/}; ref_tag=${ref_tag%%@*}
    [[ $ref_tag == *:* ]] && ref_tag=${ref_tag##*:} || ref_tag=
    DEPLOY_VERSION=
    if [ -n "$ref_tag" ] && [ "$(./highest-version candidates <<<"$ref_tag")" = "$ref_tag" ]; then
      DEPLOY_VERSION=$ref_tag
    fi
  else
    DEPLOY_VERSION=unknown
  fi
  export DEPLOY_VERSION
  ```

  `deploy/highest-version`'s header gains a sentence saying that
  `deploy/deploy` and `deploy/deployer` test a version name with it.
- In `deploy/deploy`, the check beside the `DEPLOY_STARTED_BY` case
  (around line 105), and `DEPLOY_VERSION` added to the `export` at line
  174.
- In `deploy/status`, a `version_label` function in
  `deploy/environment-state` beside `started_by`, reading
  `{{index .Spec.Labels "nommie.version"}}`.
- The fake Docker (`internal/deployscripts/fakedocker_test.go`) answers
  `container inspect` today with a fixed format for
  `deploy_container_state`, taking the name as `$3`. It gains a branch:
  when the arguments hold `{{.Config.Image}}`, it prints
  `DOCKER_SELF_IMAGE` and exits 0, or, when that variable is unset, fails
  with exit 1 as Docker does for an unknown container. Existing deployer
  tests therefore see `unknown` unless they set it. Tests run the deployer
  with `HOSTNAME` set to any value.
- The fake Docker's `service inspect` (same file, around lines 170-202)
  matches only the format reading `nommie.started-by` and fails on any
  other. It gains the format `{{index .Spec.Labels "nommie.version"}}`,
  answered from the service's labels file (`$state/services/<name>.labels`)
  with the value after `nommie.version=`, or an empty line when the
  service has no such label. Both fake-Docker branches are the lead
  session's to write. That helper is the lead session's to
  write; the tests themselves are the test engineer's
  (`docs/testing.md`).

## Open questions

None.

## Tasks

- [ ] `deploy/stack.yaml` label and header
- [ ] `deploy/deploy`: validate and export `DEPLOY_VERSION`
- [ ] `deploy/deployer`: read its own reference, set `DEPLOY_VERSION`
- [ ] `deploy/deploy-version`: pass the version
- [ ] `deploy/environment-state` and `deploy/status`: the `version:` line
- [ ] Fake Docker: the deployer's self-inspection and the `nommie.version`
      label of a service
- [ ] Tests from the criteria (test engineer), existing status tests
      updated; faults planted
- [ ] `internal/stagingcheck/deploy_test.go`: criterion 6
- [ ] `docs/staging.md`, `docs/operator-guide.md`
- [ ] Amend ADRs 45 and 36; remove the open point from
      `docs/setup/deployment-stream.md`
- [ ] `scripts/test` (deploy scripts, lint), `scripts/test e2e`,
      `scripts/generate --check`, `scripts/vuln`
- [ ] Code review

## Notes
