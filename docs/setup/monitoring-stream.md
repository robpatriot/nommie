# Monitoring: where it stands

Logs, metrics and dashboards, run in the worktree `metrics-monitoring`.
Logs into Loki are built, and Grafana on local staging, signing in through
the fake provider: `docs/monitoring.md` describes them, and
`docs/future-ideas.md`, "Monitoring", holds what follows (Prometheus with
the Postgres exporter, then tracing, and the first alerts).

## Next

1. **The size of `nommie-staging-monitoring_loki-data`** on or after 26
   December 2026, a week after monitoring started on public staging
   (`docker system df -v`). If it is more than the disk can spare over 30
   days, raise retention.
2. **The design of Grafana on public environments,** the second of the two
   Grafana units. Local staging rehearses all of it but what is listed
   here, which the unit settles:
   - a Google OAuth client of Grafana's own, and whether Grafana uses its
     Google provider or the generic one it uses with the fake provider on
     local staging;
   - the hostname, its DNS record and its certificate, in
     `deploy/grafana-site.public`, a comment alone until then;
   - the allowed email as a stored value of the environment, and the role
     rule built from it (on local staging it is written into
     `deploy/monitoring.local.yaml`);
   - Grafana's client secret, which `deploy/monitoring` makes only for
     `local`;
   - the image-update open point below.

## Agreed for Grafana

- **Purpose:** to see what public staging does day to day, and to learn the
  stack. Readiness for a load test is configured later, and alerts wait
  until there is a baseline to set them against.
- **Grafana is reached through Caddy on a hostname of its own,** signed in
  with Grafana's own Google sign-in: an OAuth client of its own, its secret
  a swarm secret, the password form off, one allowed email. No backend code.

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
  nothing. Settle it in the public Grafana unit, whose image faces the
  internet.
- **Retention:** 30 days in every environment, no limit on size, until
  the size check above says otherwise.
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
  Grafana 265 MiB (limit 512M), Loki 98 MiB (limit 512M), Alloy 57 MiB
  (limit 256M). Idle, Grafana about 250 MiB, Loki and Alloy about 50 MiB
  each.
- **`scripts/test e2e --monitoring`:** about 10m20s, staging's start
  included; the Go tests 578 s. The longest: the lines across `down` and
  `up` 52 s, `scripts/staging reset` under monitoring 48 s, the stranger's
  stack 38 s, the site down and up under Grafana 37 s, monitoring with no
  site 32 s.
- **The jobs' lines:** none of four deploys' migration or publish lines
  reached Loki; they exit within a second, between Alloy's looks. The need
  is in `docs/future-ideas.md`, "Monitoring".
- **An old backend's last lines** across a forced replacement: every line
  Docker held arrived (68 of 68, 19 of 19).
- **Across a restart of Alloy:** 80 marked calls, each line once.
