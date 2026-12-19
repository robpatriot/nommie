# Logs into Loki

## Goal

Gather the logs of an environment's containers into Loki, so that they can
be searched after the containers that wrote them are gone. Alloy reads the
logs through the Docker socket and pushes them to Loki. Both run as an
optional stack of their own, `nommie-<environment>-monitoring`, started and
stopped by a command of its own, `deploy/monitoring`. A site deploy never
touches it, and the site runs the same with it or without it.

This is the first unit of the monitoring track
(`docs/setup/monitoring-stream.md`). Grafana, with a hostname and a sign-in
of its own, is the next unit and no part of this one. Nothing in this unit
is reachable from outside the host: no port is published.

The unit is built and tested on local staging. Starting monitoring on
public staging is done after the merge, by a person, and is no task here.

## Acceptance criteria

`<stack>` is `nommie-<environment>`; monitoring's stack is
`<stack>-monitoring`. "The test part" is `scripts/test e2e --monitoring`,
which runs against local staging, where `<stack>` is `nommie-local`.

Each criterion is shown by a test of the test part unless it names another
check.

### The command

1. `deploy/monitoring local up` exits 0 with the stack
   `nommie-local-monitoring` deployed and its two services, `loki` and
   `alloy`, each running one task. It returns only once Loki answers that
   it is ready.
2. `up` run a second time with nothing changed exits 0 and replaces no
   task of either service: the task ids are the same before and after.
3. `deploy/monitoring local down` exits 0 with the stack removed and its
   network gone, and keeps the volumes `nommie-local-monitoring_loki-data`
   and `nommie-local-monitoring_alloy-data`. Run again with no stack
   there, it exits 0.
4. After `down` and then `up`, a line that was in Loki before the `down`
   is still returned by `logs`.
5. `deploy/monitoring local logs backend` prints lines the backends
   logged. `deploy/monitoring local logs '{service="caddy"}'` prints lines
   Caddy logged: an argument that begins with `{` is a LogQL query, taken
   as written. With `--output=jsonl` each line printed is one JSON object.
6. `logs` exits non-zero, with a message that says monitoring is not
   running, when the stack is not deployed.
7. `deploy/monitoring` with no arguments, an unknown command, or an
   environment's name that is not lower-case letters, digits and hyphens
   beginning with a letter, exits 2 and changes nothing.
8. The deployer's image runs the same command:
   `docker run --rm -v /var/run/docker.sock:/var/run/docker.sock nommie-deployer:<tag> monitoring local logs backend --limit=5`
   prints lines the backends logged, and exits 0. `<tag>` is the tag
   local staging's backends run, which the run's own `scripts/staging up`
   built (the helper `backendTag`), so the image holds this unit's files.
9. Neither `up`, `down` nor `logs` takes the environment's deploy lock:
   while the config `nommie-local_deploy-lock` exists, held by something
   else, `up` and `down` still succeed.

### What arrives

A marked line is the request line a backend logs for a call sent with an
`X-Trace-Id` header of the test's own choosing, 32 lower-case hex
characters: the line holds that id (`cmd/server/handler.go`,
`internal/trace`). A call to `/api/version` through
`https://localhost:8443` is enough.

10. Within 30 seconds of a marked call, its line is in Loki exactly once,
    in a stream labelled `stack="nommie-local"` and `service="backend"`.
    It carries `task`, the name of the Swarm task that wrote it: among
    the names of the backends' running tasks (the container label
    `com.docker.swarm.task.name` of each), the query
    `{service="backend"} | task="<name>" |= "<marker>"` returns the line
    for exactly one name. `task` is not a label: no stream Loki lists has
    a label named `task`.
11. Each of `postgres`, `backend`, `caddy` and `fakeidp` has at least one
    line in Loki under its own `service` label after `up`.
12. Every stream in Loki has a `stack` label that is one of `nommie-local`,
    `nommie-local-migrate`, `nommie-local-publish` and
    `nommie-local-monitoring`, and a `service` label. The streams are
    listed with `logcli series`, which `deploy/monitoring` does not
    offer: the test runs `logcli` itself, in a container on the network
    `nommie-local-monitoring_default`, at the version `logs` uses. A
    container started on the same Docker
    outside those stacks, which logs a marker of its own, has no line in
    Loki 30 seconds later.
13. A container named `nommie-local-automatic-deploy`, started by the test
    with plain `docker run` (no Swarm, any small image already on the
    host, logging one marker and then sleeping), has its marker in Loki
    exactly once, labelled `stack="nommie-local"` and
    `service="automatic-deploy"`.
14. Across a rolling replacement of the backends
    (`docker service update --force nommie-local_backend`, which starts
    each new task before it stops an old one), with a marked call sent
    every 200 milliseconds from before the replacement starts until after
    it ends: every call that was answered with status 200 has its line in
    Loki exactly once, 30 seconds after the last call.
15. Across a restart of Alloy (`docker service update --force
    nommie-local-monitoring_alloy`), with marked calls sent before the
    restart, while Alloy is down and after it is back: every call answered
    with status 200 has its line in Loki exactly once, 60 seconds after
    Alloy runs again.

### Hardening

Shown by `docker inspect` of each running container, since
`docker stack deploy` drops an option it does not support with only a
warning.

16. Loki's container runs as a user that is not root, with a read-only
    root filesystem and every capability dropped.
17. Alloy's container has a read-only root filesystem and every capability
    dropped. Its only bind mount is `/var/run/docker.sock`.
18. Neither service publishes a port, and neither container is attached to
    the network `nommie-local_default`.
19. Each service has a memory limit, and each container's own log is kept
    by the `json-file` driver with `max-size` 10m and `max-file` 3.

### The site does not depend on it

20. With monitoring stopped (`down`), a deploy of local staging
    (`deploy/deploy local`, as the staging check's `deploy` helper runs
    it) exits 0.
21. With monitoring running, the same deploy exits 0 and replaces no task
    of `loki` or `alloy`.
22. `deploy/deploy`, `deploy/poll`, `deploy/status` and `scripts/staging`
    do not name monitoring: shown by review of the diff, which leaves
    those four files unchanged.

### Checks without a daemon

23. `scripts/check-environments` passes on the checkout, which
    `scripts/lint` shows. It fails when `deploy/monitoring.yaml` does not
    render with `docker stack config`, and when, rendered for production
    (`STACK=nommie-production`), it holds the word `staging`. The two
    failures are shown by tests of the test part, named
    `TestMonitoring…` like the rest, which copy `deploy/` and the script
    to a temporary folder, break the copy and run the copy's script, as
    `TestCheckEnvironmentsFailsForAFallbackOfThePollerValues` in
    `internal/stagingcheck/pollerstack_test.go` does.
24. `scripts/test e2e --monitoring` runs the tests named `TestMonitoring…`
    and no other; `scripts/test e2e` and `scripts/test e2e --deploy` run
    none of them; `--monitoring` named with another part exits 2. Shown by
    running each.

### Retention

25. `deploy/loki-config.yaml` keeps logs for 720 hours (30 days) with the
    compactor's retention switched on. Shown by a test of the test part
    that reads the file as text and finds the lines
    `retention_period: 720h` and `retention_enabled: true`; it parses no
    YAML, so no library is needed. Criterion 1 shows that Loki starts
    with the file. That old logs are in fact removed is not tested: it
    would need a month, or a second configuration.

## Decisions

Decisions marked ADR get a record in `docs/adr/` when the code is
finished.

1. **Monitoring is a stack of its own for each environment, which no site
   deploy runs. ADR.** `deploy/monitoring <environment> up|down|logs` is
   the only thing that deploys, updates or removes it. `deploy/deploy`,
   the poller and `scripts/staging` never start it, wait for it or check
   it, and it takes no deploy lock.
   - Reason: production must run without monitoring, and a fault in it
     must never fail or delay a site deploy. A stack of its own also lets
     monitoring be started or stopped while a deploy runs.
   - Consequence: monitoring is updated only when `up` is run again. A
     new image version merged to `main` changes nothing that runs until
     then.
   - Rejected: Loki and Alloy as services of the main stack, as the poller
     is. A stack cannot leave a service out, so every site deploy would
     wait on them or step around them, and a bad monitoring configuration
     would arrive with a site release.

2. **Alloy reads logs through the Docker socket, mounted directly. ADR.**
   The socket amounts to root on the host; that is accepted, as it is for
   the poller. The mount carries a comment that says so, as the poller's
   does.
   - Rejected: a bind mount of `/var/lib/docker/containers`. On Docker
     Desktop the folder is empty, because a bind mount takes the path from
     WSL and not from Docker's VM, so public staging would get nothing. A
     bind mount also takes in the mounts beneath it, which would expose
     every container's secrets and configs, and the path depends on how
     the host's Docker is set up.
   - Rejected for now: a filtering proxy in front of the socket. It is
     described in `docs/future-ideas.md` and stays there.
   - The socket is not mounted read-only: that flag does not limit what
     can be asked of the Docker API through a socket, so it would only
     mislead.

3. **Each environment's Alloy keeps only its own environment's logs.** The
   socket shows every container on the host, and one machine holds both
   stagings. Alloy keeps a container when its label
   `com.docker.stack.namespace` is `<stack>`, `<stack>-migrate`,
   `<stack>-publish` or `<stack>-monitoring`, or when its name is
   `<stack>-automatic-deploy` (the container of an automatic deploy,
   which is no Swarm task). Everything else is dropped before it is read.
   - Monitoring's own two containers are kept, so that a fault in Alloy or
     Loki can be read in the same place as everything else.
   - The stacks are listed, not matched by a prefix: an environment's name
     may hold a hyphen, so `nommie-a` must not take in `nommie-a-b`.
   - The short-lived container of the site check (`<stack>-ask-site-…`)
     is not kept: its output is already in the deploy's own log.

4. **Labels are `stack` and `service`; the task is structured metadata.**
   `stack` is the Swarm stack's name. `service` is the service's name
   without the stack's prefix: `backend`, `caddy`, `postgres`, `poller`,
   `fakeidp`, `migrate`, `publish`, `loki`, `alloy`, and
   `automatic-deploy` for that container. `task` is the Swarm task's name
   (`com.docker.swarm.task.name`) and is attached to each line as
   structured metadata, not as a label.
   - Reason: every deploy makes new tasks. As a label, each task would
     start a new stream in Loki's index for good; as structured metadata
     it is still returned with each line and can be filtered on
     (`{service="backend"} | task="…"`), at no cost to the index.
   - Log lines are stored as written. The backends' lines are JSON and are
     parsed when queried (`| json`), not when gathered: parsing at
     gathering would fix today's field names into the store.

5. **Loki keeps 30 days in every environment, with no limit on size.** The
   period is written once, in `deploy/loki-config.yaml`.
   - Reason: the purpose for now is to see what public staging does day to
     day. The six months `docs/future-ideas.md` names belong to the later
     load-test setup.
   - No stored value for it: a `SITE_` variable would have to be stored
     by every public environment before its next deploy. If an environment
     needs another period, that is the time to add one.
   - Loki removes by age only and has no setting that caps the volume's
     size. The size on public staging is measured after a week and
     recorded in the track, in place of an estimate.

6. **Loki runs as one process storing on a local volume.** The
   single-binary mode with filesystem storage, the TSDB index and schema
   v13, a single tenant (`auth_enabled: false`), and usage reporting off.
   - Reason: one host and a few megabytes a day. Object storage and the
     split modes solve problems this does not have.
   - Loki is reached only on monitoring's own network, which is why no
     sign-in guards it.

7. **The stock images, pinned by version in `deploy/monitoring.yaml`,
   updated by hand.** `grafana/loki:3.7.11` and `grafana/alloy:v1.23.0`,
   both checked to exist on Docker Hub on 2026-12-19. No image of this
   project's own is built for monitoring.
   - `logs` runs `grafana/logcli` at the version Loki's image has, read
     from `deploy/monitoring.yaml`, so that the version is written once.
     `grafana/logcli:3.7.11` was checked to exist too.
   - Dependabot does not read the file: its Docker Compose support takes
     only files with `compose` in their name. Naming the stack file so was
     rejected, because it would sit beside `deploy/compose.yaml` and
     `deploy/compose.dev.yaml`, which are run with `docker compose`, and
     pass for one of them. How an update gets noticed is left open for the
     Grafana unit, whose image faces the internet; the track records it.
   - Rejected: a Dockerfile for each image holding only a `FROM` line,
     which Dependabot would read. It means building and publishing two
     images that add nothing to the stock ones.

8. **`up` brings a missing image to the host itself, and deploys as the
   site's stacks are deployed.** It pulls each image the stack names that
   the host does not hold, then runs `docker stack deploy` with
   `--resolve-image never` and `--prune`.
   - Reason: a pull that fails then stops `up` with Docker's own message,
     where a task left pending would only time out. With the images on
     the host, `up` asks no registry, and no service is replaced because
     a tag was published again upstream.

9. **The test part is its own, run only when named, and its CI job blocks
   nothing.** `scripts/test e2e --monitoring` runs alone, as `--release`
   does. CI runs it in a job `monitoring`, on every change that is not
   documents alone. No other job needs it: not `checks`, not `publish`.
   It is not added to the required checks of the ruleset on `main`.
   - Reason: in the `staging` job, a fault in monitoring, such as Docker
     Hub failing to serve an image, would block every merge; in
     `release-test` it would block publishing. A failure shows as a red
     job and stops nothing.
   - Run on this machine, the part covers Docker Desktop, where public
     staging runs; on CI it covers plain Linux.

10. **Lines a container writes just before it exits may be missing, and
    that is measured, not required.** Alloy records its place in whole
    seconds and has open faults about a stopped container's last lines.
    The criteria above require lines of running containers: calls a
    backend answered, before, during and after a replacement. They do not
    require the lines an old backend logs while it shuts down, nor the
    lines of the migration and publish jobs, which run for seconds.
    Task 9 measures both and records the result in the track. If the
    jobs' lines do not arrive at all, raise it before the unit is
    presented: that is not settled here.

11. **Public staging is not touched by this unit.** After the merge a
    person runs `deploy/monitoring staging up` from a checkout of `main`
    and makes the proofs left for public staging; the track lists them.
    - Reason: the unit's tests need only local staging, and a change to
      public staging is a person's to start.

## Affected

### Binding

**New files**

- `deploy/monitoring`, executable, bash, in the style of the other
  scripts of `deploy/`: a header comment that is its usage, `set -euo
  pipefail`, `cd` to its own folder, messages to standard error.

  ```
  deploy/monitoring <environment> up
  deploy/monitoring <environment> down
  deploy/monitoring <environment> logs <service>|<LogQL> [logcli flags]
  ```

  - Exit: 0 done, 1 failed, 2 usage error.
  - It reads no `SITE_` value and no stored values, and needs no secret:
    it works the same for `local` and for any public environment.
  - `up`: refuses, naming the command to start one, when no swarm is
    active. Pulls each image of the stack that is not on the host.
    Deploys `<stack>-monitoring` from `monitoring.yaml`. Waits up to 120
    seconds until both services run one task and Loki is ready; on a
    timeout it prints which service is not running and that service's
    recent log, and exits 1.
  - `down`: removes the stack and waits up to 60 seconds for its network
    to go. Keeps the volumes.
  - `logs`: runs `logcli query` in a throwaway container on monitoring's
    network, against Loki. A first argument that begins with `{` is the
    query; any other is a service's name and becomes
    `{service="<name>"}`. Every later argument is passed to `logcli`
    unchanged (`--since`, `--limit`, `--output`, `--forward`, and so on).
  - It takes no deploy lock and calls no other script of `deploy/` that
    does.

- `deploy/monitoring.yaml`: the stack, with the services `loki` and
  `alloy`.
  - Reads from the environment only `STACK` and the hashes of its two
    configuration files, each required with `:?`.
  - A network of its own, `<stack>-monitoring_default`, attachable so
    that `logs` can join it. It joins no other network.
  - Volumes `loki-data` and `alloy-data`, which hold Loki's store and
    Alloy's record of how far it has read.
  - Each configuration file is a Swarm config whose name holds the file's
    hash, as the Caddyfile's does in `deploy/stack.yaml`, so that a
    changed file replaces its service and an unchanged one does not.
  - No `ports` on either service. Alloy's own web page stays on loopback
    inside its container.
  - The hardening of criteria 16 to 19.
  - A comment at its top says what the file is, that only
    `deploy/monitoring` deploys it, and that no site deploy does.

- `deploy/loki-config.yaml`: Loki's configuration (decisions 5 and 6).
- `deploy/alloy-config.alloy`: Alloy's configuration (decisions 3 and 4).
- `docs/monitoring.md`: the topic document (see "Documents").
- Tests in `internal/stagingcheck`, in files that begin
  `//go:build staging && monitoring`, every test named `TestMonitoring…`.
  The test engineer writes them from the criteria; helpers they need
  outside test files are the implementation session's.

**Changed files**

- `deploy/deployer`: a command `monitoring <environment> up|down|logs …`
  that runs `deploy/monitoring` with every argument after `monitoring`
  passed unchanged, flags included. The deployer's own flag check must
  not refuse `logs`'s flags. Its usage text lists the command.
- `deploy/Dockerfile.deployer.dockerignore`: lets in the four new files of
  `deploy/`.
- `scripts/test`: the part `--monitoring` for `e2e` (criterion 24), in
  `--help` too. It starts local staging as the other parts do
  (`start_staging`), then runs
  `go test -tags staging,monitoring -run '^TestMonitoring'` on
  `./internal/stagingcheck`, not in parallel.
- `scripts/check-environments`: criterion 23. It exports placeholders
  for the two hashes beside the ones it has (`LOKI_CONFIG_HASH=check`,
  `ALLOY_CONFIG_HASH=check`), and `monitoring.yaml` joins the list of
  files its production loop renders, which reports a file that does not
  render and one that holds the word `staging`. The file reads no
  `SITE_` value and has no file of differences, so it is not compared
  between local and public. The script's header comment gains the check.
- `.github/workflows/ci.yml`: the job `monitoring` (decision 9). It
  follows the `staging` job's steps as far as it needs them: the
  documents-only skip, Go, the swarm, Caddy's image restored from the
  cache as `release-test` restores it, then `scripts/test e2e
  --monitoring`. Action versions are pinned by commit as the others are.
- `.github/dependabot.yml`: its opening comment's list of what is updated
  by hand gains Loki, Alloy and logcli in `deploy/monitoring.yaml`.
- `justfile`: no recipe is added.

**Must not change**

- `deploy/deploy`, `deploy/poll`, `deploy/status`, `scripts/staging`,
  `deploy/stack.yaml`, `deploy/stack.local.yaml`,
  `deploy/stack.public.yaml`, `deploy/Caddyfile` and
  `deploy/public.env.example`.
- The `staging` job's five-minute budget: nothing of this unit runs in
  `scripts/test e2e` without `--monitoring`.
- No Go code outside test files changes, and no dependency is added to
  `go.mod`.

**Documents**

- `docs/monitoring.md`, new, as `.claude/rules/docs.md` says: what runs
  and why it is optional; the command; what is kept and for how long;
  how to read logs, with a few example queries (a service, a trace id
  across services, a task); the labels; who runs as root and what the
  socket means; where the data is and how to remove it
  (`docker volume rm` of the two volumes, after `down`); how to update an
  image version by hand; what is known to be missing (decision 10).
- `docs/staging.md`: the commands table gains `deploy/monitoring`, with a
  pointer to `docs/monitoring.md`; "Who runs as root" gains Alloy and
  Loki. Nothing else of monitoring is repeated there.
- `docs/testing.md`: the part `--monitoring` and its CI job, under "End
  to end", including that the job blocks nothing and why.
- `docs/future-ideas.md`, "Monitoring": its first sentence and the order
  of work no longer say that logs are kept by the container runtime
  alone; what is built leaves the list.
- `docs/architecture.md`: only if it lists what `deploy/` holds in a way
  this makes wrong.
- `docs/setup/monitoring-stream.md` and the handover's status line, as
  task 11 says.
- Two records in `docs/adr/` (decisions 1 and 2), numbered after the
  last merge of `origin/main`.
- No permanent document or comment cites a decision by number or names
  this plan.

### Suggested shape

Written from reading the code and the tools' documentation. None of it
has been run.

**`deploy/monitoring.yaml`**

```yaml
x-logging: &logging
  driver: json-file
  options:
    max-size: "10m"
    max-file: "3"

services:
  loki:
    image: grafana/loki:3.7.11
    command: ["-config.file=/etc/loki/config.yaml"]
    configs:
      - source: loki
        target: /etc/loki/config.yaml
    volumes:
      - loki-data:/loki
    read_only: true
    cap_drop: [ALL]
    healthcheck:
      # The image has no shell: the binary checks itself.
      test: ["CMD", "/usr/bin/loki", "-health"]
      interval: 5s
      timeout: 3s
      retries: 5
      start_period: 30s
    deploy:
      resources:
        limits:
          memory: 512M
    logging: *logging

  alloy:
    image: grafana/alloy:v1.23.0
    command:
      - run
      - /etc/alloy/config.alloy
      - --storage.path=/var/lib/alloy/data
    environment:
      STACK: ${STACK:?}
    configs:
      - source: alloy
        target: /etc/alloy/config.alloy
    volumes:
      # The host's Docker, which amounts to root on the host.
      - /var/run/docker.sock:/var/run/docker.sock
      - alloy-data:/var/lib/alloy/data
    read_only: true
    cap_drop: [ALL]
    deploy:
      resources:
        limits:
          memory: 384M
    logging: *logging

networks:
  default:
    name: ${STACK:?}-monitoring_default
    attachable: true

configs:
  loki:
    name: ${STACK:?}-monitoring_loki-${LOKI_CONFIG_HASH:?}
    file: ./loki-config.yaml
  alloy:
    name: ${STACK:?}-monitoring_alloy-${ALLOY_CONFIG_HASH:?}
    file: ./alloy-config.alloy

volumes:
  loki-data:
  alloy-data:
```

- Loki's image is distroless and runs as user 10001, with `/loki` owned
  by that user, so a new volume mounted there takes that owner. Alloy's
  image is Ubuntu and runs as root, which the socket needs.
- Root with every capability dropped can still open a socket that root
  owns. If the socket on some host belongs to another user, Alloy would
  need `DAC_OVERRIDE` back; add it only if a test shows the need, and say
  why in a comment.
- A read-only root filesystem may leave Loki or Alloy wanting a writable
  `/tmp`. Give it a `tmpfs` mount (`type: tmpfs`, which a stack file
  supports) and nothing wider.
- `loki -health` is in the 3.7.11 binary; confirm its path in the image
  (`docker image inspect` shows the entry point). Alloy's image has bash
  but no curl; a health check for it is optional. If one is wanted, bash
  can ask `/-/ready` on `127.0.0.1:12345` through `/dev/tcp`.
- The memory limits are first guesses. Measure both under the test part
  (`docker stats --no-stream`) and set each limit at a round figure well
  above what is seen; record the measurements in the track.

**`deploy/loki-config.yaml`**, from the configuration the image ships
(`cmd/loki/loki-docker-config.yaml` at the tag) with retention added:

```yaml
auth_enabled: false
server:
  http_listen_port: 3100
common:
  instance_addr: 127.0.0.1
  path_prefix: /loki
  storage:
    filesystem:
      chunks_directory: /loki/chunks
      rules_directory: /loki/rules
  replication_factor: 1
  ring:
    kvstore:
      store: inmemory
schema_config:
  configs:
    - from: 2026-01-01
      store: tsdb
      object_store: filesystem
      schema: v13
      index:
        prefix: index_
        period: 24h
compactor:
  working_directory: /loki/compactor
  retention_enabled: true
  delete_request_store: filesystem
limits_config:
  retention_period: 720h
analytics:
  reporting_enabled: false
```

- Retention needs the index period of 24 hours and
  `delete_request_store` set; `filesystem` is the store here, but no
  example in Loki's documentation shows that value, so confirm that Loki
  starts with it and that its log shows the compactor's retention
  running.
- When Alloy first sees a container it reads that container's log from
  its start, so the first `up` on a host sends lines up to the age of the
  oldest kept log. Loki refuses lines older than a week by default; that
  is fine, and Alloy logs the refusals.

**`deploy/alloy-config.alloy`**

```alloy
discovery.docker "containers" {
  host             = "unix:///var/run/docker.sock"
  refresh_interval = "5s"
}

discovery.relabel "environment" {
  targets = discovery.docker.containers.targets

  // Keep this environment's stacks, and the container of an automatic
  // deploy, which is no Swarm task.
  rule {
    source_labels = [
      "__meta_docker_container_label_com_docker_stack_namespace",
      "__meta_docker_container_name",
    ]
    separator = ";"
    regex     = "(" + sys.env("STACK") + "(-migrate|-publish|-monitoring)?;.*)|(;/" + sys.env("STACK") + "-automatic-deploy)"
    action    = "keep"
  }
  // stack, service and task from Swarm's labels; for the automatic
  // deploy's container, stack and service are set from its name.
  ...
}

loki.source.docker "containers" {
  host       = "unix:///var/run/docker.sock"
  targets    = discovery.relabel.environment.output
  forward_to = [loki.process.task.receiver]
}

loki.process "task" {
  // Moves the task from a label to structured metadata.
  stage.structured_metadata { values = { task = "" } }
  stage.label_drop { values = ["task"] }
  forward_to = [loki.write.loki.receiver]
}

loki.write "loki" {
  endpoint { url = "http://loki:3100/loki/api/v1/push" }
}
```

- Docker's label `com.docker.swarm.service.name` is
  `<stack>_<service>`; a relabel rule with a regex takes the part after
  the last underscore of the stack's prefix.
- A new container is seen only at discovery's next refresh, which is why
  the interval is five seconds and not the default minute. A container
  with no stored place is read from its start, so the wait loses nothing
  of a container that is still there.
- Alloy keeps how far it has read under `--storage.path`, which is why
  that folder is a volume. Its place is a timestamp in whole seconds, so
  after a restart it reads the last second again; Loki is expected to
  drop a line it already holds with the same time, labels and text.
  Criterion 15 is what shows whether that holds. If lines are doubled or
  lost there, that is a failing criterion: after three attempts, stop as
  "When implementation is stuck" says.
- The exact names of the `loki.process` stages, and whether a label must
  be dropped after it becomes structured metadata, are to be checked in
  Alloy's reference for v1.23.

**`deploy/monitoring`**

```bash
stack=nommie-$env_name
export STACK=$stack
LOKI_CONFIG_HASH=$(sha256sum loki-config.yaml | cut -c1-12)
ALLOY_CONFIG_HASH=$(sha256sum alloy-config.alloy | cut -c1-12)
export LOKI_CONFIG_HASH ALLOY_CONFIG_HASH

# up
images=$(docker stack config -c monitoring.yaml | sed -n 's/^ *image: //p')
for image in $images; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull --quiet "$image"
done
docker stack deploy --resolve-image never --prune --quiet --detach=true \
  -c monitoring.yaml "$stack-monitoring" >/dev/null

# logs
version=$(sed -n 's|^ *image: grafana/loki:||p' monitoring.yaml)
docker run --rm --network "$stack-monitoring_default" \
  "grafana/logcli:$version" --addr=http://loki:3100 query "$query" "$@"
```

- The wait of `up` can ask `docker service ls` for each service's
  replicas, as `wait_healthy` in `deploy/deploy` does: Swarm counts a
  task as running only once its health check passes. `deploy/deploy` is
  not to be sourced or changed; a few lines repeated here are fine.
- `logs` finds that monitoring is not running by the network's absence.
- `logcli` prints its own notices on standard error; leave them there,
  so that standard output is the lines alone.
- In the deployer, the command must be recognised before the loop that
  refuses unknown flags: when the first argument is `monitoring`, run
  `./monitoring` with the rest.

**Tests**

- `internal/stagingcheck/helpers_test.go` has `docker`, `mustDocker`,
  `deploy`, `repoRoot`, `backendTag`, `serviceTasks` and `getBody`;
  `deployerhelpers_test.go` has `runDeployer`, `tasksOfStack` and
  `requireSameTasks`. A helper that runs `deploy/monitoring` and one that
  asks Loki for the lines holding a marker (through
  `deploy/monitoring local logs '{stack=~".+"} |= "<marker>"'
  --output=jsonl --since=15m --limit=5000`) would serve most criteria.
  That query cannot return a stream with no `stack` label, which is why
  criterion 12 lists the streams instead:
  `docker run --rm --network nommie-local-monitoring_default
  grafana/logcli:<version> --addr=http://loki:3100 series '{}'`. If
  `logcli` refuses the empty selector, `series '{service=~".+"}'` beside
  `labels` (the label names, among which `service` and `stack` must be
  the only ones Alloy sets) shows the same.
- The tests leave local staging as they found it: two healthy backends on
  the tag they found, and monitoring stopped at the end of the run.
- For criterion 9, the test can create the config
  `nommie-local_deploy-lock` itself and remove it afterwards
  (`deploy/lock` shows its form).
- The part needs no Playwright and no pnpm on CI: the front end is built
  inside its image's build.

## Open questions

None. Every decision above is settled; decision 10 names the one result
that must be raised if it turns out badly.

## Tasks

- [ ] 1. Write `deploy/loki-config.yaml`, `deploy/alloy-config.alloy` and
      `deploy/monitoring.yaml`.
- [ ] 2. Write `deploy/monitoring`, and bring it up on local staging by
      hand until `up`, `logs` and `down` behave as the criteria say.
- [ ] 3. Add the command to `deploy/deployer` and the files to
      `deploy/Dockerfile.deployer.dockerignore`.
- [ ] 4. Add the part `--monitoring` to `scripts/test`, with its help
      text.
- [ ] 5. Extend `scripts/check-environments`.
- [ ] 6. Have the test engineer write the tests from the acceptance
      criteria; check its diff, then plant faults as `docs/testing.md`
      says (for example: drop the keep rule, make the task a label, add a
      port, remove `read_only`).
- [ ] 7. Add the CI job `monitoring`.
- [ ] 8. Measure each service's memory under the test part and set the
      limits.
- [ ] 9. Measure by hand, on local staging, whether the lines of the
      migration and publish jobs arrive and whether an old backend's
      shutdown lines arrive (decision 10). Raise it if the jobs' lines do
      not arrive at all.
- [ ] 10. Write `docs/monitoring.md` and the other document changes, and
      the two records in `docs/adr/`.
- [ ] 11. Update `docs/setup/monitoring-stream.md` so that it holds the
      present state and what comes next, and the handover's status line.
      The track must hold:
      - next: start monitoring on public staging, by a person
        (`deploy/monitoring staging up` from a checkout of `main`), then
        the proofs left for it: the real stack's logs arrive, labelled;
        how the machine sleeping shows in the logs; the size of
        `nommie-staging-monitoring_loki-data` after a week;
      - then the design of the Grafana unit, with what is agreed and
        rejected for it kept as the track has it now;
      - the open point of how an image update gets noticed, with the
        `compose` file name known as an option and why it was not taken
        here;
      - the results of tasks 8 and 9;
      - that the CI job `monitoring` is not a required check, to confirm
        in the ruleset after its first run.
- [ ] 12. Run `scripts/test`, `scripts/lint`, `scripts/test e2e` and
      `scripts/test e2e --monitoring`; then `scripts/generate` twice
      (the second must change nothing) and `scripts/vuln`.
- [ ] 13. Request the code review, giving this plan's path and the
      branch.

## Notes
