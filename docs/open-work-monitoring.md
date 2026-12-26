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

### Reaching Grafana on public environments

Grafana is not served to the internet. It is reached on the host's loopback
address, by a forwarder that runs only while in use, and from another
machine over WireGuard and SSH. Grafana's own sign-in would not protect it
from a flaw that works before signing in, and Grafana has had such flaws.
Swarm cannot publish a port on loopback alone, hence the forwarder.

The design settles:

- which sign-in Grafana keeps, if any; and if it keeps one, its provider,
  the allowed email as a stored value of the environment, and the client
  secret, which `deploy/scripts/monitoring` makes only for `local`;
- the command that starts and stops the forwarder, and the network by which
  it reaches Grafana;
- whether the network Grafana shares with Caddy goes or becomes `internal`,
  on local staging too. It is Grafana's one way out of Docker;
- what then becomes of `deploy/grafana-site.public`, what
  `docs/deployment.md` says of it, and record 63 in `docs/adr/`, all of
  which expect a public environment to serve Grafana.

Rejected, not to reopen without asking:

- Serving Grafana to the internet through Caddy, whatever its sign-in, for
  the reason above.
- A forwarder that runs all the time: no more containers than needed.
- Caddy admitting Grafana's callers by address: it fails open. Docker
  Desktop shows every caller as its gateway, and on production it depends
  on callers' real addresses arriving (`docs/operator-guide.md`, "Setting
  up").
- A client certificate for Grafana: no sign-in from a new machine.
- Grafana's password form exposed on its own.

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
  It waits until Alloy is to accept connections, as for traces
  (`docs/adr/0061-alloy-reads-logs-through-the-docker-socket.md`).
