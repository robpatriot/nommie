# Monitoring

Monitoring keeps the logs of an environment's containers, so that they can
still be searched after those containers are gone. Two services run in a
stack of their own, `nommie-<environment>-monitoring`
(`deploy/monitoring.yaml`):

- **Alloy** reads the logs of the environment's containers through the
  host's Docker socket and sends them to Loki.
- **Loki** stores them on a volume and answers queries.

Monitoring is optional. No site deploy starts, waits for or checks it, and
it takes no deploy lock, so it can be started or stopped while a deploy
runs. The site runs the same without it, and production may run without it.
Nothing of it is reachable from outside the host: no port is published, and
Loki is reached only on monitoring's own network, which is why nothing signs
in to it.

## The command

| Command | What it does |
|---|---|
| `deploy/monitoring <environment> up` | Deploys the stack, or updates it to the checkout's files, pulling an image the host lacks; returns once Loki is ready. Run again with nothing changed, it replaces nothing |
| `deploy/monitoring <environment> down` | Removes the stack; the volumes, and so the logs, are kept |
| `deploy/monitoring <environment> logs <service>\|<LogQL> [flags]` | Prints lines from Loki, through `logcli query` in a throwaway container |

The deployer's image runs the same command, so it needs no checkout:

```
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  <registry>/nommie-deployer:<version> monitoring staging logs backend
```

Monitoring is updated only when `up` runs again: a change merged to `main`
changes nothing that runs until then.

## Reading logs

An argument that begins with `{` is a LogQL query, taken as written; any
other is a service's name. Every later argument goes to `logcli query`
unchanged. Its notices go to standard error, so standard output holds the
lines alone.

```
deploy/monitoring staging logs backend --since=1h
deploy/monitoring staging logs '{service="caddy"}' --limit=50
# one request across every service, by its trace id
deploy/monitoring staging logs '{stack="nommie-staging"} |= "<trace id>"'
# the backends' errors, parsed when queried
deploy/monitoring staging logs '{service="backend"} | json | level="ERROR"'
# one task's lines
deploy/monitoring staging logs '{service="backend"} | task="nommie-staging_backend.1.<id>"'
# one JSON object a line
deploy/monitoring staging logs backend --output=jsonl --include-common-labels
```

Without `--since` logcli looks back one hour, and without `--limit` it
prints 30 lines.

## What is kept

Alloy keeps the containers of the environment's stacks, `<stack>`,
`<stack>-migrate`, `<stack>-publish` and `<stack>-monitoring`, and the
container of an automatic deploy, `<stack>-automatic-deploy`, and drops
everything else the socket shows: one host may hold several environments.
The site check's short-lived container is not kept, since its output is in
the deploy's own log.

Each line carries two labels:

- `stack`: the stack's name, such as `nommie-staging` or
  `nommie-staging-migrate`;
- `service`: the service's name without the stack's, such as `backend`,
  `caddy`, `postgres`, `poller`, `fakeidp`, `migrate`, `publish`, `loki`,
  `alloy`, or `automatic-deploy`.

The Swarm task that wrote it, `task`, is structured metadata rather than a
label: every deploy makes new tasks, and as a label each would add a stream
to Loki's index for good. It is still returned with each line and can be
filtered on.

Lines are stored as written. The backends' lines are JSON, parsed when
queried (`| json`), so that no field name is fixed into the store.

Loki keeps 30 days, in every environment, set once in
`deploy/loki-config.yaml`, and removes by age alone: there is no limit on
the volume's size. The first time Alloy sees a container it reads that
container's log from its start; Loki refuses lines older than a week.

## What is missing

Alloy finds containers by listing the running ones every five seconds, so
a container that starts and exits between two looks is never read. The
migration and publish jobs run for under a second, and their lines do not
reach Loki. A failed job's log is printed by `deploy/deploy`, so for an
automatic deploy it is in Loki under `service="automatic-deploy"`; Docker
keeps the last few runs of each job, which `docker service logs
nommie-<environment>-migrate_migrate` shows.

The lines of running containers do arrive, through a rolling replacement of
the backends, the last lines of the old backends included, and through a
restart of Alloy.

## Who runs as root

Loki runs as its image's user, 10001. Alloy runs as root, since it holds the
host's Docker socket, and holding it amounts to root on the host, as for the
poller (`docs/staging.md`, "Who runs as root"). Both have a read-only root
filesystem, every capability dropped and a memory limit.

## Where the data is

The volumes `nommie-<environment>-monitoring_loki-data`, Loki's store, and
`nommie-<environment>-monitoring_alloy-data`, how far Alloy has read each
container's log. `down` keeps both. To remove the logs, after `down`:

```
docker volume rm nommie-<environment>-monitoring_loki-data \
  nommie-<environment>-monitoring_alloy-data
```

## Updating an image

The images are the stock `grafana/loki` and `grafana/alloy`, pinned by
version in `deploy/monitoring.yaml`. Dependabot does not read that file, so
they are updated by hand: change the version there, then run `up`. `logs`
runs `grafana/logcli` at the version of Loki's image, read from the same
file.
