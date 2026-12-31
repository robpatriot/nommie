# Monitoring

Monitoring keeps the logs of an environment's containers, so that they can
still be searched after those containers are gone, and metrics, which are so
far those of its own containers alone. Four containers run as a
Docker Compose project, `nommie-<environment>-monitoring`
(`deploy/monitoring.yaml`), beside the site's Swarm stacks:

- **Alloy** reads the logs of the environment's containers through the
  host's Docker socket and sends them to Loki.
- **Loki** stores them on a volume and answers queries.
- **Prometheus** asks Loki, Grafana and itself for their metrics every 30
  seconds and stores them on a volume. Alloy sends its own.
- **Grafana** shows logs and metrics in a browser.

Monitoring is optional: the site runs the same without it, no deploy touches
it, and production may run without it. It is updated only when `up` runs
again. The deployer's `monitoring` command starts, stops and reads it, and its
`--help` says how. For a public environment that is
`deployer monitoring staging up`, with the function of
`docs/operator-guide.md`. For local staging it is `just monitoring local up`,
which reads the files of the checkout, so a changed one is tried without
building an image. The Compose file and the configuration files carry the
reasons for what they set. Nothing signs in to
Loki or Prometheus: their networks are their guard
(`docs/adr/0074-loki-has-no-sign-in-and-its-networks-are-its-guard.md`).

## Opening Grafana

Grafana listens on the host's `127.0.0.1` alone, on a port for each
environment: 3000 for local staging, 3001 for public staging, 3002 for
production, 3003 for any other. From another machine it is reached through
an SSH tunnel:

```
ssh -L 3001:127.0.0.1:3001 <host>
```

and then `http://localhost:3001`. Keep the port the same at both ends, and use
the name `localhost`: Grafana redirects any other name to that address.

There is no sign-in. Whoever reaches the port may read every log and metric
and save dashboards, so any program on the host, or on the machine that holds
the tunnel, can. Why that is accepted, and what reopens it, is in
`docs/adr/0075-monitoring-runs-under-compose-with-grafana-on-the-hosts-loopback.md`.

Logs are read in Explore, and a metric can be queried there too, with
Prometheus chosen as the source. The dashboard **Monitoring** shows how the
four containers are doing.

## Dashboards

A dashboard that ships is a file, `deploy/grafana-dashboard-<name>.json`, the
same in every environment, and Grafana's pages cannot change it. One saved in
Grafana is in that environment's volume alone. To ship one, export it as
JSON, name its data source by the uid `prometheus` or `loki`, and add it
beside the one for monitoring in `deploy/monitoring.yaml`,
`internal/deployer/monitoring`, `deploy/Dockerfile.deployer.dockerignore` and
`scripts/check-environments`.

## Reading logs

```
deployer monitoring staging logs backend --since=1h
deployer monitoring staging logs '{service="caddy"}' --limit=50
# one request across every service, by its trace id
deployer monitoring staging logs '{stack="nommie-staging"} |= "<trace id>"'
# the backends' errors, parsed when queried
deployer monitoring staging logs '{service="backend"} | json | level="ERROR"'
# one task's lines
deployer monitoring staging logs '{service="backend"} | task="nommie-staging_backend.1.<id>"'
# one JSON object a line
deployer monitoring staging logs backend --output=jsonl --include-common-labels
```

Without `--since` logcli looks back one hour, and without `--limit` it
prints 30 lines. `service` is the service's name without its stack's, or
`automatic-deploy`.

## What is kept

Loki keeps 30 days, in every environment, set once in
`deploy/loki-config.yaml`, and removes by age alone: there is no limit on
the volume's size. The first time Alloy sees a container it reads that
container's log from its start; Loki refuses lines older than a week.

A week after monitoring is first started on a public environment, read the
size of its `nommie-<environment>-monitoring_loki-data` volume:

```
docker system df -v
```

If 30 days at that rate is more than the disk can spare, the retention needs
a decision (`docs/open-work-monitoring.md`).

Prometheus keeps 180 days or 10 GB, whichever comes first, set in
`deploy/monitoring.yaml`. The dashboard shows the size of its store. At the
start it held about 6,500 series, which at an assumed 1.5 bytes a sample is
some 5 GB in 180 days.

## What is missing

Alloy finds containers by listing the running ones every five seconds, so
a container that starts and exits between two looks is never read. The
migration and publish jobs run for under a second, and their lines do not
reach Loki. A failed job's log is printed by the deploy, so for an
automatic deploy it is in Loki under `service="automatic-deploy"`; Docker
keeps the last few runs of each job, which `docker service logs
nommie-<environment>-migrate_migrate` shows.

## When a container hangs

Docker starts a container again when it exits, but not when it runs and does
not answer. `docker ps` shows such a one as unhealthy, and `up` names it and
prints the end of its log, but leaves it. `down` and then `up` starts all
four afresh and keeps the logs and metrics.

## Removing the data

`down` keeps the volumes. To remove the logs,
after `down`:

```
docker volume rm nommie-<environment>-monitoring_loki-data \
  nommie-<environment>-monitoring_alloy-data
```

`nommie-<environment>-monitoring_prometheus-data` likewise for the metrics,
and `nommie-<environment>-monitoring_grafana-data` to start Grafana afresh.
