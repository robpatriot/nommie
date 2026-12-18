# Polling: a version tagged for release deploys itself

Step 10, unit 2 (`docs/setup/deployment-stream.md`). Read first: D-47
("Stage two: automatic deployment") in `docs/rewrite/decisions.md`, O-44 in
`docs/rewrite/open-items.md`, ADRs 36, 48, 49 and 50 in `docs/adr/`, and
"The lock", "The files" and "Deploying" in `docs/staging.md`.

## Goal

A poller, a long-running container of the deployer's image, looks at the
registry on a schedule. When the highest version its environment accepts is
not the commit running, no hold is on and that version was never started
automatically before, it starts that version's deployer as a container of
its own, which deploys exactly as one started by hand does. A version
tagged for release then reaches public staging with no command run on the
machine.

The unit also settles O-44: nothing sends a message when an automatic
deploy fails or holds; a command, `status`, and the poller's log show what
happened.

Nothing of unit 3 (the call from GitHub) is built.

## Acceptance criteria

"The stand-in" is the stand-in for `docker` of `internal/deployscripts`
(`fakedocker_test.go`), and "the fake registry" the loopback server those
tests use. Unless a criterion says otherwise it is shown by a script test
in `internal/deployscripts`, run with
`scripts/test backend --unit -- ./internal/deployscripts`. `staging` is the
environment's name in the examples. `<prefix>` is what `deploy/registry`
holds followed by `/`, as `deploy/deploy` sets `IMAGE_PREFIX`.

### The order of versions: `deploy/highest-version`

1. Given names on standard input, one a line, `deploy/highest-version
   candidates` prints the highest that has the form of a version
   (`deploy/check-version`) and exits 0. Names of any other form, such as
   commits, `latest` or `v2027.3`, are passed over.
2. Versions are ordered by year, then month, then count, each as a number
   (`v2027.10.1` is above `v2027.9.3`; `v2027.3.10` above `v2027.3.9`). A
   full version is above every candidate for it, and candidates of one
   version are ordered by their number (`v2027.3.1-rc.10` above
   `v2027.3.1-rc.9`; `v2027.3.1` above both; `v2027.3.2-rc.1` above
   `v2027.3.1`).
3. `deploy/highest-version releases` passes over every candidate: of
   `v2027.3.1` and `v2027.3.2-rc.1` it prints `v2027.3.1`.
4. With no version among the names it prints nothing and exits 0. The order
   of the input never changes the answer. Any other argument, or none, is a
   usage error, exit 2. It counts a name as a version exactly when
   `deploy/check-version` accepts it.

### The registry's tags: `deploy/list-tags`

5. `deploy/list-tags <registry>/<name>` prints every tag the registry
   lists for the image, one a line, and exits 0. When the registry answers
   in pages (a `Link` header with `rel="next"`), every page is read: with
   the fake registry serving five tags two to a page, all five are printed.
6. When the registry asks for a token (401 naming a Bearer realm), one is
   asked for as `deploy/ask-registry` does, anonymously or with
   `REGISTRY_USER` and `REGISTRY_PASSWORD`, and the list is then printed.
7. A list is whole or absent. When any request fails, a later page
   included, nothing is printed on standard output, the exit is 1, and
   standard error says one word first, by the rule of
   `deploy/ask-registry`: `denied` when the registry answers 401 with no
   Bearer challenge or 403, when the address that gives tokens answers 401
   or 403, or when the registry answers either after the token; `unknown`
   for anything else (no connection, a timeout, another status, a body
   that is not a list of tags).
8. In the release test (`scripts/test e2e --release`), against the real
   registry container on loopback, `deploy/list-tags` prints exactly the
   tags pushed for an image, with a page size below their number.

### One look: `deploy/poll <environment> --once`

`--once` looks once and exits 0 whatever it found; without it the script
looks, waits and looks again. Each criterion names what the look does and a
phrase its log line (standard error) holds. "Starts nothing" means that
no container named `nommie-staging-automatic-deploy` is created or started
and the record (criterion 15) is unchanged. Reading a file from an image
in a throwaway container (`docker run --rm`), as criterion 17 needs, is
not a start.

9. With no service `nommie-staging_backend`, it starts nothing and its log
   holds `not deployed`. It asks no registry.
10. With the backend service's label `nommie.started-by` at `manual`, it
    starts nothing and its log holds `held`. It asks no registry.
11. With a container `nommie-staging-automatic-deploy` running, it starts
    nothing and its log holds `still running`.
12. With the config `nommie-staging_deploy-lock` present, it starts nothing
    and its log holds `busy`.
13. When the registry's list cannot be read (criterion 7), it starts
    nothing and its log holds the word `deploy/list-tags` gave.
14. With no accepted version in the list, it starts nothing and its log
    holds `no version`. With `ACCEPTS=releases` and only candidates listed,
    the same.
15. Otherwise let H be the highest accepted version. When the config
    `nommie-staging_automatic-deploy` records H, it starts nothing, its log
    holds `already started` and H, and it pulls nothing and runs no container.
16. When pulling `<prefix>nommie-deployer:H` fails, it starts nothing, the
    record is unchanged, and its log holds `could not be pulled`.
17. When the commit in H's deployer image (its `/deploy/built-from`) is the
    tag of the image the backend service runs, it starts nothing, the
    record is unchanged, and its log holds `runs` and H.
18. Otherwise it deploys H, in this order:
    - a container `nommie-staging-automatic-deploy` that is not running,
      exited or created and never started, if any, is removed;
    - a container of `<prefix>nommie-deployer:H` is created, named
      `nommie-staging-automatic-deploy`, with the command `deploy staging`,
      `DEPLOY_STARTED_BY=automatic`, `BACKEND_REPLICAS` set to the replicas
      the backend service has now, the host's Docker socket mounted at
      `/var/run/docker.sock`, and without `--rm`;
    - the record is written: the config `nommie-staging_automatic-deploy`
      then holds one line, `<UTC time> H`, the time as
      `2027-03-01T10:20:30Z`, replacing any record before;
    - the container is started.
    Its log holds `starting` and H.
19. When the container cannot be created, the record is unchanged and
    nothing is started. When the record cannot be written, the container
    is not started and is removed. Each is logged, and the next look tries
    again.
20. Looked at again with the same registry and the container now exited,
    whatever its exit code, and the backend service unchanged, it starts
    nothing (criterion 15): a version is started automatically once.
21. With a higher version then added to the registry, the next look
    deploys that one (criterion 18), and the record names it.
22. The poller never passes `--images-on-host`, and never writes the label
    `nommie.started-by` or the lock itself.
23. `ACCEPTS` other than `candidates` or `releases`, unset included, is
    refused before anything is asked, exit 2. So is an environment named
    `local`: local staging has no registry.

### The loop

24. Without `--once`, `deploy/poll staging` looks, waits `POLL_INTERVAL`
    seconds (60 when unset) and looks again: with `POLL_INTERVAL=1` and a
    held environment, the stand-in is asked about the backend service at
    least twice within five seconds.
25. On `SIGTERM` during the wait it exits within two seconds, and starts
    nothing more.
26. A message is logged when what a look found differs from the look
    before, not on every look: over three looks of an unchanged held
    environment the log holds `held` once.

### `deploy/status <environment>`

27. It prints these lines on standard output, in this order, each
    `name: value`, and exits 0:
    - `environment: staging`
    - `running:` the tag of the backend service's image, or `nothing`
    - `held:` `yes` when the label `nommie.started-by` is not `automatic`,
      `no` when it is, `-` with no backend service
    - `polling:` `on` when the service `nommie-staging_poller` wants one
      replica and has one running, `off` when it wants none or does not
      exist, `not running` when it wants one and has none
    - `accepts:` the stored value `SITE_ACCEPTS`, or `-` when none is
      stored
    - `highest:` the highest accepted version in the registry, `none`, or
      `unknown` when the list could not be read or nothing is stored
    - `last automatic:` the record, as `H at <time>`, or `none`
    - `last automatic result:` `running`, `succeeded` (exit 0),
      `failed, exit <n>`, `not started` for a container created and
      never started, `unknown` when there is a record but no container or
      the container is of another version, or `-` with no record
28. With a failed last automatic deploy it also says, on standard error,
    the command that prints its log:
    `docker logs nommie-staging-automatic-deploy`.
29. For `local` it prints the same lines with `accepts: -` and
    `highest: -`, and asks no registry.
30. It takes no lock and changes nothing: the stand-in records only
    inspections and listings.

### The deployer's commands

31. `deployer poll <environment> [--once]` runs `deploy/poll` and
    `deployer status <environment>` runs `deploy/status`, each as the
    container's process 1 (by `exec`); `deployer --help` lists both.
32. The deployer's image holds `poll`, `status`, `list-tags` and
    `highest-version`, and any file those read, beside the scripts it held
    before, and still no file
    of values and no development secret (the release test's check of the
    image's contents, extended).

### The values

33. `deploy/public.env.example` lists `SITE_DEPLOYS` and `SITE_ACCEPTS`.
    `deploy/values <environment> set` refuses, naming the variable and the
    words it takes, a `SITE_DEPLOYS` other than `poll` or `manual` and a
    `SITE_ACCEPTS` other than `candidates` or `releases`, and keeps what
    was stored. A file lacking either is refused as any missing variable
    is.
34. `deploy/deploy` for a public environment refuses stored values that
    lack either variable or hold another word, naming it, before it changes
    anything.

### The poller's service

35. `deploy/deploy` renders the main stack with `POLLER_REPLICAS=1` when
    the stored `SITE_DEPLOYS` is `poll`, and `0` when it is `manual` or the
    environment is `local` (read from the environment the stand-in's
    `stack config` records). A `POLLER_REPLICAS` in the environment the
    script was run in is overridden: with `POLLER_REPLICAS=1` given, a
    deploy to `local` or to a `manual` environment still renders `0`.
36. Rendered with `docker stack config` for a public environment with the
    example's values and `POLLER_REPLICAS=1`, the main stack holds a
    service `poller` whose image is `<prefix>nommie-deployer:<IMAGE_TAG>`,
    whose command is `poll <environment>`, whose environment holds
    `ACCEPTS` with the value of `SITE_ACCEPTS`, which mounts
    `/var/run/docker.sock`, has one replica, publishes no port and uses no
    secret. (A test of `internal/stagingcheck` beside
    `checkenvironments_test.go`, which needs no swarm.)
37. `scripts/check-environments` passes, and fails when
    `stack.public.yaml` renders with `SITE_DEPLOYS` or `SITE_ACCEPTS`
    unset.
38. The deploy's wait for the main stack (step 4) does not wait for the
    poller: with the stand-in answering that the poller has no running
    task and every other service is settled, the publish step still runs.
39. After the last check of the site, a deploy with `POLLER_REPLICAS=1`
    waits up to 60 seconds for the poller to have one running task. When it
    has none by then the deploy exits 1, and its log says that the site
    runs the new version and that the poller is not running. With
    `POLLER_REPLICAS=0` nothing is waited for.
40. On local staging after `scripts/staging up`, the service
    `nommie-local_poller` exists with `0/0` replicas and the deploy
    succeeds (the staging check, `scripts/test e2e --deploy`).

### Checks

41. `scripts/lint`, `scripts/test`, `scripts/test e2e` and
    `scripts/test e2e --release` pass.

## Decisions

1. **The poller is a service in the main stack; the deployer that runs a
   deploy stays a plain container. ADR.**
   - The poller must stay up and come back after the host restarts, which
     is what a Swarm service is for. In `deploy/stack.yaml` everything
     long-lived is then in one stack, and `docker service ls` shows whether
     it runs: `1/1`, `0/0` when the environment does not poll, `0/1` for a
     fault.
   - It is of the deployed version's image, so every deploy, by hand or
     automatic, replaces it with the backends, and it needs no upgrade
     procedure of its own.
   - It is switched by its replicas, a variable that is 0 unless the
     environment polls: a stack file has no way to leave a service out
     (`docker stack deploy` does not support profiles), and the backends'
     count is set the same way.
   - A deploy runs in a container the poller creates, not in the poller:
     Swarm stops the old poller part-way through the deploy it started, and
     the deploy must go on. Swarm must never restart or update a deploy, a
     service cannot read standard input (`values set`), and a deploy by
     hand wants its output, its exit code and Ctrl-C.
   - The deploy does not wait for the poller with the site's services, and
     checks it last: the deployer is optional, and a poller that does not
     start must not stop the front end from being published.
   - Rejected: a stack of its own for the poller, deployed as the deploy's
     last step (a fourth stack for each environment, two of them with
     something running); a poller a person starts once and that no deploy
     replaces (ADR 48 rejected the same for the deployer); the poller's
     file added to the stack only when polling is on (a second mechanism
     beside the replicas, and "off" would not show in the list); the
     deployer as a Swarm job (it cannot be in a stack it deploys, since
     deploying a stack runs its jobs again, and by hand it is longer to
     start and harder to watch and stop).

2. **Each environment's polling and the versions it accepts are stored
   values:** `SITE_DEPLOYS`, `poll` or `manual`, and `SITE_ACCEPTS`,
   `candidates` (every version) or `releases` (full versions only).
   - Every way of deploying reads the one stored copy, so a deploy from
     another machine does not switch polling off by saying nothing.
   - Neither has a default: an environment that took candidates unasked is
     the dangerous mistake, and `deploy/values` already refuses a file with
     a variable missing.
   - A third word for `SITE_DEPLOYS` is left for unit 3.
   - Rejected: a variable given to each deploy (forgotten by the next); a
     deployer command that records the setting in the swarm by itself (a
     second place for an environment's settings); accepting by the
     environment's name, `production` taking full versions (another
     production-like name would quietly take candidates).
   - Consequence: an environment's values are stored again, with the two
     lines, before the first deploy of a version that has them.

3. **Each version is started automatically once. ADR.** Before the poller
   starts a version's deploy it records the version in the swarm, as the
   config `nommie-<environment>_automatic-deploy`, and it never starts a
   recorded version.
   - The poller is restarted and replaced, so it cannot remember. After a
     failed update the backend service already names the new image, so the
     service does not show a failure either.
   - Written before the deploy and not on its failure, the record survives
     a poller or a host that dies mid-deploy, and no version's poller has
     to agree with another version's deployer on what failure means.
   - A newer version is not the recorded one, so it is started. A person
     deploys the failed version by hand, which sets the hold, and lifts the
     hold once the site is right; the poller then finds the highest version
     running. After a deploy by hand of an older version and a `resume`,
     the recorded version is not started again: the site stays where a
     person put it until a newer version is tagged.
   - To keep a fault that is not the version's from using it up, the poller
     records only once the lock is free, the version's deployer image is
     pulled and the deploy's container is created. A fault later, such as
     the registry failing while the other images are pulled, uses the
     version up; a new version or a deploy by hand follows.
   - One record, the last, is enough: an older version is never the highest
     again, since a version's tag is never removed.
   - Rejected: recording only failures, by an exit code of the deploy
     script that says nothing was changed (a contract every later version
     must keep, and lost when the poller dies); reading success from the
     backend service's image (wrong after a paused update); keeping the
     record as the kept container alone (a person's `docker container
     prune` would let a failed version start again).

4. **Nothing sends a message when an automatic deploy fails or holds**
   (O-44). `deploy/status` and the poller's log (`docker service logs
   nommie-<environment>_poller`) say what happened, and the last automatic
   deploy's container is kept, until the next one, for its exit code and
   log.
   - Whoever pushed the version's tag decided to release moments before and
     can look.
   - Rejected: the release job watching the site's version endpoint (it
     needs the site's name stored at GitHub, and fails falsely while public
     staging's machine is asleep or a hold is on); a message sent by the
     poller, by email or a webhook (a credential on the host and an outside
     service, for a site with one operator). The second can be added later
     on the same record, and is weighed again at step 12.
   - `status` prints `name: value` lines so that something else can read
     them later; showing them on the admin page is recorded in
     `docs/future-ideas.md` and not built.

5. **The poller finds versions in the tags of the backend's image,** read
   with `curl` from the registry's own API, every page.
   - The backend is tagged last when a version is published, so its tag
     means the other images are there.
   - GHCR lists a public package's tags to an anonymous caller with the
     token `deploy/ask-registry` already asks for, in pages, with a `Link`
     header for the next, and in no useful order (checked on 2026-12-18).
   - A list is whole or absent: from part of a list the highest version
     would be an older one, and the poller would roll the site back.

6. **The commit of a version is read from its deployer image,** the file
   `/deploy/built-from`, once the image is pulled: the poller must pull it
   to run it, and no second question to the registry is needed. The commit
   running is the tag of the backend service's image, read from the service
   and not the site, so that it is known when the site is down.

7. **The poller looks every 60 seconds,** `POLL_INTERVAL`. A look is one
   token and one list, which no limit of the registry notices, and a
   minute after its tag is a short wait for a deploy.

8. **An automatic deploy keeps the number of backends the service has,**
   passed as `BACKEND_REPLICAS`. Otherwise it would put an environment
   running two back to one.

9. **The poller in a held environment asks no registry.** It has nothing
   to decide; `status` shows the version that waits.

10. **Two consequences accepted:**
    - A deploy of a version older than this unit, by hand or by an
      automatic rollback, removes the poller's service, since that
      version's stack file has none and the deploy prunes. Polling starts
      again with the next deploy by hand of a version that has it.
    - While a deploy the poller started runs, Swarm starts the new
      version's poller. It finds the deploy's container running, or the
      lock held, and waits.

## Affected

### Binding

- **New scripts in `deploy/`,** each with a header comment in the form of
  the others (what it does, its arguments, its exit codes) and `set -euo
  pipefail`:
  - `deploy/highest-version candidates|releases`: criteria 1 to 4. It
    holds the pattern of a version itself and does not call
    `deploy/check-version`, which the deployer's image does not hold; a
    comment in each names the other, and the test of criterion 4 keeps
    them in step.
  - `deploy/list-tags <registry>/<name>`: criteria 5 to 7. The registry at
    `localhost` or `127.0.0.1` is asked over http, as
    `deploy/ask-registry` does. It asks Docker nothing.
  - `deploy/poll <environment> [--once]`: criteria 9 to 26. It reads
    `ACCEPTS` and `POLL_INTERVAL` from its environment.
  - `deploy/status <environment>`: criteria 27 to 30.
- **Names in the swarm and on the host:**
  - the service `nommie-<environment>_poller`;
  - the config `nommie-<environment>_automatic-deploy`, one line,
    `<UTC time> <version>`;
  - the container `nommie-<environment>-automatic-deploy`.
- **What the poller asks of another version's deployer** is only what unit
  1 built: the command `deploy <environment>` and
  `DEPLOY_STARTED_BY=automatic`, with `BACKEND_REPLICAS`. Nothing else may
  be added to that call: the deployer started is of a different commit
  from the poller, older or newer.
- **`deploy/deployer`:** the commands `poll <environment> [--once]` and
  `status <environment>`, in its header and its `--help`. `--once` goes
  with `poll` alone.
- **The values:** `SITE_DEPLOYS` and `SITE_ACCEPTS` in
  `deploy/public.env.example`, each with a comment that gives its words;
  the example's own values are `manual` and `releases`. `deploy/values`
  and `deploy/deploy` check the words (criteria 33 and 34).
- **`deploy/stack.yaml`:** the service `poller` (criterion 36), with the
  shared logging settings, replicas from `POLLER_REPLICAS`, 0 when unset.
  Its update stops the old task before it starts the new one, which is
  Swarm's default, so that two pollers never run together.
  `deploy/stack.public.yaml` gives it `ACCEPTS` from `SITE_ACCEPTS` and
  names `SITE_DEPLOYS`, both with no fallback. The stack file's header
  lists every variable it now reads.
- **`deploy/deploy`:** sets `POLLER_REPLICAS` (criterion 35); its wait at
  step 4 passes over the poller (criterion 38); a last step after the check
  of the site waits for the poller (criterion 39). Its header's list of
  steps gains that step. Nothing else in the order of a deploy changes,
  and a deploy to an environment that does not poll behaves as before but
  for the idle service.
- **`scripts/check-environments`:** its rules are unchanged. The allowed
  differences gain the poller's environment, and nothing wider.
- **`deploy/Dockerfile.deployer.dockerignore`:** the four new scripts are
  let in, with any new file of `deploy/` they read (the suggested shape
  names two that may be made). The list stays a list of named files.
- **Not changed:** `deploy/lock`, `deploy/resume`, `deploy/pull-images`,
  `deploy/ask-registry`'s answers, `deploy/deploy-version`, the workflows
  in `.github/`, and every Go package but the tests.
- **The poller's log and `status`** print none of an environment's values
  but `SITE_ACCEPTS`: never the site's name, its DNS record, the client's
  id or an email.

### Suggested shape

- **`deploy/highest-version`:** filter the lines with the pattern of
  `deploy/check-version`, turn each into a sort key (year, month, count,
  and a candidate's number, with a full version given a number above any
  candidate's), `sort -n` on the four fields, print the last.
- **`deploy/list-tags`:** the token is asked for as in
  `deploy/ask-registry` (its `manifest`, `header`, `param` and the token
  request); copy that part, or move it to a file both scripts read, such
  as `deploy/registry-token`, added to the dockerignore's list. Ask
  `/v2/<name>/tags/list?n=<page>`, the page size from `LIST_TAGS_PAGE`,
  100 when unset, so that a test can make it small. Follow `Link` until
  there is none, with a limit of 1000 pages. Collect the pages in a
  temporary file and print it only at the end. The body is one JSON
  object; with no `jq` in the image, take the `tags` array with `sed` and
  `tr`, and count a body with no `"tags"` as `unknown`. A registry may
  answer `"tags":null` for an image with none: that is an empty list, not
  a fault.
- **`deploy/poll`:**

  ```
  look() {
    backend service missing        -> say "not deployed"
    label != automatic             -> say "held"
    deploy container running       -> say "still running"
    lock config listed             -> say "busy"
    tags=$(./list-tags ...)        -> on failure say the word
    highest=$(./highest-version "$ACCEPTS" <<<"$tags")
    none                           -> say "no version"
    record names $highest          -> say "already started"
    docker pull deployer:$highest  -> on failure say "could not be pulled"
    commit=$(docker run --rm --entrypoint cat deployer:$highest /deploy/built-from)
    commit == running tag          -> say "runs"
    docker rm the exited container
    docker create ... ; write the record ; docker start
  }
  ```

  - `say` remembers the last message and logs only a different one, in the
    form of the other scripts' `log` (`<time> poll: <message>`).
  - The lock and the record are found as `deploy/lock clear` finds the
    lock: listed with a filter and compared in full, since inspecting does
    not tell "none" from a swarm that cannot be asked. A swarm that cannot
    be asked is a message and nothing started.
  - The record is replaced by removing the config and creating it, as
    `deploy/values` does; only the poller writes it, and one poller runs.
  - The container: `docker create --name ... --label
    nommie.automatic-deploy=<version> --log-opt max-size=10m -e
    DEPLOY_STARTED_BY=automatic -e BACKEND_REPLICAS=<n> -v
    /var/run/docker.sock:/var/run/docker.sock --pull never <image> deploy
    <environment>`. The label is how `status` knows which version the kept
    container was for.
  - The wait: `sleep "$POLL_INTERVAL" & wait $!`, with traps for `TERM` and
    `INT` that exit, since the script is process 1 and a plain `sleep`
    would hold the signal until it ended.
  - The running tag: the backend service's image, without its digest and
    without everything up to the last `:`.
- **`deploy/status`:** reads `SITE_ACCEPTS` with `./values <environment>
  show`; the rest with the same questions as `poll`. Where both scripts
  ask the same thing, a small file both source keeps the questions in one
  place; it then goes in the dockerignore's list too.
- **`deploy/stack.yaml`:**

  ```yaml
  poller:
    image: ${IMAGE_PREFIX?}nommie-deployer:${IMAGE_TAG:?}
    command: ["poll", "${DEPLOY_ENVIRONMENT:?}"]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
    deploy:
      replicas: ${POLLER_REPLICAS:-0}
    logging: *logging
  ```

  `DEPLOY_ENVIRONMENT` is a new variable `deploy/deploy` exports and
  `scripts/check-environments` sets; the environment's name could also be
  cut from `STACK` in the script. In `stack.public.yaml`:

  ```yaml
  poller:
    environment:
      ACCEPTS: ${SITE_ACCEPTS:?}
      DEPLOYS: ${SITE_DEPLOYS:?}
  ```

  `DEPLOYS` is there so that the value comes from the stored values with
  no fallback, which `check-environments` requires of every value, and so
  that the service shows its setting; the poller does not read it.
- **`deploy/deploy`:** `wait_converged` skips `${STACK}_poller` in its
  loop. The last step reuses `wait_healthy "${STACK}_poller"` with its own
  limit and message. The check of the values' words sits with the check
  that they are complete.
- **Tests:** the stand-in needs containers (`create`, `start`, `rm`,
  `inspect`, `ps`), a service's labels and replicas, and `pull` by name;
  that is a helper, so the implementation session writes it
  (`docs/testing.md`, "Who writes the tests"). The fake registry needs a
  tags list in pages.

### Documents

- `docs/staging.md`: the poller and how to turn polling on (store the two
  values, deploy by hand, `resume`); `status` and the poller's log; the two
  values; the commands table; "Nothing acts on the hold yet" goes; "Who
  runs as root" gains the poller, which holds the socket and listens to
  nothing; "It is deployed by hand" in the opening.
- `docs/testing.md`, only if a tier's description becomes wrong.
- `docs/future-ideas.md`: the deploy status on the admin page. The backend
  holds no Docker socket, so the status must be handed to it, and the page
  cannot show a failure that takes the site down. A poller that is not
  running cannot report itself: a page or a message fed by the poller must
  take its silence for the fault, or read the state from outside it, as
  `status` does.
- `docs/rewrite/decisions.md`, D-47 stage two: the pointer to O-44 goes;
  "a version that failed is never tried again" becomes the rule of
  decision 3; D-44's list of an environment's values gains the two.
  `docs/rewrite/open-items.md`: O-44 is deleted and the status line
  updated.
- `docs/setup/deployment-stream.md`: unit 2 built; "Unit 1's proof on
  public staging" goes, with "Next: its proof" in the list of units: it
  is done, and public staging runs `v2026.12.7`, which has a deployer and
  no poller; "For unit 2" goes;
  unit 2's proof on public staging, for whoever runs the site (store the
  values with the two lines; deploy this unit's version by hand; `resume`;
  tag a version on a later commit that has published images and watch it
  arrive with `status`; a version whose deploy fails is not tried again);
  for unit 3, that the poller is written as a look anything can trigger
  and listens to nothing; at step 12, weigh a message from the poller
  again. `docs/setup/handover-to-claude-code.md`: the track's status line.
- `docs/adr/`: a record for decision 1 and one for decision 3.

## Open questions

None.

## Tasks

- [ ] `deploy/highest-version`
- [ ] `deploy/list-tags`
- [ ] The values: the example, `deploy/values`, `deploy/deploy`'s check
- [ ] `deploy/stack.yaml`, `deploy/stack.public.yaml`,
      `scripts/check-environments`
- [ ] `deploy/deploy`: `POLLER_REPLICAS`, the wait, the last step
- [ ] `deploy/poll`
- [ ] `deploy/status`
- [ ] `deploy/deployer` and the dockerignore
- [ ] The stand-in and the fake registry extended; tests from the
      acceptance criteria by the test engineer; faults planted
- [ ] Documents, as listed
- [ ] The two records in `docs/adr/`
- [ ] `scripts/lint`, `scripts/test`, `scripts/test e2e`,
      `scripts/test e2e --release`, `scripts/generate` twice, `scripts/vuln`
- [ ] Review by `code-reviewer`

## Notes
