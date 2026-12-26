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

Monitoring is optional. No site deploy starts, waits for or checks it, and
it takes no deploy lock, so it can be started or stopped while a deploy
runs. The site runs the same without it, and production may run without it.
No port is published. Nothing signs in to Loki: its networks are its guard
("Networks", below). Grafana is reached through the site's
Caddy and signs in through an identity provider.

## The command

| Command | What it does |
|---|---|
| `deploy/scripts/monitoring <environment> up` | Makes the network shared with Caddy and, on local staging, Grafana's client secret, when missing; deploys the stack, or updates it to the checkout's files, pulling an image the host lacks; returns once Loki, Alloy and, where it runs, Grafana are ready. Run again with nothing changed, it replaces nothing |
| `deploy/scripts/monitoring <environment> down` | Removes the stack; the volumes, and so the logs and Grafana's database, are kept, and so are the shared network and the secret |
| `deploy/scripts/monitoring <environment> logs <service>\|<LogQL> [flags]` | Prints lines from Loki, through `logcli query` in a throwaway container that shares the network of Loki's |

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
prints 30 lines.

## Grafana

On local staging Grafana is at `https://grafana.localhost:8443`, behind the
site's Caddy (`deploy/grafana-site.local`). While monitoring is down that
address answers 502 and the site is untouched.

It signs in through the site's fake identity provider, which serves Grafana
as a client of its own (`docs/sign-in.md`). One email is let in, as Admin:
`admin@example.test`, the site's admin on local staging. Any other email is
refused and gets no account. The password form, basic auth and anonymous
access are off, and no first admin is made. Grafana's login name is the
provider's subject, not the email, and its `settings` logger writes only
warnings, since at level info it lists every setting, the allowed email
among them: so Grafana's own lines hold no email.

Loki is its one data source, uid `loki`, set from
`deploy/grafana-datasources.yaml` and not editable in Grafana. Logs are read
in Explore. Grafana asks nothing of the internet: usage reports, update
checks, news, Gravatar, the plugin catalogue, external snapshots and public
dashboards are off (`deploy/grafana.ini`).

What is the same everywhere is in `deploy/grafana.ini`; the address and
the sign-in are in the environment's file of differences,
`deploy/monitoring.local.yaml`, which `deploy/scripts/monitoring` adds for
`local` alone, with one replica.

### Networks

| Network | Who is on it |
|---|---|
| `nommie-<environment>-monitoring_default` | Loki, Alloy |
| `nommie-<environment>-monitoring_loki` | Loki, Grafana |
| `nommie-<environment>-grafana` | Grafana, the site's Caddy and, on local staging, the fake provider |

The first two are `internal`, so Loki and Alloy have no way out of Docker,
and neither is attachable, so no other container can join them.
`scripts/check-environments` holds all of this
(`docs/adr/0074-loki-has-no-sign-in-and-its-networks-are-its-guard.md`).
Docker never changes whether a network that exists is internal or
attachable, and does not say so: a change of either takes a `down` before
the `up`.

Grafana shares no network with Alloy, so the piece facing users is never one
hop from the Docker socket, nor with Postgres or the backends.

`nommie-<environment>-grafana` belongs to neither stack:
`deploy/scripts/deploy` and `deploy/scripts/monitoring up` each make it when it
is missing, so either stack is started and removed without the other.
`scripts/staging reset` removes it unless monitoring runs; on a public
environment nothing removes it.

### The client secret

On local staging Grafana's client secret is the swarm secret
`nommie-local-monitoring_grafana_client_secret`, with the throwaway value
the fake provider is given in `deploy/stack.local.yaml`. `up` makes it when
it is missing. Nothing removes it; to do so by hand, after `down`:

```
docker secret rm nommie-local-monitoring_grafana_client_secret
```

## What is kept

Alloy keeps the containers of the environment's stacks, `<stack>`,
`<stack>-migrate`, `<stack>-publish` and `<stack>-monitoring`, and the
container of an automatic deploy, `<stack>-automatic-deploy`, and drops
everything else the socket shows: one host may hold several environments.
The site check's short-lived container is not kept, since its output is in
the deploy's own log.

The stacks log with Docker's `json-file` driver, where Docker's default on
a host may be `local`. The automatic deploy's container sets none, and
Alloy reads it through the API all the same.

Each line carries two labels:

- `stack`: the stack's name, such as `nommie-staging` or
  `nommie-staging-migrate`;
- `service`: the service's name without the stack's, such as `backend`,
  `caddy`, `postgres`, `poller`, `fakeidp`, `migrate`, `publish`, `loki`,
  `alloy`, `grafana`, or `automatic-deploy`.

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

The lines of running containers do arrive, through a rolling replacement of
the backends, the last lines of the old backends included, and through a
restart of Alloy.

## Who runs as root

Loki runs as its image's user, 10001, and Grafana as its image's, 472.
Alloy runs as root, since it holds the host's Docker socket, and holding it
amounts to root on the host, as for the poller (`docs/deployment.md`, "Who
runs as root"). All three have a read-only root filesystem, every
capability dropped, a memory limit and a limit on processes, which counts
threads: 200, and 500 for Grafana, which uses up to 181. Grafana writes only to its volume
and to a `tmpfs` at `/tmp`.

## Where the data is

The volumes `nommie-<environment>-monitoring_loki-data`, Loki's store,
`nommie-<environment>-monitoring_alloy-data`, how far Alloy has read each
container's log, and `nommie-<environment>-monitoring_grafana-data`,
Grafana's database: its users and any dashboard made by hand. `down` keeps
all three. To remove the logs, after `down`:

```
docker volume rm nommie-<environment>-monitoring_loki-data \
  nommie-<environment>-monitoring_alloy-data
```

and `nommie-<environment>-monitoring_grafana-data` likewise to start
Grafana afresh.

## Updating an image

The images are the stock `grafana/loki`, `grafana/alloy` and
`grafana/grafana`, named in `deploy/Dockerfile.upstream`, as is the
`grafana/logcli` that `logs` runs, at Loki's version. Grafana's is the full
image: the `-slim` tags lack the Loki plugin, and the `-distroless` ones the
shell its entrypoint and health check need. Dependabot proposes updates; once
one is merged, run `up`.
