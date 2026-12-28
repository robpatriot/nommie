# Open work: monitoring

What is agreed for monitoring and waiting to be built, then every idea not
agreed. An idea that is agreed moves under "Agreed". How monitoring works is
in `docs/monitoring.md`.

## Where monitoring stands

Monitoring may run on any environment, public ones included, and has been
started on local staging alone. What comes next is done by hand, on public
staging first:

1. See that the host's Docker is version 28 or later
   (`docs/deployment-host.md`).
2. Once a deploy has replaced Caddy, remove the network
   `nommie-<environment>-grafana`, which nothing uses.
3. Start monitoring (`docs/monitoring.md`).
4. From another machine on the host's network, see that Grafana's port
   refuses a connection.
5. Reboot the host, and see that all four containers run. Docker Desktop
   can show neither this nor the refusal.
6. A week later, measure Loki's store, which decides its limit, under
   "Agreed", and read the size of Prometheus's store from the dashboard: at
   that rate, do 180 days fit in its 10 GB?

Grafana's purpose is to see what public staging does day to day, and to
learn the stack. Readiness for a load test is configured later, and alerts
wait until there is a baseline to set them against.

## Agreed

### Metrics of the backend and Postgres

What comes next. Prometheus runs, and collects from monitoring's own
containers alone. The backend is to serve metrics that only it knows, such
as open streams, response times and its database pool, and Postgres's are to
come from an exporter. It can be built and tested on local staging.

Two points are open:

- **The network.** Prometheus would find each backend by Swarm's DNS name
  `tasks.backend` rather than through the Docker socket. Monitoring's
  containers are not on Swarm, so that needs a network of the site's which
  they may join. No network of the site is attachable, and
  `docs/adr/0072-each-service-shares-a-network-only-with-those-it-works-with.md`
  rules out sharing one with monitoring.
- **The Go metrics library,** `prometheus/client_golang` or OpenTelemetry,
  chosen with tracing in view.

### A limit on the size of Loki's store

Loki keeps 30 days with no limit on size. Whether a limit on size is needed
as well is decided from the measurement `docs/monitoring.md` asks for under
"What is kept".

## Future ideas

- **External monitoring.** An uptime check and a receiver for a heartbeat from
  the nightly backup (`docs/deployment-host.md`), without which a backup that
  stops goes unnoticed. The uptime check would fetch the public version
  endpoint, since `/healthz` and `/readyz` are private behind Caddy.
- **Error reporting to a service** such as Sentry.
- **Tracing and the first alerts,** part of learning how the system scales.
  The first load test is the natural point. Tracing carries the trace id
  into spans. Keep about six months of traces and logs, as of metrics. The
  first alerts: the backend's response time, and open streams growing faster
  than signed-in users, which points to streams that are not being closed.
- **Metrics of the host, the containers and Caddy.** The host's, disk space
  and the age of the last backup among them, mean little on Docker Desktop,
  so they wait for a public environment.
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
  It waits until Alloy is to accept connections, as for traces. Until then
  only Loki and Prometheus share a network with Alloy, and the proxy would
  be a third-party image holding the same socket, which the poller holds
  directly in any case.
