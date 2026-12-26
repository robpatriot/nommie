# Monitoring

Monitoring keeps the logs of an environment's containers, so that they can
still be searched after those containers are gone. Three services run in a
stack of their own, `nommie-<environment>-monitoring`
(`deploy/monitoring.yaml`):

- **Alloy** reads the logs of the environment's containers through the
  host's Docker socket and sends them to Loki.
- **Loki** stores them on a volume and answers queries.
- **Grafana** shows them in a browser. Outside local staging it is defined
  with no replica.

Monitoring is not finished. It runs on local staging alone: no public
environment runs any of it, Loki and Alloy included, and none is to start
it until the work agreed in `docs/open-work-monitoring.md` is done.

Monitoring is optional: the site runs the same without it, no deploy touches
it, and production may run without it. It is updated only when `up` runs
again. `deploy/scripts/monitoring` says how it is started, stopped and read,
from a checkout or through the deployer; the stack file and the
configuration files carry the reasons for what they set. No port is
published, and nothing signs in to Loki: its networks are its guard
(`docs/adr/0074-loki-has-no-sign-in-and-its-networks-are-its-guard.md`).

## Reading logs

```
deploy/scripts/monitoring staging logs backend --since=1h
deploy/scripts/monitoring staging logs '{service="caddy"}' --limit=50
# one request across every service, by its trace id
deploy/scripts/monitoring staging logs '{stack="nommie-staging"} |= "<trace id>"'
# the backends' errors, parsed when queried
deploy/scripts/monitoring staging logs '{service="backend"} | json | level="ERROR"'
# one task's lines
deploy/scripts/monitoring staging logs '{service="backend"} | task="nommie-staging_backend.1.<id>"'
# one JSON object a line
deploy/scripts/monitoring staging logs backend --output=jsonl --include-common-labels
```

Without `--since` logcli looks back one hour, and without `--limit` it
prints 30 lines. `service` is the service's name without its stack's, or
`automatic-deploy`.

On local staging Grafana is at `https://grafana.localhost:8443`, and lets in
`admin@example.test` alone. Logs are read in Explore.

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

## What is missing

Alloy finds containers by listing the running ones every five seconds, so
a container that starts and exits between two looks is never read. The
migration and publish jobs run for under a second, and their lines do not
reach Loki. A failed job's log is printed by `deploy/scripts/deploy`, so for an
automatic deploy it is in Loki under `service="automatic-deploy"`; Docker
keeps the last few runs of each job, which `docker service logs
nommie-<environment>-migrate_migrate` shows.

## Removing the data

`down` keeps the volumes and Grafana's client secret. To remove the logs,
after `down`:

```
docker volume rm nommie-<environment>-monitoring_loki-data \
  nommie-<environment>-monitoring_alloy-data
```

and `nommie-<environment>-monitoring_grafana-data` likewise to start
Grafana afresh.
