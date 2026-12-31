# Deployment

How the site runs as production runs it: Caddy, the backends and Postgres as
a Docker Swarm stack, from the production images. Every environment is one
such stack:

- **Local staging**, stack `nommie-local`, serves `https://localhost:8443`
  on the development machine and signs in through the fake identity
  provider. CI runs it on every change.
- **A public environment** serves a real name on port 443 with a Let's
  Encrypt certificate and signs in through Google. It is deployed by a
  person, or, with polling on, deploys each new version by itself. Public
  staging, stack `nommie-staging`, is one, on the development machine, and
  is down while that machine is off or asleep. Production is another, on a
  host of its own.

What a host must provide for any of these is in `docs/deployment-host.md`.
Every task on a public environment, with what to type, is in
`docs/operator-guide.md`. This document is how every environment is built
and deployed. What a public environment adds is described where it is done:
its values in `deploy/public.env.example`, the deployer in
`cmd/deployer` (its `--help` lists the commands), polling in `internal/deployer/poller`, and
publishing in `scripts/publish-images` and `scripts/publish-version`.

Each script's header says what it does and how it is run; the stack files,
`deploy/Caddyfile` and the Dockerfiles carry the reasons for what they set.

## Local staging

`just staging` builds the images from the working tree and deploys them;
`just staging-down` keeps the data and `just staging-reset` removes it. Each
runs the deployer's image, as a host does, so a change to a file of `deploy/`
counts once the image is built again. It needs a swarm, kept to the host, and
prints the command that makes one when there is none. There is one local
staging for the machine: its stack name and ports are fixed, so whichever
checkout runs `up` replaces what was deployed, and a worktree has none of its
own.

The fake provider signs in anyone, and a Swarm service cannot publish a port
on loopback alone, so another machine on the same network can sign in to
local staging as anyone. Its data must
therefore stay throwaway: real data goes only where sign-in is real. No
router may forward ports 8443 or 8091.

## The locks

- **The deploy lock** lets one deploy at a time change an environment,
  however it is started. One left by a deploy killed
  outright never expires, since no age shows that a deploy is over: it is
  cleared by hand, once nothing is deploying.
- **The run lock** lets one user at a time have local staging, across many
  deploys (`scripts/staging-run-lock`). It frees itself. A container does not
  see it: a deploy made with the deployer during an end-to-end run is stopped
  only by the deploy lock.

## The files

The main stack is `deploy/postgres.yaml` and `deploy/stack.yaml`, with what
does not differ between environments, and one file of differences:
`stack.local.yaml` for `local`, and `stack.public.yaml` for any other name.
Postgres has a file of its own so that a deploy can update it alone. So a new
public environment needs only its values and its secrets.
`scripts/check-environments` fails when local staging and the public file
differ in anything not on its list.

The migration and the publish step are stacks of their own, because a stack
deploy runs every job in the stack again beside every service's update
(`docs/adr/0036-a-script-orders-a-deploy-each-one-shot-step-a-stack.md`).

## Secrets

Every credential is a swarm secret named `<stack>_<name>`, read as a file. A
secret cannot be changed in place: it is removed and made again while
nothing uses it.

| Secret | Read by |
|---|---|
| `database_owner_password` | Postgres, which sets it for its superuser `nommie` only when its volume is new, so a new one is also set in the database; the migration step |
| `database_password` | the backends and the migration step, which sets it for the restricted role `nommie_app` on every run |
| `google_client_secret` | the backends |
| `cloudflare_api_token` | Caddy |

`nommie` is the superuser of the whole database server, which the Postgres
image creates; `docs/adr/0044-the-backend-connects-as-a-restricted-role.md`
says why there is no third account between it and `nommie_app`. A connection
from inside Postgres's container signs in as any role with no password, by
rules the image writes when the volume is first set up, and the deploy uses
that to read the schema record and store its report.

## The images

`scripts/build-images` says which images there are, how each is tagged and
what it refuses to build. Dependabot updates the outside images and Caddy;
Caddy's plugins, and the libraries `deploy/Dockerfile.caddy` replaces, are
updated by hand.

No script deletes images: both stagings and every checkout share the
machine's Docker, so none can tell which images another still needs. Remove
the unused ones by hand while no build or deploy is running, or images
built but not yet deployed go too:

```
docker image ls --filter 'reference=nommie-*' --filter 'reference=ghcr.io/robpatriot/nommie-*' \
  --format '{{.Repository}}:{{.Tag}}' | xargs docker image rm
```

Docker refuses each image a container holds, running or stopped, so what
the stacks run and what Swarm keeps as their history stays, and the command
exits non-zero.

## A deploy

The comment of `internal/deployer/deploy` lists the steps. In short: everything is
checked before anything changes; then Postgres alone, the migration, the
backends and Caddy, and the page last. In a rollback, to a commit older than
the one running, the page goes before the backends, so that no page is newer
than the backend that answers it.

- **Before an automatic deploy, the new version's own deployer says whether
  the environment has the stored values and secrets it needs**
  (`check`). If not, the poller holds the environment and
  records nothing, so the version is deployed once that is put right and
  `resume` is run.
- A step that fails ends the deploy. Swarm rolls back an update that fails,
  and the deploy waits for that before it reports the failure.
- **A rollback of Caddy can take over a minute with the site down:** Swarm
  sometimes waits a fixed minute for a task it never places, Caddy's ports
  being in host mode.
- **The last check does not prove that the site is reachable from outside.**
  It asks on the host's own address, since many home routers do not pass a
  request for their own outside address back in.
- A page loaded before a deploy still names its own build's files, so they
  stay for thirty days after the build is replaced.
- As it ends, a deploy that held the lock writes a report, which the admin
  page shows. It is of the last deploy, not of now, except that a hold by
  the poller shows with it while it lasts. One killed outright writes
  none, and the report before it stays, with its time.

Caddy's files are not in its image. The deploy copies them into Caddy's
volume and has the running Caddy reload them, which drops no connection.
Caddy starts from the set last loaded, which is why the DNS values are written
into the files and not into Caddy's environment: one started with new settings
would meet a set that cannot read them.

## Networks

Each service shares a network only with those it works with:

| Network | Who is on it |
|---|---|
| `nommie-<environment>_default`, the data network | Postgres, the backends, the migration; it has no way out |
| `nommie-<environment>_edge` | Caddy, the backends and, on local staging, the fake provider |
| `nommie-<environment>_poller` | the poller |
| `nommie-<environment>-publish_default` | the publish step; it has no way out |

`scripts/check-environments` holds the list, and
`docs/adr/0072-each-service-shares-a-network-only-with-those-it-works-with.md`
the reasons. Docker never changes whether a network that exists is internal
or attachable: a change of either takes a take-down.

## Callers' addresses

The backends believe Caddy about a caller's address (`docs/api.md`, "Whose
address"). `TRUSTED_PROXIES` is the range of the edge network, which each
deploy reads from Docker, since a take-down followed by a deploy may change
it.

Docker Desktop hides callers' addresses: every caller reaches the backends
from Docker's gateway, so on both stagings all callers share one rate
limit. On public staging that is 300 calls and then 50 a second, and ten
sign-in requests and then one every six seconds. A sign-in makes two, so
about five people can sign in at once. They also share the 100 streams one
address may have open on each backend, two for each open tab.

## What a container may do

Each service of the main stack, and each job, has a read-only root
filesystem, only the capabilities it needs, and limits on memory and
processes, set and explained in its stack file.

- **Whatever holds the host's Docker socket is root on the host,** whoever
  its user is: the deployer, the poller and Alloy. Their limits keep a fault
  from exhausting the host and do not contain them. No proxy filters the
  deployer's and the poller's calls: they must create services and
  containers, and whoever can do that can mount the host's disk. Neither
  listens on any port.
- **`docker stack deploy` ignores an option it does not support,** such as
  `security_opt`, with only a warning: confirm a container's settings with
  `docker inspect`, as the staging check does.

### When a service reaches its memory limit

The kernel ends a process inside that container and nothing outside it.
Where the host has swap, Docker lets a container use as much swap again as
its limit, so it slows down before that.

- **A backend:** Swarm starts another. Calls in progress fail and pages
  reconnect. Games are in the database, and an AI's turn is taken up again
  by the next server to start or by a page's stream (`internal/aiturns`).
- **Caddy:** Swarm starts another, which reads the set `current` names. Every
  connection drops and the site is away for some seconds.
- **Postgres:** normally the process of the connection that used the most
  is ended. Postgres then ends every other connection, recovers from its log
  and serves again, all in the same container. Calls fail for some seconds;
  no move that was committed is lost.
- **The poller:** either the `docker` command it is running is ended, and the
  look that failed is logged and followed by the next, or the poller itself
  is, and Swarm starts another. One ended while it holds the environment's lock
  leaves it taken, until the deployer's `unlock`. A deploy it started goes on,
  in a container of its own.
- **A job:** it fails, and the deploy stops there. A failed migration leaves
  the backends as they were, and a failed publish step the page before.

## What a deploy refuses

The migration only goes forward, so after a rollback the schema is still the
newer one. A deploy is refused, with nothing changed, unless the schema it
leaves serves both the backend running and the target
(`internal/deployer/schema`). Each image carries which earlier versions its
schema serves, found by `scripts/schema-record` as it was built, and the
database keeps the record of the newest build migrated into it. Nothing
overrides a refusal: the way out is a version the schema serves or, before
go-live, a new database.

- Builds are compared by commit time, and one of uncommitted work carries its
  base commit's. After editing the first migration, or removing from the
  schema, without committing it, reset local staging by hand.
- `scripts/test e2e --release` leaves local staging with the record of a
  scratch commit dated 2030 that serves every version, so no deploy there is
  refused until `scripts/staging reset`.

## A new database before go-live

While the schema is edited in place before go-live, a goose migration that
has already run is not run again, so a deploy of a changed schema needs a
new database. Caddy's volume `<stack>_caddy-data` is kept: it holds the
certificate, and Let's Encrypt limits how often one is issued for a name.
