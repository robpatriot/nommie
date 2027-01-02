# Open work: monitoring

What is agreed for monitoring and waiting to be built, then every idea not
agreed. An idea that is agreed moves under "Agreed". How monitoring works is
in `docs/monitoring.md`.

## Where monitoring stands

Monitoring has been started on local and public staging. Production waits
until the site has run well there for a while without it. Two checks are
made when it starts there, since Docker Desktop can show neither:

- From another machine on the host's network, Grafana's port refuses a
  connection.
- After a reboot of the host, all four containers run.

Grafana's purpose is to see what public staging does day to day, and to
learn the stack. Readiness for a load test is configured later.

## Agreed

### Metrics of the backend and Postgres

What comes next. The backend is to serve metrics that only it knows, such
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

### Limits on the stores

Once public staging has run monitoring for a week, two things are decided
from the sizes of its stores, read as "What is kept" in `docs/monitoring.md`
says: whether Loki needs a limit on size as well as on age, and whether 180
days of metrics fit in Prometheus's 10 GB.

## Future ideas

- **External monitoring.** An uptime check and a receiver for a heartbeat from
  the nightly backup (`docs/deployment-host.md`), without which a backup that
  stops goes unnoticed. The uptime check would fetch the public version
  endpoint, since `/healthz` and `/readyz` are private behind Caddy.
- **Error reporting to a service** such as Sentry.
- **Tracing and the first alerts,** part of learning how the system scales.
  The first load test is the natural point. Tracing carries the trace id
  into spans. Keep about six months of traces and logs, as of metrics. Alerts
  wait for a baseline to set them against. The first: the backend's response
  time, and open streams growing faster than signed-in users, which points to
  streams that are not being closed.
- **Metrics of the host, the containers and Caddy.** The host's, disk space
  and the age of the last backup among them, mean little on Docker Desktop,
  so they wait for monitoring on production.
- **The logs of a deploy started by a person in Loki.** Alloy keeps the
  automatic deploy's container, whose log says how the deploy ended, and
  drops every container it does not know. A person's `up` runs in the
  container they start with `docker run --rm`, which has no name Alloy
  knows, or, given a version, in `nommie-<environment>-up`, which Alloy does
  not keep either. Keeping the latter needs only Alloy's rule; the former
  needs a name or label in the command a person types, which nothing
  enforces.
- **The migration and publish jobs' lines in Loki,** which are lost for the
  reason under "What is missing" in `docs/monitoring.md`. Whatever reads them
  must not slow a deploy or tie the site's stacks to monitoring.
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
