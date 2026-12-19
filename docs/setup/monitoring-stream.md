# Monitoring: where it stands

Logs, metrics and dashboards, run in the worktree `metrics-monitoring`.
Logs into Loki are built: `docs/monitoring.md` describes them, and
`docs/future-ideas.md`, "Monitoring", holds what follows (Prometheus with
the Postgres exporter, then tracing, and the first alerts).

## Next

1. **Start monitoring on public staging, by a person:**
   `deploy/monitoring staging up` from a checkout of `main`. Then the
   proofs left for public staging:
   - the real stack's logs arrive, labelled by stack and service, with the
     task;
   - how the machine sleeping shows in the logs;
   - the size of `nommie-staging-monitoring_loki-data` after a week,
     recorded here in place of an estimate.
2. **Confirm that the CI job `monitoring` is not a required check** in the
   ruleset on `main`, after its first run.
3. **The design of the Grafana unit,** with what is agreed and rejected for
   it below.

## Agreed for Grafana

- **Purpose:** to see what public staging does day to day, and to learn the
  stack. Readiness for a load test is configured later, and alerts wait
  until there is a baseline to set them against.
- **Grafana is reached through Caddy on a hostname of its own,** signed in
  with Grafana's own Google sign-in: an OAuth client of its own, its secret
  a swarm secret, the password form off, one allowed email. No backend code.
  Grafana shares no network with Alloy, so the piece facing the internet is
  never one hop from the socket.

## Rejected, not to reopen without asking

- **A forwarder container** binding Grafana to loopback for an SSH tunnel:
  no more containers than needed.
- **Caddy admitting Grafana's callers by address:** it fails open. Docker
  Desktop shows every caller as its gateway, and on production it depends on
  the address check of step 12.
- **A client certificate for Grafana:** no sign-in from a new machine.
- **Grafana's password form exposed on its own.**

## Open points

- **How an update to Grafana, Loki or Alloy gets noticed.** Dependabot reads
  no image of `deploy/monitoring.yaml`: its Docker Compose support takes
  only files with `compose` in their name. Naming the stack file so is an
  option, not taken for logs because it would sit beside
  `deploy/compose.yaml` and `deploy/compose.dev.yaml`, which are run with
  `docker compose`, and pass for one of them. A Dockerfile per image holding
  only a `FROM` line was rejected: two images built and published that add
  nothing. Settle it in the Grafana unit, whose image faces the internet.
- **Retention:** 30 days in every environment, no limit on size. Revisit
  once the size on public staging after a week is known.
- **Later units:** Prometheus finding each backend, by Swarm's DNS name
  `tasks.backend` rather than the socket; and the Go metrics library,
  `prometheus/client_golang` or OpenTelemetry, with tracing in view.

## Found while building

- Swarm cannot publish a port on loopback alone, and on Linux Docker's rules
  pass by `ufw`.
- `docker stack deploy` ignores an option it does not support with only a
  warning; `security_opt` is one. Confirm hardening with `docker inspect`.
- This machine's Docker defaults to the `local` log driver. The stacks set
  `json-file`; the automatic deploy's container (`deploy/poll`) does not,
  and Alloy reads it through the API all the same.
- Tecnativa's socket proxy allows every path under `/containers` once
  containers are on, `archive` and `export` included.

## Measurements

On local staging, Docker Desktop, 2026-12-19:

- **Memory,** peak over a whole run of `scripts/test e2e --monitoring`:
  Loki 98 MiB (limit 512M), Alloy 61 MiB (limit 256M). Idle, about 50 MiB
  each.
- **`scripts/test e2e --monitoring`:** about 5m20s, staging's start
  included.
- **The jobs' lines:** none of four deploys' migration or publish lines
  reached Loki; they exit within a second, between Alloy's looks. The need
  is in `docs/future-ideas.md`, "Monitoring".
- **An old backend's last lines** across a forced replacement: every line
  Docker held arrived (68 of 68, 19 of 19).
- **Across a restart of Alloy:** 80 marked calls, each line once.
