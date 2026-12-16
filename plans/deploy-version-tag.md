# Deploying a version by its tag

## Goal

One command deploys a named version to an environment:

```
deploy/deploy-version staging v2026.12.1
```

A version is the name of a git tag and is written nowhere else. The command
builds the tagged commit, whatever state the checkout it is run from is in,
and deploys it. The server knows the commit it was built from and tells
anyone who asks, so a deploy can be confirmed from outside. Deploying a
commit older than the one running, a rollback, publishes the front end
before it replaces the backends, so that no page is ever newer than the
backend that answers it.

This is the first of the two units of step 9 in
`docs/setup/deployment-stream.md`. The second, removing a replaced build's
files and showing an environment's logs, is not part of it.

## Acceptance criteria

Where each is shown:

- **Server tests:** `cmd/server`, unit.
- **Script tests:** run by `scripts/test backend --unit`, against real
  temporary git repositories, with no Docker, no stand-in for it and no
  network.
- **Staging check:** `scripts/test e2e --deploy`, on every pull request. It
  gains no deploy.
- **Release test:** `scripts/test e2e --release`, new: real deploys, in CI
  only on a push to `main`.

The server's commit:

1. `GET /api/version` answers 200 with `Content-Type: application/json`,
   `Cache-Control: no-store` and the body `{"commit":"<commit>"}`, with no
   session and when the database does not answer. (Server test.)
2. `POST /api/version` does not answer 200. (Server test.)
3. A server built without a commit, as `go run` builds it, answers
   `{"commit":"development"}`. (Server test.)
4. On local staging, `GET https://localhost:8443/api/version` answers the tag
   of the image the backend service runs, with no session. (Staging check.)

The order of a deploy, `deploy/order <running tag> <target tag>`, which exits
0 and prints one word. (Script tests.)

5. `rollback` when both are full commits, they differ, and the target is an
   ancestor of the running one.
6. `ordinary` when the target is a descendant of the running commit, is on
   another line of history, or is the running commit; and when either tag is
   empty or is not a full commit, such as a `-dirty-` tag.
7. `unknown` when both are full commits that differ and git cannot compare
   them: the repository lacks one, or the folder is in no repository.

What `deploy/deploy-version` refuses, before any image is built or service
changed, with a message on standard error that names the fault. (Script
tests, with an environment named `check` that has a made-up file of values.)

8. Exit 2: a number of arguments other than two, flags apart; an environment
   other than `local` with no file of values in the checkout's `deploy/`; a
   version not of the form `vYYYY.M.N` or `vYYYY.M.N-rc.N`, which is a
   four-digit year, a month from 1 to 12 and counts from 1, none with a
   leading zero. `v2027.3.1` and `v2027.12.10-rc.2` pass this check;
   `2027.3.1`, `v2027.03.1`, `v2027.13.1`, `v2027.3.0`, `v2027.3`,
   `v2027.3.1-rc`, `v2027.3.1-beta.1` and `main` do not.
9. Exit 1: a version with no tag on `origin`, even when a local tag has that
   name; a version whose local tag names another commit than `origin`'s; a
   tag whose commit is not on `origin/main`; and any version while another
   process holds `/tmp/nommie-<environment>.lock`.

The release gate, `deploy/ci-verdict`, which reads on standard input GitHub's
answer listing the jobs of a commit's CI run. (Script tests, from made-up
answers.)

10. It exits 0 only when the answer lists at least one job, lists `staging`
    and `release-test`, and every job listed completed with the conclusion
    `success`.
11. It exits 1 otherwise and says why: CI is still running, when any job has
    not completed and none has failed; the names of the jobs that failed or
    were cancelled; or, when `release-test` was skipped and nothing failed,
    that the commit changed documents alone and the commit that changed code
    is the one to tag.
12. `deploy/deploy-version` applies the gate to every environment but
    `local`. It refuses a commit with no CI run for its push to `main`. When
    GitHub's API cannot be reached, or answers with anything but 200, it
    refuses and names the flag `--ci-unreachable`. With that flag it goes on
    in that case alone, saying so: an answer that was received is always
    obeyed. Every refusal of the gate exits 1, and so does an `origin` that
    is not a GitHub address. (Script tests, with the API's address pointed at a test server.)

Real deploys, all in the release test, from a temporary repository:

13. `deploy/deploy-version local <version>` deploys the first of two commits,
    the second, then the first again under a new version, each exiting 0. After each the backend
    service runs the image tagged with that commit and `/api/version`
    answers it.
14. The first two keep the ordinary order: the publish task is created after
    the new backend tasks are running. The third is a rollback: the publish
    task has completed before the first new backend task is created, and the
    output says it is a rollback. What the first says of its order is not
    checked: it depends on whether the working tree was clean.
15. The third builds no image: `nommie-backend:<commit>` has the same image
    id as after the first.
16. They run from a checkout that is on another commit, holds an uncommitted
    change to a tracked file and holds an untracked file. Afterwards its
    `HEAD`, branch, `git status --porcelain` and `git worktree list` are what
    they were, and no temporary folder is left.

CI:

17. The `release-test` job runs on a push to `main` that changes code. It is
    skipped as a whole on a pull request and on a push of documents alone.
    The `staging` job runs nothing it does not run today but criterion 4.
18. The existing tests of the staging check and of `cmd/server` still pass,
    changed only by the new argument of `newHandler`.

## Decisions

1. **The tag's code is checked out in a temporary clone, removed
   afterwards.** The images, the stack files, `scripts/build-images` and
   `deploy/deploy` itself all come from the tagged commit; only the file of
   values comes from the checkout the command is run from. A deploy therefore
   never disturbs work in progress, and a version's parts always match.
   Rejected: requiring the checkout to be clean and on the tag, which would
   interrupt whatever is being done in it.
2. **The temporary checkout is a shared clone (`git clone --shared`), not a
   git worktree.** A worktree is registered in the repository, so one left by
   a killed deploy would show in `git worktree list`, and only
   `scripts/worktree` may remove worktrees here. A clone is a folder that
   `rm -rf` removes. Sharing the object store makes it quick and gives the
   tag's deploy script the history it needs to recognise a rollback.
3. **The file of values is linked into the clone, not copied,** so that a
   deploy killed half-way leaves no copy of personal emails behind.
4. **The tag must be on `origin`, and its commit on `origin/main`.** Every
   change on `main` has passed its checks. The tag is fetched from `origin`
   by name; git refuses to replace a local tag that names another commit,
   which is the wanted failure. Rejected: accepting a local tag, which would
   let the same version name different commits on different machines.
   Building an arbitrary commit by hand with `scripts/build-images` and
   `deploy/deploy` stays possible, and is the way when GitHub cannot be
   reached.
5. **The version is the name of a tag and is in no file or image.** "ADR".
   Tags are by date: `v2027.3.1` is the first release of March 2027,
   `v2027.3.1-rc.1` a candidate for it. The server reports its commit and
   never its version: images are to be built when a change merges, before any
   tag names the commit, and never built again. A rollback is a new tag on
   the earlier commit. Rejected: a version in a file, which needs a commit
   for each release and can disagree with the tag; semantic versions, which
   say something about compatibility that nobody reads here.
6. **The commit is stamped with the linker** (`-ldflags "-X main.commit=…"`)
   from a build argument that holds the image's tag, so a build of
   uncommitted work reports `<commit>-dirty-<time>` and never claims a commit
   it is not. Rejected: Go's own version-control stamp, which needs `.git` in
   the build's context.
7. **The endpoint is plain JSON at `GET /api/version`, served beside the
   health checks in `cmd/server`,** not a call of the protobuf API. A script
   and a monitor can read it with `curl`, it needs no user, and Caddy already
   passes `/api/`. It touches neither the database nor a session, so it has
   no rate limit: refusing it would cost as much as answering.
8. **`scripts/build-images` skips an image whose tag is already on the
   machine,** as it does for Caddy's today. An image tagged with a commit was
   built from that commit, so building it again can only produce something
   other than what was running. It also makes a rollback "run the previous
   images", with no need to reach a package registry. A `-dirty-` tag holds
   the time, so it is always built.
9. **`deploy/deploy` recognises a rollback itself,** by asking git whether
   the target is an ancestor of the commit in the running backend service's
   image tag. It reads the service, not the endpoint, so it works when the
   site is down. Rejected: a flag, which a person would forget.
10. **In a rollback the migration still runs first, then the publish step,
    then the backends.** A failed migration then still leaves everything as it
    was. An older migration step changes nothing in a newer schema, because
    the migration library passes over migrations it does not know, and it
    still sets the restricted role's password and rights. Rejected: publishing
    before the migration, which would change the page before the one step most
    likely to fail.
11. **When git cannot compare two full commits, the ordinary order is used
    and the script says so.** The harm of a wrong order is a page that is
    newer than its backend for a few seconds. Stopping the deploy would be
    worse.
12. **One deploy at a time for each environment,** by a lock on
    `/tmp/nommie-<environment>.lock`, the file `scripts/staging` already locks
    for local staging. Two deploys at once would mix two versions.

13. **The order is decided by a small script of its own, `deploy/order`,**
    so that it is tested in the ordinary run against real git repositories.
    Rejected: testing `deploy/deploy` against a stand-in for Docker, which
    would have to copy Docker's answers. If `deploy/order` comes to more than
    about twenty lines of code, stop and raise whether to drop the rollback
    order and always use the ordinary one.
14. **Real deploys of versions are tested after the merge, not before it.**
    They are slow, and every pull request would wait for them. A failure
    cannot reach an environment, because of the next decision.
15. **A version is deployed only if every job of its commit's CI run on
    `main` passed.** Work can be merged before the release test has run, so
    the merge is no evidence. Documents-only commits are refused, not traced
    back to the last commit that changed code: their jobs pass having tested
    nothing, and could hide a failure below them. `release-test` is skipped
    as a whole on such a commit, which is how the gate knows one; `staging`
    skips its steps and reports success, so it cannot show it.
16. **The override works only when GitHub does not answer.** A flag that also
    passed over a failure would become a habit. `local` has no gate: its data
    is throwaway, and the release test deploys commits that GitHub has never
    seen.
17. **`staging` becomes a required check, with a budget of about five
    minutes.** A new slow test goes to `release-test` unless agreed
    otherwise.

## Affected

### Binding

- **New: `deploy/deploy-version <environment> <version>`**, executable, with
  the refusals and exit codes of criteria 8, 9 and 12, and the flag
  `--ci-unreachable`. `-h` and
  `--help` print the usage. Progress goes to standard error. `BACKEND_REPLICAS`
  passes through to `deploy/deploy`. It removes its temporary folder however
  it exits, short of being killed outright.
- **`deploy/deploy`**: its arguments, its environment and its ordinary order
  do not change. It gains the rollback order: migrate, publish, main stack.
- **New: `deploy/order` and `deploy/ci-verdict`**, as criteria 5 to 7, 10
  and 11 say.
- **`scripts/test e2e`** gains the part `--release`, which runs only when
  named. The CI job is named `release-test`.
- **`scripts/build-images`**: its arguments and its last line of output do not
  change. It builds only the images whose tag is not on the machine.
- **`GET /api/version`**: the response of criteria 1 to 3. Nothing is added to
  `proto/`.
- **`deploy/Caddyfile`, the stack files and the file of values do not
  change.**
- `scripts/staging` keeps its behaviour. Its lock is now shared with
  `deploy/deploy-version local`, and its own message may stay as it is.

### Suggested shape

- **`cmd/server`**: in `main.go`, `var commit = "development"` with a comment
  that the linker sets it. `newHandler` takes the commit as a parameter and
  registers `"GET /api/version"`, which is more specific than `"/api/"` and so
  wins. The existing tests that call `newHandler` gain the argument. Add the
  commit to the "listening" log line, where `serve` logs it, if that takes no
  further parameter than it is worth; otherwise log it in `run`.
- **`deploy/Dockerfile.backend`**: `ARG COMMIT` declared just before the `RUN`
  that builds, so that earlier layers stay cached, and
  `-ldflags "-X main.commit=${COMMIT}"`. The flag also reaches `cmd/migrate`
  and `cmd/healthcheck`, which have no such variable; the linker ignores that.
  In `deploy/images.hcl`, the `backend` target passes
  `COMMIT = IMAGE_TAG`.
- **`scripts/build-images`**: work out the targets in one loop over
  `backend`, `frontend`, `fakeidp` (tag: the commit) and `caddy` (tag: its
  hash), adding each whose `nommie-<target>:<tag>` `docker image inspect` does
  not find. Run bake only when the list is not empty. The two groups in
  `deploy/images.hcl` then have no use and go. Correct the comments in
  `.github/workflows/ci.yml` that say the staging check's own build finds
  every layer already built: it now finds the images.
- **`deploy/order`**: `git merge-base --is-ancestor TARGET RUNNING` exits 0
  for an ancestor, 1 for none and 128 when it cannot tell; compare only when
  both match `^[0-9a-f]{40}$` and differ.
- **`deploy/deploy`**: before anything changes, read the running tag from
  `docker service inspect "${STACK}_backend"`, which fails on a first deploy
  and then gives an empty tag, and ask `deploy/order`. `set -e` is on, and
  `wait_converged` must not be called in an `if` condition or before `||`
  (the script's comment says why). The tests of the staging check copy
  `deploy/` to a folder in no repository: that is `unknown`. Bring the
  header's list of steps up to date.
- **`deploy/deploy-version`**, in order:
  1. check the arguments, the version's form and, unless the environment is
     `local`, that `<environment>.env` exists beside the script;
  2. take the lock: `exec 9>"/tmp/nommie-$environment.lock"`, then
     `flock --nonblock 9`;
  3. `git fetch --quiet --no-tags origin main "refs/tags/$v:refs/tags/$v"`,
     which fails for a tag `origin` lacks and for a local tag that names
     another commit. Turn each into a message that names the version;
  4. `git rev-parse --verify "refs/tags/$v^{commit}"`, which serves
     annotated and plain tags alike, then
     `git merge-base --is-ancestor "$commit" origin/main`;
  5. unless the environment is `local`, the gate: with `curl`, without a
     credential, ask `/repos/<owner>/<name>/actions/workflows/ci.yml/runs?head_sha=<commit>&event=push&branch=main`
     for the newest run, then `/repos/<owner>/<name>/actions/runs/<id>/jobs?per_page=100`,
     and give the second answer to `deploy/ci-verdict`, which uses `jq`. Take
     owner and name from `git config --get remote.origin.url`, in its https or
     ssh form. That prints the address as written, where `git remote get-url`
     applies `url.<base>.insteadOf`; so a test can give `origin` a GitHub
     address and have git fetch from a local repository. Ask for the CI workflow's run, not
     the commit's checks: Dependabot's own runs attach to commits of `main`
     too. The API's address is `https://api.github.com` unless
     `GITHUB_API_URL` is set, which the tests set;
  6. `mktemp -d`, an `EXIT` trap that removes it, and
     `git clone --quiet --shared --no-checkout <repository> <folder>` followed
     by `git checkout --quiet --detach <commit>` there. Tried: it works from
     the main checkout and from a linked worktree;
  7. `ln -s` the file of values into the clone's `deploy/`. Git ignores it
     there (`/deploy/*.env`), so the clone still counts as clean. Tried;
  8. run the clone's `scripts/build-images` and check that its last line is
     the commit;
  9. run the clone's `deploy/deploy <environment>` with `IMAGE_TAG` set to
     the commit. Do not `exec` it: the trap must run.
- **Script tests**: a package of its own, such as `internal/deployscripts`.
  Copy the scripts into the temporary repository with `os.ReadFile`: Go's
  test cache notices a change only to files the test itself opens, so a
  script that is merely run would replay an old pass.
- **The release test**: in `internal/stagingcheck`, behind a second build tag
  beside `staging`, so that `--deploy` does not run it. The temporary
  repository holds the working tree's files
  (`git ls-files --cached --others --exclude-standard`, less files deleted
  from disk) on a branch `main`, with a bare `origin` and two commits, the
  second changing nothing. At the end, pass or fail, deploy again the tag the
  test found, with two backends, then remove the images the test made.
- **`scripts/test`**: `--release` is a scope of its own, `e2e/release`, with
  its own `go test` call, both build tags and the limit of `e2e/deploy`; it
  starts staging as the other parts do. Arguments after `--` go to that call.
  Naming it with another part is a usage error, exit 2, since naming two
  parts today runs `--deploy` and `--browser`.
- **CI**: `release-test` has `staging`'s setup less Node and the browser. A
  small job that runs `scripts/ci-docs-only` gives it the output its
  job-level `if` reads, with `github.event_name == 'push'`, so that it runs
  beside `staging`, not after it. A job that is skipped on pull requests
  must never be made a required check.

Measured on the development machine: a deploy with new images takes 15 to
16 s and one with nothing changed 5 s.

## Open questions

None.

## Tasks

- [ ] The commit in the server (criteria 1 to 4), with the tests of
      `cmd/server`, which the implementation session writes
- [ ] `deploy/order`, and the rollback order in `deploy/deploy` (5 to 7)
- [ ] `scripts/build-images` skips images already on the machine (15)
- [ ] `deploy/ci-verdict` and `deploy/deploy-version` (8 to 12)
- [ ] `scripts/test e2e --release` and the CI job `release-test` (13 to 17)
- [ ] The script tests, the staging check's one test and the release test, by
      the `test-engineer` subagent from the criteria, then faults planted to
      confirm that they catch them
- [ ] `docs/testing.md`: the script tests, the `--release` part, and the
      budget of decision 17. `docs/setup/test-speed.md`: the same budget
- [ ] `docs/staging.md`: the command in the table; the rollback order under "A
      deploy"; images skipped under "The images"; "Deploying" under "Public
      staging" rewritten to making a tag
      (`git tag <version> <commit>`, `git push origin <version>`), running
      `deploy/deploy-version staging <version>` and reading `/api/version`;
      the release gate and its flag; how to roll back, one deploy back only, and that the database is not
      rolled back; deploying by hand without GitHub
- [ ] `docs/api.md`: `GET /api/version`, and that it is no call of the
      protobuf API
- [ ] `docs/adr/`: a record of decision 5, as `docs/adr/README.md` says
- [ ] `docs/rewrite/decisions.md`, D-47: correct anything this unit
      contradicts
- [ ] `docs/setup/deployment-stream.md` and the status line in
      `docs/setup/handover-to-claude-code.md`: unit 1 built, unit 2 next; that
      the first tag must name a commit that holds this unit, because an older
      one brings a deploy script that does not know the rollback order; and
      that the command is proved on public staging after the merge, by
      deploying a first tag, then a second, then rolling back
- [ ] `scripts/test backend --unit`, `scripts/lint`, `scripts/generate
      --check`, `scripts/vuln`, `scripts/test e2e` and
      `scripts/test e2e --release`; report the time of the last
- [ ] The `code-reviewer` subagent, and its findings fixed
- [ ] Ask the repository's owner to add `staging` to the required checks in
      GitHub's ruleset. Once it is, correct `docs/development.md`, the
      comment in `.github/workflows/ci.yml` that names the required checks,
      and "A point to raise" in `docs/setup/deployment-stream.md`
- [ ] After the merge, ask before making the first tag or deploying to public
      staging: both are visible outside the machine

## Notes
