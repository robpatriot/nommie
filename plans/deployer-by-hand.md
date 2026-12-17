# The deployer, started by hand

Step 10 of the build order, unit 1 of 3 (`docs/setup/deployment-stream.md`).

## Goal

A version can be deployed to a public environment by one command on its
host, which needs nothing there but Docker:

```
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:v2026.12.7 deploy staging
```

The container holds the deploy scripts and stack files of that version's
commit, runs them once and exits. For that to work, the deploy script stops
assuming that it runs on the host, the environment's values move from a file
in a checkout into the swarm, and the lock moves from a file into the swarm.
Every deploy also records whether a person started it (the hold), and a
command, `resume`, lifts the hold. Nothing acts on the hold yet.

Not in this unit: polling, a call from GitHub, recording that a version
failed, reporting a failure to a person, refusing candidates on production,
and pruning images.

## Acceptance criteria

"The deployer" is the image `nommie-deployer`. `<env>` is an environment's
name and its stack is `nommie-<env>`. "Refused" means a non-zero exit that
changed nothing. An environment named `check` is used where a test needs a
public one; it has no real site.

### The image

1. `scripts/build-images` builds `nommie-deployer:<tag>` with the same tag
   as the backend, and with `--public`
   `ghcr.io/robpatriot/nommie-deployer:<tag>`. It carries the label
   `org.opencontainers.image.source`, as the others do.
2. The image holds no file whose name ends in `.env` and no `dev-secrets`
   folder, even when the checkout it was built from has `deploy/staging.env`
   in it.
3. Started with no command, or an unknown one, it prints its usage to
   standard error and exits 2. `--help` prints it and exits 0. The usage
   lists `deploy`, `resume`, `unlock` and `values`, each with its arguments,
   and the flag `--images-on-host`. An unknown flag exits 2.

### Deploying

4. `docker run --rm -v /var/run/docker.sock:/var/run/docker.sock -e
   BACKEND_REPLICAS=2 nommie-deployer:<tag> deploy local`, with local staging
   running, deploys `<tag>` and exits 0: the migration and the publish step
   each run again, two backends run `<tag>`, and a session made before the
   deploy still works.
5. `deploy/deploy local`, run on the machine itself, still does the same.
6. The last check asks the published port on the host of the Docker daemon
   the deploy talks to, wherever the script runs. Criterion 4 shows it from
   a container, where `127.0.0.1` is the container's own.
7. For a public environment, `deploy` first brings the images of the
   deployer's own commit to the host with `deploy/pull-images`, under its
   present rules: an answer of absent or denied is refused, and a registry
   that cannot be reached leaves the images on the host to be used.
   For `local`, or when the tag the deployer was built with is not a whole
   commit (a `-dirty-` build), nothing is asked of a registry. That tag is
   the one `scripts/build-images` gave the image, kept inside it, and is the
   tag the deployer deploys. The name the container was started under, such
   as a version, plays no part.
   - `deploy <env> --images-on-host` asks nothing of a registry either,
     whatever the tag, and says in its log that it did not. Every image must
     then be on the host already, or the deploy is refused naming each one
     missing (criterion 10). The flag is refused together with
     `DEPLOY_STARTED_BY=automatic`: only a person may pass over the proof
     that CI passed.
8. `deploy/pull-images <commit>` refuses a commit other than the tag its
   folder was built with (in the deployer) or the commit it is checked out
   at (in a checkout).
9. `deploy/pull-images`, `scripts/publish-images` and
   `scripts/publish-version` handle four images: Caddy, the front end, the
   deployer and the backend, in that order, so that the backend is still
   written last.
10. `deploy/deploy` names the deployer among the missing images when its tag
    is not on the host, for `local` and for a public environment.

### The order of a deploy

11. `deploy/order <running time> <target time>`, each a whole number of
    seconds since 1970, prints `rollback` when the target is lower than the
    running one and `ordinary` when it is equal or higher. It prints
    `unknown` when either argument is empty or not a whole number. Any other
    count of arguments exits 2.
12. Deploying a commit made earlier than the one running publishes the front
    end before it replaces the backends, with no git repository present.
    Deploying one made later does the reverse.
13. The backend's image carries the label `nommie.commit-time`, the
    committer time of its commit in seconds since 1970. A build of
    uncommitted work carries its base commit's.

### The values

14. `deploy/values <env> set` reads a file of values on standard input and
    stores it in the swarm; `deploy/values <env> show` prints back exactly
    what was stored. A second `set` replaces the first.
15. `set` is refused, naming every fault and leaving what was stored as it
    was, when: a variable listed in `deploy/public.env.example` is missing; one
    other than `SITE_ALLOWED_EMAILS` is empty; a variable is not in that
    file; or a line is not blank, a comment beginning `#`, or
    `NAME=value` with no space before the name or around the first `=`.
16. A value is taken literally: what follows the first `=` to the end of the
    line. `$`, quotes, `*` and spaces in it have no special meaning, and
    nothing in the values is ever run. A value holding a quote or a carriage
    return is refused by `set`, since a file written for the shell would
    otherwise change its meaning unnoticed.
17. `show` with nothing stored exits 1 and names the command that stores
    values. Either command for `local` is refused: local staging has none.
18. `deploy/deploy <env>` for a public environment reads only what is
    stored. It is refused, naming the `set` command, when nothing is stored,
    and refused naming the variable when one is missing, or is empty and is
    not `SITE_ALLOWED_EMAILS`, which may be empty as `set` allows. A
    `deploy/<env>.env` file beside the script changes nothing, nor does a
    `SITE_` variable in the caller's environment.

### One deploy at a time

19. While a deploy to `<env>` runs, another deploy to it, however started,
    is refused, says that the environment is busy, since when, and how to
    clear the lock: the message names both `deploy/lock clear <env>` and
    the deployer's `unlock <env>`, wherever it is printed. A deploy to a different environment is not affected.
20. The lock is gone once a deploy has ended: when it succeeded, when a step
    failed, and when it was stopped by SIGINT, SIGTERM or `docker stop`.
21. A refused deploy never removes the lock it was refused by.
22. `deploy/lock clear <env>` (in the deployer, `unlock <env>`) removes a
    lock left by a killed deploy and says what it removed. With no lock it
    says so and exits 0.
23. `scripts/staging down` and `reset`, `deploy/resume` and
    `deploy/values <env> set` are refused in the same way while the lock is
    held.
24. A lock that cannot be taken for another reason, such as no swarm, is
    reported with Docker's own message and not as busy.

### The hold

25. After any deploy the backend service carries the label
    `nommie.started-by`. It is `manual` unless `DEPLOY_STARTED_BY=automatic`
    was set for the deploy. Any other value of `DEPLOY_STARTED_BY` is
    refused.
26. `deploy/resume <env>` (in the deployer, `resume <env>`) sets the label to
    `automatic` and replaces no task of any service. The next deploy that
    says nothing sets it back to `manual`. With no such stack it exits 1.

### What stays as it is

27. `deploy/deploy-version <env> <version>` still deploys a version from a
    checkout, for `local` and public environments, with the same refusals
    about tags. It no longer needs or links a `.env` file. It refuses a
    version whose commit has no `deploy/lock`, saying it is older than the
    deployer.
28. Redeploying an unchanged stack replaces no task of any service.
29. `scripts/check-environments` passes, with `DEPLOY_STARTED_BY` set in
    the caller's environment too.

## Decisions

1. **One deployer image for each commit, holding that commit's `deploy/`
   folder, run once for a deploy. ADR.** The stack files must match the
   images, so they are published together. A host then needs no checkout, no
   git and no access to `github.com`; a deploy depends on the registry alone;
   and no deployer ever replaces itself. Unit 2's polling container will be
   the same image in another mode, which starts the new version's deployer
   as a container of its own.
   - Rejected: one long-lived deployer that checks the version's commit out
     of GitHub. Each deploy would depend on two sources, and the deployer
     would need an upgrade procedure of its own.
   - Accepted: versions up to `v2026.12.6` have no deployer image and
     cannot be deployed by it, nor by `deploy-version` (decision 4).
     Rolling back runs the older commit's scripts, as it does today.
2. **The order of a deploy comes from commit times stamped on the images.**
   The deployer has no git history, and the target's image cannot know of a
   commit made after it. A label on each image gives both sides, with one
   mechanism for every way of deploying. `main` is linear and only GitHub
   commits to it, by squash, so time order is commit order. (The history has
   one pair of equal times, from before that rule.) Equal times give the
   ordinary order. Part of ADR 1.
   - Rejected: keeping git where there is a checkout (two mechanisms); a
     count of commits (CI would need the whole history); asking GitHub.
   - An image published before this unit has no label, so the first deploy
     from one uses the ordinary order and says so.
3. **The last check runs in a throwaway container on the host's network.**
   `deploy/deploy` starts the deployer's image with `--network host`, and it
   asks `127.0.0.1` there. That is the daemon's host for a deploy on the
   machine, from a container or over SSH alike, and it goes through the
   published port. Tried on Docker Desktop 29.10.1: ports published in host
   mode answer there.
   - Rejected: asking Caddy over the stack's network, which does not show
     that the ports answer.
4. **An environment's values are a Docker config, `nommie-<env>_values`.
   ADR, replacing ADR 42.** Every way of deploying reaches the one copy
   through Docker, and a config, unlike a secret, can be read back from
   outside a service. It shows nothing new: the same values are in the
   backend service's settings.
   - Rejected: a file on the host, which each run would have to mount, which
     a deploy from elsewhere would have to fetch, and which needs a place on
     a host that may be an external party's.
   - There is no fallback to `deploy/<env>.env`. A version older than this
     unit reads that file, so `deploy-version` refuses it.
   - The variables and `public.env.example` are unchanged.
5. **The lock is a Docker config, `nommie-<env>_deploy-lock`, taken by
   `deploy/deploy` itself, and it is the only lock. ADR, with the hold.**
   Docker refuses a second config of the same name, so creating it is the
   test and the taking in one. The file locks in `/tmp` go, for local
   staging too, since a deployer container does not see them.
   - Cost: a file lock ends with its process; this one outlives a deploy
     killed outright, and a person clears it. That is why it records when it
     was taken. It never expires by itself: no age shows that a deploy is
     over.
   - `scripts/staging up` takes it only when its build is done and the
     deploy starts, so a second `up` is refused later than before.
6. **The hold is a label on the backend service, `manual` by default.** It
   comes through a variable in `deploy/stack.yaml`, because `docker stack
   deploy` overwrites labels set any other way, and with `manual` as the
   default a way of deploying that says nothing holds. A service's label is
   not part of its tasks, so changing it restarts nothing (tried).
7. **No proxy in front of Docker's socket.** The deployer must create
   services, and whoever can do that can mount the host's disk, so a filter
   by kind of request would limit little. Nothing listens: a person starts
   the container and it exits. The question stays open for unit 3, where
   something does listen.
8. **The deployer runs as root,** the one image of this project that does:
   the socket belongs to root and a group whose number differs between
   hosts, and holding it amounts to root on the host whoever the user is.
9. **"Settled" is judged by the daemon's clock** (`docker info`,
   `SystemTime`), since the tasks' times are the daemon's and the script may
   run on another machine.
10. **A person can deploy images that no registry holds, through the
    deployer, by asking for it.** Images built on another machine and
    loaded onto the host (`docker save` piped to `docker load` over SSH)
    are deployed with `--images-on-host`, by the same script and steps as
    any deploy, with no registry and no GitHub. Without the flag the rule
    stands that an answer of absent refuses a deploy, so that an untested
    commit cannot pass for a published one unnoticed; an automatic deploy
    can never pass the flag.
    - Rejected: skipping the registry whenever the images are on the host,
      which would drop that rule for every deploy.
    - `deploy/deploy` from a checkout stays as the way to build and deploy
      on the host itself, with git and Docker alone.
11. **CI tests the deployer before a merge, at no added deploy.** The staging
    check's `TestDeployAgainWithNothingChanged` deploys through the
    container; its other tests go on running `deploy/deploy` directly.
    - Cost: building the image adds about ten seconds to the `staging` job,
      which is already over its budget of five minutes.
    - Rejected: testing it in `release-test` alone, which runs only after a
      merge.

## Affected

### Binding

New files in `deploy/`:

- `Dockerfile.deployer` and `Dockerfile.deployer.dockerignore`. The ignore
  file excludes everything and lists what is let in.
- `deployer`: the image's entry point. `deploy <env> [--images-on-host]`, `resume <env>`,
  `unlock <env>`, `values <env> show|set`. `ask-site` (below) is also
  reached through it, for `deploy/deploy` alone, and is not in the usage.
- `ask-site <address>`: the loop now in `check_site`, with its limit of 180
  seconds and its messages.
- `lock`, `resume <env>` and `values <env> show|set`, also run directly
  from a checkout. Exit codes: 0 done, 1 refused or failed, 2 usage error.
  - `lock take <env> <what>` takes the lock, records `<what>` (a few words
    on what took it) and prints the lock's id alone on standard output.
  - `lock release <env> <id>` removes the lock only if it is the one with
    that id, and exits 0 either way.
  - `lock clear <env>` removes the lock whoever took it.

Changed:

- `deploy/deploy`, `deploy/deploy-version`, `deploy/order`,
  `deploy/pull-images`, `deploy/stack.yaml`, `deploy/images.hcl`,
  `deploy/Dockerfile.backend`, the comments of `deploy/public.env.example`
  and `deploy/stack.public.yaml`;
- `scripts/build-images`, `scripts/publish-images`,
  `scripts/publish-version`, `scripts/staging`,
  `scripts/check-environments`;
- `.github/workflows/ci.yml`: the images saved for the `publish` job include
  the deployer.

Names that other units will rely on: the configs `nommie-<env>_values` and
`nommie-<env>_deploy-lock`, the label `nommie.started-by` with `manual` and
`automatic`, the variable `DEPLOY_STARTED_BY`, the label
`nommie.commit-time`, and the deployer's commands.

Must not change: the steps of a deploy and what each does, the time limits,
the stacks' names, the secrets, the registry's rule that a tag is written
once, and `.gitignore`'s line for `deploy/*.env`, since values printed to a
file for editing land there.

`deploy/staging.env` is a real file of personal data in the main checkout.
Never open, print or copy it.

### Suggested shape

- **The image:** `FROM docker:29.10.1-cli AS cli`, then `debian:13-slim`
  with `ca-certificates` and `curl`, and `/usr/local/bin/docker` copied from
  `cli`. The scripts were written for bash and the GNU tools, which Debian
  has and Docker's own Alpine image does not. A trial image was 199 MB and
  took eleven seconds to build. The folder goes to `/deploy`, and
  `ARG COMMIT`, which `images.hcl` sets to `IMAGE_TAG` as it does for the
  backend, is written to `/deploy/built-from`: the whole tag, with any
  `-dirty-` ending.
- **What the ignore file lets in:** `deployer`, `deploy`, `ask-site`,
  `lock`, `resume`, `values`, `order`, `pull-images`, `ask-registry`,
  `registry`, `public.env.example`, `Caddyfile`, `Dockerfile.caddy` (its
  hash is Caddy's tag), `dynamic-dns.*`, `stack.yaml`, `stack.*.yaml`,
  `migrate.yaml`, `migrate.*.yaml`, `publish.yaml`.
- **`deployer deploy`:** read the tag from `built-from`; run `pull-images`
  unless criterion 7 says not to; then `exec` `deploy` with `IMAGE_TAG`
  set, so that `deploy` is process 1 and gets the stop signal itself.
- **`pull-images`:** compare with `built-from` when that file exists, with
  `git rev-parse HEAD` otherwise.
- **Commit time:** `scripts/build-images` passes
  `git show -s --format=%ct HEAD` to bake as `COMMIT_TIME`. In
  `Dockerfile.backend` the argument and label go in the last stage, so that
  no build layer depends on them. `deploy/deploy` reads both sides with
  `docker image inspect --format '{{index .Config.Labels
  "nommie.commit-time"}}'`, which prints nothing when the label is missing.
  With no backend service there is nothing to compare: skip `order` and use
  the ordinary order.
- **The lock:** `docker config create` prints an id, which is the lock's
  id; removing by id gives criterion 21. When the creation fails, `docker config inspect` of the name tells
  busy from any other fault. The content is the time taken in UTC and what
  took it. In `deploy/deploy`: take it after the arguments are checked and
  before the values are read; release it in an `EXIT` trap, with `INT` and
  `TERM` traps that exit 130 and 143.
- **Stopping promptly:** bash runs a trap only when its foreground command
  ends, and `docker stop` kills after ten seconds. Everything in the script
  is short but the last check, so run that container in the background and
  `wait` for it, and stop it in the trap.
- **The last check:** `docker run --rm --init --network host --pull never
  ${IMAGE_PREFIX}nommie-deployer:$IMAGE_TAG ask-site "$site"`.
- **Values:** a config's content comes back base64-encoded:
  `docker config inspect NAME --format '{{json .Spec.Data}}' | tr -d '"' |
  base64 -d`. Read it line by line and `export` each name and value; do not
  source it. `set` validates first, takes the lock, removes the old config,
  creates the new one, and puts the old one back if that fails. `show` must
  keep the final newline or its absence, which `$(…)` drops.
- **`resume`:** take the lock, then `docker service update --detach --quiet
  --label-add nommie.started-by=automatic nommie-<env>_backend`.
- **`stack.yaml`:** under the backend's `deploy`, `labels:` with
  `nommie.started-by: ${DEPLOY_STARTED_BY:-manual}`. Labels under `deploy`
  belong to the service; those beside `image` belong to its containers and
  would replace its tasks. `check-environments` unsets the variable before
  it renders.
- **`deploy-version`:** remove the `flock`, the check for the `.env` file and
  the link into the clone. For a public environment run
  `deploy/values <env> show >/dev/null` early, so that a deploy with no
  values stops before it pulls.

### Tests

The `test-engineer` writes the tests from the criteria. These existing tests
assert what this unit changes, so name each file to it:

- `internal/deployscripts`: `order_test.go` (times, no git);
  `deployversion_test.go` and `publicversion_test.go` (the lock file, the
  `.env` file, four images, the stand-in for Docker must answer `config`,
  and the refusal of an old commit now turns on `deploy/lock`);
  `publishscripts_test.go`.
- `internal/stagingcheck`: `deploy_test.go` (decision 11);
  `publicdeploy_test.go` and `publicimages_test.go` (values stored as the
  config `nommie-check_values` and removed afterwards, the deployer's
  image); `release_test.go` (two commits made in one second have equal
  times, so give them different `GIT_COMMITTER_DATE`s; five images already
  built, not four); `releasepublish_test.go` (four images).

`lock`, `values`, `resume` and `deployer` need Docker only through its
command, so most of criteria 3, 7 (the flag included), 8, 14 to 17 and 22 to 24 can be unit
tests in `internal/deployscripts` with a stand-in that keeps configs as
files. Criteria 19 to 21, 25 and 26 need one case each in the staging check
against real Docker. They redeploy as seldom as they can: a refusal needs no
deploy, and the label and `resume` can be checked after a deploy that
another test makes.

## Open questions

None.

## Tasks

- [ ] The deployer's image, its ignore file, `images.hcl` and
      `scripts/build-images`, with the commit time on the backend's image
- [ ] `deploy/lock`, and its use in `deploy/deploy`, `deploy/deploy-version`
      and `scripts/staging`
- [ ] `deploy/values`, and `deploy/deploy` reading from it
- [ ] `deploy/order` by time
- [ ] `deploy/ask-site` in a container on the host's network, and the
      daemon's clock
- [ ] The hold's label and `deploy/resume`
- [ ] `deploy/deployer` and `deploy/pull-images`
- [ ] The publishing scripts and `ci.yml`
- [ ] Tests by the `test-engineer`, then planted faults
      (`docs/testing.md`)
- [ ] `scripts/test backend --unit`, `scripts/lint`, `scripts/test e2e` and
      `scripts/test e2e --release`, which CI otherwise runs only after the
      merge
- [ ] Three ADRs, numbered when written: the deployer's image with the order
      by commit time; the values in the swarm, with ADR 42's status changed
      to superseded; the lock and the hold
- [ ] `docs/staging.md`: the commands; the files and values; the lock; the
      images; the deploy's steps and order; who runs as root; setting up,
      deploying with the deployer, deploying from another machine
      (`DOCKER_HOST=ssh://<host> deploy/deploy-version <env> <version>`),
      clearing a lock, the hold and `resume`, and changing the allowlist;
      deploying images built elsewhere (`scripts/build-images --public`,
      `docker save` of the four images piped to `docker load` on the host,
      then the deployer with `--images-on-host`); and building and
      deploying on the host from a clone
- [ ] `docs/rewrite/decisions.md`: D-44 and D-47 where they speak of a file
      of values, of a check from `127.0.0.1`, of a rollback found by
      ancestry, and of a deployer that itself stays up and deploys: the
      polling container starts the new version's deployer
- [ ] `docs/rewrite/open-items.md`: delete O-43; in O-31 the proxy is
      settled for unit 1 (decision 7) and still asked for unit 3
- [ ] `docs/setup/deployment-stream.md` and the handover's status line: unit
      1 built, its proof on public staging next (below), then unit 2. Remove
      the points this unit settled; keep the one about recording a failed
      version. Add for unit 2 that the polling container is replaced after a
      deploy, as a service Swarm restarts, proposed and not decided
- [ ] `docs/testing.md` and `docs/setup/test-speed.md` where they count
      images or describe the lock
- [ ] The `code-reviewer`, then `scripts/vuln`

After the merge, for whoever runs the site, to be written in
`docs/setup/deployment-stream.md` as the next thing to do:

1. Set the new package `nommie-deployer` public on GitHub, once. Until then
   a deploy is refused as denied.
2. Store the values: `deploy/values staging set < deploy/staging.env`. Keep
   the copy off the machine, then delete the file.
3. Tag the next version, wait for the release workflow, and run the command
   under "Goal" with it.
4. Check `https://<the site's name>/api/version`, then that `resume`
   changes the label and restarts nothing.

## Notes
