# Monitoring under Compose, with Grafana on the host's loopback

## Goal

Make Grafana usable on every environment, public ones included, without
serving it to the internet. Loki, Alloy and Grafana become regular containers
of one Docker Compose project. Grafana always runs with the other two, its
port is published on the host's `127.0.0.1` alone, it has no sign-in, and it
is reached from another machine through an SSH tunnel. Everything that existed
to serve Grafana through Caddy goes. The site itself stays on Swarm.

When this unit is merged, monitoring may be started on a public environment.

## Acceptance criteria

"The command" is `deploy/scripts/monitoring`. "The project" is the Compose
project `nommie-<environment>-monitoring`.

Starting and stopping

1. `<environment> up` starts three containers, Loki, Alloy and Grafana, and
   exits 0 only once Loki and Grafana are healthy and Alloy is ready. Right
   after it, Loki answers a query and Grafana's `/api/health` answers 200 with
   its database `ok`.
2. A second `up` with nothing changed leaves the same three containers, by id.
3. When the contents of one configuration file change, the next `up` replaces
   the container that reads it and no other. The files are
   `loki-config.yaml`, `alloy-config.alloy`, `grafana.ini` and
   `grafana-datasources.yaml`; Grafana reads the last two.
4. `down` removes the project's containers and networks and keeps its three
   volumes, so that a line logged before is found after the next `up`. `down`
   with nothing running exits 0.
5. When a container does not become ready in time, `up` exits 1 and prints
   the end of that container's log on standard error.
6. `up`, `down` and `logs` work the same through the deployer's image as from
   a checkout. The deployer's container has the Docker socket and no other
   mount.
7. Usage errors exit 2 and change nothing, as they do before this unit.
8. With monitoring down, the site answers as it does with monitoring up.
   `up` and `down` create, change and remove no Swarm stack, service, secret,
   config or network.

Reaching Grafana

9. On local staging Grafana answers at `http://localhost:3000`. The only
   published port of the project is Grafana's, bound to `127.0.0.1` and to no
   other address.
10. The host's port is 3000 for `local`, 3001 for `staging`, 3002 for
    `production` and 3003 for any other environment.
11. A visitor with no cookie and no credentials can list Loki's labels, run a
    log query and create a dashboard through Grafana's API, and cannot add a
    data source (403).
12. A request whose `Host` is not `localhost` is redirected to Grafana's own
    address, whatever its path, and gets no data. The container's health check
    still passes.
13. A `POST` to Loki's `delete` or `push` path through Grafana's data source
    proxy is refused with 403, and Loki then holds no deletion request.
14. Grafana has one data source, Loki, which its pages cannot edit.
15. `https://grafana.localhost:8443` is not served. Caddy is on the edge
    network alone, and so is the fake provider; no stack file of the site
    names a network for Grafana, and no deploy makes one. A network
    `nommie-<environment>-grafana` left on a host from before does not fail
    this.

Logs

16. The logs of the site's Swarm services, its jobs' stacks and the automatic
    deploy's container reach Loki with the labels `stack`, `service` and
    `task` they have before this unit.
17. The logs of Loki, Alloy and Grafana reach Loki too, with
    `stack="nommie-<environment>-monitoring"` and `service` one of `loki`,
    `alloy` and `grafana`. They have no `task`.
18. No line of a container outside the environment's stacks, its project and
    its automatic deploy arrives. A project of another environment on the same
    host is outside.
19. `logs` behaves as before: lines alone on standard output, logcli's
    notices on standard error; exit 1 and "not running" when no Loki container
    runs; logcli's own error when Loki runs and does not answer.

What keeps it contained

20. Loki and Alloy have no default route. Loki is on two networks, one with
    Alloy alone and one with Grafana alone, both internal. Grafana is on that
    second one and on one of its own.
21. Loki and Grafana do not run as root. Alloy runs as root, named in the
    file. All three drop every capability, and have the limits they have now:
    memory 512M, 256M and 512M, processes 200, 200 and 500 (Loki, Alloy,
    Grafana). Their logs are `json-file`, 10m by 3 files. The only bind mount
    is the Docker socket, in Alloy.
22. All three have the restart policy `unless-stopped`.
23. `scripts/check-environments` fails, naming the service or network at
    fault, when `monitoring.yaml` does not render; when a service lacks
    `cap_drop: [ALL]` or a limit on memory or processes; when a service is on
    other networks than criterion 20 lists; when either of Loki's networks is
    not internal; when a published port is not bound to `127.0.0.1`, or a
    service other than Grafana publishes one; or when, rendered for
    production, it holds the word staging.

## Decisions

- **All of monitoring runs under Docker Compose, as one project for each
  environment. ADR (new record).** Swarm cannot publish a port on loopback
  alone, which is the way in chosen for Grafana. Grafana alone as a regular
  container would leave monitoring run in two ways, and tie one container to
  Swarm's overlay networks, which may not be ready when Docker starts it
  after a reboot. Swarm's strengths, several hosts and updates without
  downtime, do nothing for monitoring on one host. Rejected:
  - *A forwarder container beside a Swarm Grafana:* one more container, and
    monitoring's networks would have to admit it.
  - *Swarm publishing Grafana's port behind a firewall:* it fails open, and
    Docker's own rules go around common firewalls.
  - *An SSH tunnel to the container's private address:* the address changes at
    each restart, and Docker Desktop does not route to it.
  - *Grafana alone under Compose:* above.
- **Grafana always runs.** It opens at once, shares its start and stop with
  the rest, and can send alerts later.
- **Grafana has no sign-in: whoever reaches it is an Editor, on local staging
  too. ADR (same new record).** From outside the host the only way in is SSH,
  by key. An account that can use Docker on the host is root there and reads
  every log already. An Editor searches logs and saves dashboards; the
  settings and the data source are files, so nobody needs to be an Admin.
  The cost, accepted for a host with one user who controls all that runs on
  it: any program on the host, or on the machine that holds the tunnel, can
  use Grafana. Host users who are not trusted, or a second user, reopen this.
  Rejected:
  - *Google sign-in:* a client, a stored secret and an allowed email to keep
    for each environment, for little behind SSH.
  - *A password:* one more secret, for as little.
  - *Serving Grafana to the internet, whatever its sign-in:* Grafana has had
    flaws that work before signing in.
- **Grafana is tied to the name `localhost`** (`domain` and
  `enforce_domain`), so that a page of another site cannot reach it under a
  name of its own that resolves to 127.0.0.1. Nothing is built against a page
  that posts to it: Grafana was seen to refuse the writes a browser sends
  without asking first, and its Loki proxy to refuse `delete` and `push`.
  Criterion 13 holds the second.
- **Grafana keeps a way out to the internet.** It matters only once Grafana
  is taken over. On Docker Desktop, turning off the bridge's address
  translation did not close it.
- **The containers' root filesystems are writable.** Compose refuses to write
  a config into a read-only container unless it is a file bind-mounted from
  the host, and the deployer's files are in its own container. Rejected:
  *copying the files to a volume first*, as the deploy does for Caddy, which
  is more script for little gain: for Alloy, which holds the Docker socket,
  almost none.
- **Configuration reaches the containers through Compose's `configs`, each
  from an environment variable the command fills from the file.** Compose
  does not notice a changed config by itself: it was seen to keep the old
  container. So each service carries a label with the hash of its files, and a
  changed label replaces it.
- **One port for each environment, the same at both ends of the tunnel**
  (criterion 10), so that two environments on one host do not collide and a
  tunnel does not collide with local staging's Grafana.
- **Loki's guard changes in kind. ADR, amends record 74.** Its networks stay
  `internal`, but "not attachable" does not exist for a bridge network: a
  container started by hand can join one. Only an account that holds the
  host's Docker can do that, and it reaches Loki anyway. On a Linux host a
  program on the host can also reach Loki's address on the bridge directly.
  Both are accepted for the reason Grafana's lack of sign-in is. That Loki
  refuses to be stopped or written to through Grafana is not claimed beyond
  criterion 13.
- **Monitoring stays apart from site deploys. ADR, amends record 60:** a
  Compose project, not a stack. Its rule and its reason stand.
- **Caddy shares no network with Grafana. ADR, amends record 72.** The site
  loses the network `nommie-<environment>-grafana`, and the record what it
  says of Grafana.
- **ADR, amends record 71:** it names Grafana as an example of another public
  name. Only the example goes.
- **The fake provider's `-client` flag goes,** with its tests and its
  paragraph in `docs/sign-in.md`: Grafana was its only user. `fakeidp.New`
  then takes one client, and the tests of several go too.
- **A hung container is not replaced.** Swarm did that. Compose restarts only
  one that exits. `up` reports a container that runs but is not healthy, by
  criterion 5, and leaves it: it never forces a replacement. The remedy, which
  `docs/monitoring.md` gives, is `down` and then `up`.
- **Nothing in the code handles the Swarm stack this replaces.** No public
  environment ran it. What local staging holds of it is removed by hand
  (Tasks).
- **Public environments may start monitoring once this is merged.** The one
  agreed item left, a limit on Loki's store, is decided from a week's
  measurement on a public environment, so it cannot come first.

## Affected

### Binding

- The command's interface: `<environment> up|down|logs`, its exit codes and
  its `logs` arguments do not change. It reads no stored value and no secret,
  and takes no deploy lock.
- Names: the project `nommie-<environment>-monitoring`; the services `loki`,
  `alloy`, `grafana`; the volumes
  `nommie-<environment>-monitoring_{loki,alloy,grafana}-data`.
- The labels in Loki (criteria 16 and 17), Loki's retention, and the versions
  in `deploy/Dockerfile.upstream`.
- No site deploy starts, waits for or checks monitoring.
- The Compose plugin in the deployer's image comes from the `docker:*-cli`
  image it already takes `docker` from.

### Suggested shape

A trial ran Loki, Alloy and Grafana in this shape on Docker 29.10 and Compose
5.8 on Docker Desktop, with Compose itself in a container that held only the
socket. All were healthy in 18 seconds, the site's logs arrived, and the
label of the fingerprint replaced only its own service. The trial set
`mem_limit` and `pids_limit`; `deploy.resources.limits`, below, was not tried.

- `deploy/monitoring.yaml` becomes a Compose file:
  - `configs:` with `environment: LOKI_CONFIG` and the like; a label such as
    `nommie.config: ${LOKI_CONFIG_HASH:?}` on each service;
    `restart: unless-stopped`; no `read_only` and no tmpfs.
  - Limits as `deploy.resources.limits` (`memory`, `pids`), which lets
    `scripts/check-environments` keep reading the paths it reads now.
  - Networks `default` (Loki, Alloy) and `loki` (Loki, Grafana), both
    `internal: true`, and `grafana` (Grafana alone), which is not: Docker
    publishes no port from an internal network.
  - Grafana: `ports: ["127.0.0.1:${GRAFANA_PORT:?}:3000"]` and
    `GF_SERVER_ROOT_URL: http://localhost:${GRAFANA_PORT}/`. Its health check
    asks `http://localhost:3000`, since `enforce_domain` redirects
    `127.0.0.1`. `enforce_domain` does not compare the port.
  - Alloy keeps its health check, `user: "0:0"` and the socket.
- `deploy/grafana.ini`: add `domain = localhost` and `enforce_domain = true`;
  `[auth.anonymous]` with `enabled = true` and `org_role = Editor`. Keep the
  login form and basic sign-in off and no first admin. Remove
  `cookie_secure` and the log filter, whose reasons were https and the
  allowed email, and correct the comments.
- `deploy/alloy-config.alloy`: keep a container when its Swarm stack is one
  of the environment's, its label `com.docker.compose.project` is
  `<STACK>-monitoring`, or its name is the automatic deploy's. Take `stack`
  from the project and `service` from `com.docker.compose.service` for
  monitoring's own.
- `deploy/scripts/monitoring`:
  - `up` is `docker compose -p <project> -f monitoring.yaml up --detach
    --wait --wait-timeout 180 --remove-orphans`, which also pulls what is
    missing. On failure it prints the logs of the containers that are not
    healthy.
  - `down` is `docker compose -p <project> down`, which needs no file.
  - `logs` finds Loki's running container by its labels
    `com.docker.compose.project` and `com.docker.compose.service`, and
    otherwise stays as it is.
  - The Swarm check, the waiting on replicas, the network, the secret and
    `GRAFANA_REPLICAS` go.
- `deploy/Dockerfile.deployer`: copy
  `/usr/local/libexec/docker/cli-plugins/docker-compose` to the same path. It
  adds about 34 MB.
- Deleted: `deploy/monitoring.local.yaml`, `deploy/grafana-site.local`,
  `deploy/grafana-site.public`, and their lines in
  `deploy/Dockerfile.deployer.dockerignore`.
- `deploy/Caddyfile`: the `import grafana-site` and its comment.
  `deploy/scripts/deploy`: the making of the Grafana network, `grafana-site`
  in `reload_caddy`, and the header. `deploy/scripts/down` and
  `scripts/staging`: what they say of the network, and in `reset` the block
  that removes it.
- `deploy/stack.yaml`: Caddy's `grafana` network and its definition.
  `deploy/stack.local.yaml`: the fake provider's `-client` and its second
  network. A deploy of this replaces Caddy once, as any change to its
  definition does.
- `cmd/fakeidp/main.go`: the flag `-client`. `internal/fakeidp`: `New` takes
  one `Client`, and its callers follow
  (`internal/auth/site_integration_test.go`).
- `scripts/check-environments`: monitoring is rendered with `docker compose
  config`, and checked as criterion 23 says. It no longer asks monitoring for
  `read_only`. `networks_are` loses `grafana` from the main stacks' lists.
- Tests:
  - `internal/stagingcheck/monitoring*_test.go`: containers found by
    Compose's labels, not Swarm's; the sign-in tests, the dormant-Grafana
    tests and the 502 test go; new ones follow the criteria.
    `networks_test.go`: Caddy's and the fake provider's networks.
  - `internal/deployscripts`: `networks_down_test.go`,
    `networks_deploy_test.go`, `networks_checkenvironments_test.go`,
    `fakedocker_test.go` (`caddyFiles`), `caddyreload_test.go`,
    `down_test.go` and `upstream_test.go`, which renders `monitoring.yaml`
    with `docker stack config`.
  - `internal/stagingcheck/publicheaders_test.go`, of the ordinary staging
    check, mounts `deploy/grafana-site.public` into Caddy: that line goes.
  - `cmd/fakeidp/clients_test.go` and `internal/fakeidp/clients_test.go`: the
    cases of several clients go. A case that holds for one client, such as a
    refused id, secret or return address, stays unless `main_test.go` or
    another test of the package has it.
- `.github/workflows/ci.yml` needs no change if the runner's Compose accepts
  `configs` from the environment. The `monitoring` job runs on `main` alone,
  so a pull request does not show it: before relying on it, check the version
  the `ubuntu-24.04` image lists against the one from which Compose's
  documentation says `configs` takes `environment` (2.23.1, to be confirmed
  there). If the runner's is older, raise it.

### Documents

- `docs/monitoring.md`: what runs and how; the tunnel,
  `ssh -L 3001:127.0.0.1:3001 <host>` and then `http://localhost:3001`; the
  ports; that whoever reaches the port is let in; what to do when a container
  hangs. Remove that monitoring is unfinished and local only.
- `docs/deployment-host.md`: Docker 28 or later on the host, since an earlier
  one lets machines on the same network reach a port published on loopback;
  and what the document says of monitoring's services and Swarm's networks.
- `docs/deployment.md`: Grafana in "local staging as anyone, and to its
  Grafana as an Admin", and its row in the table of networks.
- `docs/sign-in.md`, `docs/architecture.md`, `docs/testing.md`,
  `docs/test-speed.md`: what they say of Grafana's client and monitoring's
  stack.
- `docs/open-work-monitoring.md`: remove "Reaching Grafana on public
  environments", keeping in the new record what it rejected; "Where
  monitoring stands" says that monitoring may run in public, and that
  starting it on public staging and measuring Loki's store after a week come
  next. Correct the ideas that rest on Swarm: Prometheus reaching
  `tasks.backend` needs a network of the site's that regular containers may
  join.

## Open questions

None.

## Tasks

- [ ] Before changing anything, look for what the Swarm stack left on this
      machine: the stack, network, secret and volumes named
      `nommie-local-monitoring*`, and the network `nommie-local-grafana`. Ask
      before removing any of it: the volumes may hold dashboards. A stack that
      still runs is taken down with the command as it is on `main`.
- [ ] The Compose file, the command, Grafana's and Alloy's configuration, and
      the deployer's image.
- [ ] Remove Grafana from Caddy, the site's stacks, the deploy, `down`,
      `scripts/staging` and the fake provider.
- [ ] `scripts/check-environments`.
- [ ] Tests, as `docs/testing.md` says under "Who writes the tests".
- [ ] `scripts/lint`, `scripts/test backend`, then `scripts/vuln` and
      `scripts/generate --check`.
- [ ] `scripts/test e2e` once, since the unit changes `deploy/`, and
      `scripts/test e2e --monitoring`, which that run leaves out.
- [ ] Records: the new one (the next free number), and the amendments to 60,
      71, 72 and 74.
- [ ] Documents.
- [ ] `code-reviewer`, with this plan's path and the branch.
- [ ] In the summary for review, say what is done by hand after the merge:
      remove the unused network `nommie-<environment>-grafana` from each
      public host once its Caddy has been replaced; start monitoring on public
      staging; then, from another machine on the host's network, see that
      Grafana's port refuses a connection, and after a reboot of the host that
      all three containers run. Neither could be tried on Docker Desktop.

## Notes
