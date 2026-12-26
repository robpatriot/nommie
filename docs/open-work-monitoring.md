# Open work: monitoring

What is agreed for monitoring and waiting to be built, then every idea not
agreed. An idea that is agreed moves under "Agreed". How monitoring works is
in `docs/monitoring.md`.

## Where monitoring stands

Monitoring is half built. All of it, Loki and Alloy as much as Grafana,
runs on local staging alone, and no public environment starts any of it
until the work under "Agreed" is done. A point about monitoring raised
meanwhile is added to this file, not fixed alone.

Grafana's purpose is to see what public staging does day to day, and to
learn the stack. Readiness for a load test is configured later, and alerts
wait until there is a baseline to set them against.

## Agreed

### Grafana on public environments

Grafana is reached through Caddy on a hostname of its own, signed in with
Grafana's own Google sign-in: an OAuth client of its own, its secret a swarm
secret, the password form off, one allowed email. No backend code. Local
staging rehearses all of it but what the design settles:

- whether Grafana uses its Google provider or the generic one it uses with
  the fake provider on local staging;
- the hostname, its DNS record and its certificate, in
  `deploy/grafana-site.public`, a comment alone until then;
- that name's `Strict-Transport-Security`, which the main site's does not
  cover, and whether Grafana's own content policy
  (`content_security_policy`) is turned on;
- the allowed email as a stored value of the environment, and the role
  rule built from it (on local staging it is written into
  `deploy/monitoring.local.yaml`);
- Grafana's client secret, which `deploy/scripts/monitoring` makes only for
  `local`.

Rejected, not to reopen without asking:

- A forwarder container binding Grafana to loopback for an SSH tunnel: no
  more containers than needed.
- Caddy admitting Grafana's callers by address: it fails open. Docker
  Desktop shows every caller as its gateway, and on production it depends
  on callers' real addresses arriving (`docs/operator-guide.md`, "Setting
  up").
- A client certificate for Grafana: no sign-in from a new machine.
- Grafana's password form exposed on its own.

### Securing monitoring before Grafana is public

Done with the work above, and before Grafana can be reached from the
internet:

- **Access to Loki.** Nothing signs in to it (`docs/monitoring.md`), so
  whatever shares a network with it may read, add and perhaps delete logs.
  The design settles what Grafana, Alloy and `deploy/scripts/monitoring
  logs` may each ask of it, how that is enforced, and whether its
  deletion API is turned off.
- **Networks with no way out.** Monitoring's `default` and `loki` networks
  become `internal`, as the site's data network is (ADR 0072), and
  `scripts/check-environments` requires it. To be proved first: that Loki
  and Alloy work with no way out, and that Grafana still reaches Google by
  the network it shares with Caddy. Docker never changes this on a network
  that exists, so an environment already running monitoring takes it down
  first.
- **Whether `default` stays attachable.** It is so only for
  `deploy/scripts/monitoring logs`.
- **Alloy's Docker socket.** Whether to build the filtered proxy described
  under "Future ideas" is decided here.
- **A limit on processes.** Each of monitoring's services gets one, as every
  service of the main stack has, and `scripts/check-environments` requires
  it. The limit counts threads, so what Loki, Alloy and Grafana use is
  measured before the numbers are chosen.

### A limit on the size of Loki's store

Loki keeps 30 days with no limit on size. Whether a limit on size is needed
as well is decided from the measurement `docs/monitoring.md` asks for under
"What is kept".

## Future ideas

Logs are the only observability: structured, one line per request,
carrying the trace id, and gathered by Alloy into Loki
(`docs/monitoring.md`).

- **External monitoring.** An uptime check and a receiver for a heartbeat from
  the nightly backup (`docs/deployment-host.md`), without which a backup that
  stops goes unnoticed. The uptime check would fetch the public version
  endpoint, since `/healthz` and `/readyz` are private behind Caddy.
- **Error reporting to a service** such as Sentry.
- **Metrics and dashboards,** part of learning how the system scales. The
  first load test is the natural point. In order, each working before the
  next: Prometheus with its default scrapes and the Postgres exporter;
  tracing, carrying the trace id into spans. Keep about six months of
  each, logs included. The first alerts: the backend's
  response time, and open streams growing faster than signed-in users,
  which points to streams that are not being closed.
  Prometheus would find each backend by Swarm's DNS name `tasks.backend`
  rather than through the Docker socket. The Go metrics library,
  `prometheus/client_golang` or OpenTelemetry, is chosen with tracing in
  view.
- Each of these is an optional container, so a fault in one never stops a
  deploy: production must run without them.
- **The logs of a deploy started by a person in Loki.** Alloy keeps the
  automatic deploy's container, whose log says how the deploy ended, and
  drops every container it does not know. A person's `up` runs in the
  container they start with `docker run --rm`, which has no name Alloy
  knows, or, given a version, in `nommie-<environment>-up`, which Alloy does
  not keep either. Keeping the latter needs only Alloy's rule; the former
  needs a name or label in the command a person types, which nothing
  enforces.
- **The migration and publish jobs' lines in Loki.** Alloy reads only
  containers it finds running, every five seconds, and the jobs exit within
  a second, so a successful run's lines are lost; a failed one's reach Loki
  only through an automatic deploy's own log. Whatever reads them must not
  slow a deploy or tie the site's stacks to monitoring.
- **A filtered proxy in front of the Docker socket,** for Alloy. Alloy only
  reads logs, but the socket amounts to root on the host. A proxy holding
  the socket would allow GET on `_ping`, `version`, `events`,
  `containers/json` and a container's `json` and `logs`, and refuse
  everything else, so that Alloy runs without root and without the socket.
  The filter must match whole paths: one that allows every path under
  `/containers` also lets through `archive` and `export`, which read files,
  secrets included, from any container. `wollomatic/socket-proxy` matches
  each method against an anchored pattern; Tecnativa's
  `docker-socket-proxy` matches by prefix, which is that trap.
