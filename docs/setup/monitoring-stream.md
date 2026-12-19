# Monitoring: where it stands

Logs, metrics and dashboards, run in the worktree `metrics-monitoring`.
Nothing is built: today the only observability is D-50's, structured logs
kept by Docker. The "Monitoring" section of `docs/future-ideas.md` holds the
outline: the order (Alloy gathering logs into Loki, then Prometheus with the
Postgres exporter, then tracing), each piece an optional container that never
stops a deploy, and the first alerts.

Next: the design session of the first unit, logs into Loki. Building
monitoring changes D-50, which says logs are the only observability.

## Agreed in discussion

- **Purpose:** to see what public staging does day to day, and to learn the
  stack. Readiness for a load test is configured later. So staging may keep
  far less than the six months `future-ideas.md` names, and alerts wait
  until there is a baseline to set them against.
- **Alloy reads logs through the Docker socket,** mounted directly. The
  socket amounts to root on the host, which is accepted, as for the poller;
  comment the mount as the poller's is. A filtered proxy in front of it is a
  future idea (`future-ideas.md`).
- **Grafana is reached through Caddy on a hostname of its own,** signed in
  with Grafana's own Google sign-in: an OAuth client of its own, its secret
  a swarm secret, the password form off, one allowed email. No backend code.
  Grafana shares no network with Alloy, so the piece facing the internet is
  never one hop from the socket. The design says how an update to Grafana,
  Loki or Alloy gets noticed: Dependabot covers no image in the stack files.

## Rejected, not to reopen without asking

- **Alloy reading `/var/lib/docker/containers` by a bind mount.** On Docker
  Desktop the folder is empty: a bind mount takes the path from WSL, not from
  Docker's VM, so public staging would get nothing. The mount takes in the
  mounts beneath it by default, so it would also expose every container's
  swarm secrets and configs, kept under `<container>/mounts/secrets`. The
  path also depends on how the host's Docker is set up.
- **A forwarder container** binding Grafana to loopback for an SSH tunnel:
  no more containers than needed.
- **Caddy admitting Grafana's callers by address:** it fails open. Docker
  Desktop shows every caller as its gateway, and on production it depends on
  the address check of step 12.
- **A client certificate for Grafana:** no sign-in from a new machine.
- **Grafana's password form exposed on its own.**

## Found while discussing

- Swarm cannot publish a port on loopback alone, and on Linux Docker's rules
  pass by `ufw`.
- `docker stack deploy` ignores an option it does not support with only a
  warning; `security_opt` is one. Confirm hardening with `docker inspect`.
- Swarm labels every task's container with
  `com.docker.swarm.service.name`, `com.docker.swarm.task.name` and
  `com.docker.stack.namespace`.
- This machine's Docker defaults to the `local` log driver. The stacks set
  `json-file`; the automatic deploy's container (`deploy/poll`) does not.
- Tecnativa's socket proxy allows every path under `/containers` once
  containers are on, `archive` and `export` included.

## Open points

- **How the monitoring stack is deployed.** A leaning, not agreed: a stack
  of its own in each environment with a command of its own, never run by
  `deploy/deploy`.
- **Retention and disk on staging,** which is the development machine's
  disk.
- **To prove on public staging:** every service's logs arrive labelled by
  service and task; a rolling update of the backends loses and doubles no
  line; Alloy resumes where it stopped after a restart; the hardening
  applied; the main stack deploys with monitoring stopped; how the machine
  sleeping shows.
- **Later units:** Prometheus finding each backend, by Swarm's DNS name
  `tasks.backend` rather than the socket; and the Go metrics library,
  `prometheus/client_golang` or OpenTelemetry, with tracing in view.
