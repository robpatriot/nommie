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
`docs/operator-guide.md`. This document is how it works.

## Commands

On a host the deployer runs every command (below). The scripts in a
checkout serve local staging, CI and emergencies.

| Command | What it does |
|---|---|
| `just staging` (`scripts/staging up`) | Builds the images from the working tree, makes local staging's secrets if they are missing, and deploys local staging |
| `just staging-down` | Removes local staging's stacks with `deploy/scripts/down`; the data and the secrets are kept |
| `just staging-reset` | `down`, then removes the data and the secrets, the record of the last deploy and the name `nommie-deployer:local`, and the network shared with Grafana unless monitoring runs |
| `just build-images` (`scripts/build-images`) | Builds the images alone; `--public` under the published names |
| the deployer, `nommie-deployer:<environment> <command> <environment>` | `up` deploys its own commit's images, or with a version hands over to that version's deployer; `down` takes the site down; and it runs `status`, `values`, `resume`, `unlock`, `poll` and `monitoring`. It needs nothing on the host but Docker |
| `deploy/scripts/down <environment>` | Removes the environment's stacks, keeping its data, secrets, values and images |
| `IMAGE_TAG=<tag> deploy/scripts/deploy <environment>` | Deploys images already on Docker's host |
| `status <environment>`, of the deployer or in `deploy/scripts/` | Says where the environment stands: what runs, what was last deployed, whether it is held or polls, how the last automatic deploy ended, the registry and the number of backends, whether every secret exists, and each stored value with what the next deploy changes in it; it changes nothing |
| `status`, `values`, `resume`, `lock`, `down` and `poll` in `deploy/scripts/` | What the deployer's commands run, from a checkout |
| `deploy/scripts/monitoring <environment> up\|down\|logs` | Starts, stops or reads the environment's monitoring, which no deploy touches (`docs/monitoring.md`) |
| `scripts/publish-images <commit>`, `scripts/publish-version <version>` | Publish a commit's images, and add a version to them; run by CI |
| `scripts/test e2e` | Resets local staging, starts it with two backends and runs the end-to-end tests: `--deploy` the staging check alone, `--browser` the browser test alone; `--release`, named alone, deploys versions; `--publishing`, named alone, tests the publishing scripts and starts no staging (`docs/testing.md`) |
| `scripts/check-environments` | Checks that the stacks differ only where they may; `scripts/lint` runs it |
| `scripts/check-removals [base]` | Checks that the queries of the highest full version, or of the base named, compile against the schema; `scripts/lint` runs it |
| `scripts/fetch-release-tag` | Fetches the tag of origin's highest full version alone, for the check above; CI runs it before the lint |

`BACKEND_REPLICAS` sets the number of backends for `up`,
`deploy/scripts/deploy` and the deployer, one when unset.

Every environment needs a swarm, kept to its host. `scripts/staging up`
refuses to start without one and prints the command:

```
docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
```

There is one local staging for the machine. Its stack name and ports are
fixed, so whichever checkout runs `up` replaces what was deployed, and a
worktree has none of its own.

## The lock

One deploy at a time changes an environment. Its lock is the swarm's config
`nommie-<environment>_deploy-lock`: the swarm refuses a second config of one
name, so every way of deploying, from a checkout, from the deployer or from
another machine, meets the same lock. A deploy takes it once its arguments
are checked and releases it however it ends, short of being killed
outright. Another deploy to that environment is refused, naming what holds
the lock and since when. `scripts/staging down` and `reset`,
`deploy/scripts/resume` and `deploy/scripts/values set` take it too;
`scripts/staging up` only once its build is done. A lock that cannot be taken
for another reason, such as no swarm, is reported with Docker's own message.

A deploy killed outright, or a host that lost power, leaves the lock. It
never expires by itself, since no age shows that a deploy is over: it is
cleared by hand, once nothing is deploying.

## Where each setting comes from

A public environment takes every setting from one of four places. The
first two are kept on the host and set by whoever runs the site; the other
two come with the version deployed.

| Source | What it holds | How it changes | The site meanwhile |
|---|---|---|---|
| The values: the swarm's config `nommie-<environment>_values` | The `SITE_` variables of `deploy/public.env.example`: the site's name and DNS record, the Google client's id, the admin, the allowlist, and how the environment is deployed | `values set`, then a deploy, which applies them ([The files](#the-files)) | Stays up, but for a change of the name or the DNS record (below) |
| The secrets: `nommie-<environment>_<name>` | The four credentials ([Secrets](#secrets)) | The stacks taken down, the secret made again, a deploy | Down, about a minute |
| The repository, at the version deployed | Everything alike in every environment, written in the stack files and `deploy/Caddyfile`: the database's address and roles, the backend's port and trusted proxies, Google's issuer, Caddy's routes | A new version | As in any deploy |
| The deploy itself | The image tags and the registry, the stack's name, the poller's replicas from `SITE_DEPLOYS`, and the labels `status` reads, listed at the head of `deploy/stack.yaml` | Nothing: they follow from the version and the environment named | — |

A changed value replaces only the services that read it:

- The allowlist, the admin and the client's id reach the backends alone,
  which are replaced one at a time, a new one healthy before an old one
  stops. Open games reconnect at once.
- `SITE_DEPLOYS`, `SITE_ACCEPTS` and `SITE_POLL_INTERVAL` reach the poller alone.
- The name and the DNS record reach Caddy, whose update stops the old task
  before it starts the new one, since the two cannot hold the host's ports
  at once: the site is down for a few seconds.

The stack files are filled in by the Docker command that deploys them, from
its own environment; it cannot read the swarm's config. So a plain
`docker stack deploy` of them is refused for a missing variable: the
deployer, or `deploy/scripts/deploy` in a checkout, fills in the values and
the last group, and runs the migration and the publish step around the main
stack (below).

`status` shows the settings in one place, beside what runs: each stored
value, as `<in effect> -> <stored>` when the next deploy changes it (the
allowlist as a count, with the entries added and removed), whether each
secret exists, and the registry and the number of backends the deploy
worked out. `values show` prints the stored values whole.

## The files

`deploy/stack.yaml` defines `postgres`, `backend`, `caddy` and `poller` once,
with everything that does not differ between environments. One file of
differences is added to it, chosen by the environment's name:

| Environment | File of differences | Values |
|---|---|---|
| `local` | `stack.local.yaml`: the address, the fake provider's settings, port 8443, the `fakeidp` service, which serves Grafana as a second client, and a raised sign-in burst (`SIGN_IN_BURST`) for the browser tests' sign-ins at once | none |
| any other name | `stack.public.yaml`: the address, Google's settings, the allowlist, the admin, the DNS record, ports 80 and 443 | stored in the swarm |

So a new public environment needs only its values and its secrets. The
values are `SITE_` variables, listed with made-up values in
`deploy/public.env.example`. They are not committed, since the repository
is public and they hold the site's name and personal emails. They are
stored as the swarm's config `nommie-<environment>_values`, so that every
way of deploying reads the one copy; they show nothing new, since the same
values are in the backend service's settings. `deploy/<environment>.env` is
ignored by git, for a copy being edited.

`deploy/scripts/values set` refuses a faulty file, naming every fault and
keeping what was stored; its header lists the rules. The allowlist must be
written even when empty, since empty lets anyone sign up. A value is taken
literally and nothing in it is ever run.

A deploy to a public environment reads only the stored values: it unsets
every `SITE_` variable first, and is refused when none are stored or one is
faulty. The stack files read nothing else from the environment that
development sets, so `.env` never reaches a stack.

The migration and the publish step are stacks of their own,
`<stack>-migrate` and `<stack>-publish`, from `migrate.yaml` and
`publish.yaml`. Local staging adds `migrate.local.yaml`, which only the
staging check uses, to point the migration at a database that does not
exist.

`scripts/check-environments` renders local staging and the public file with
the same settings and fails on any difference not on its list. It also
fails when the public stacks, rendered as production with the example's
values, hold the word `staging`, and when the public file renders with a
value unset. It needs no daemon or swarm.

## Secrets

Every credential is a swarm secret named `<stack>_<name>`. A container reads
it as a file under `/run/secrets/`, so `docker inspect` shows none. A
secret cannot be changed in place: it is removed and made again while
nothing uses it.

| Secret | Read by |
|---|---|
| `database_owner_password` | Postgres, which sets it for the owner `nommie` only when its volume is new, so a new one is also set in the database; the migration step |
| `database_password` | the backends and the migration step, which sets it for the restricted role `nommie_app` on every run |
| `google_client_secret` | the backends |
| `cloudflare_api_token` | Caddy |

The backends connect as `nommie_app`, which reads and writes rows and
nothing else (`docs/architecture.md`). Only the migration step connects as
the owner.

`scripts/staging up` makes local staging's secrets when they are missing,
with fixed throwaway values: the owner's password `nommie-local`, the
restricted role's `nommie-local-app`, the client secret
`nommie-local-secret` (the fake provider takes the same as a flag), and a
token of forty `a`s, since Caddy's DNS plugin does not start without one
that is well formed. `down` keeps them, since the data it keeps was made
with them. `reset` removes them.

## Caddy's image

`nommie-caddy` is Caddy with two plugins: the Cloudflare DNS provider, for
the DNS challenge, and dynamic DNS, which keeps the site's record on the
connection's address. `deploy/Dockerfile.caddy` pins every version; update
them by hand, since Dependabot does not cover it. The image is tagged with
the first twelve characters of the file's SHA-256, not the commit, so a
deploy replaces Caddy, dropping every connection, only when the image or
Caddy's environment changed. CI keeps it in its cache.

The Caddyfile and the two files it imports are not in the image. Each
deploy copies them into Caddy's volume, `caddy-config` at `/etc/caddy`, and
has the running Caddy reload them, which drops no connection. Each set sits
in a folder named after a hash of its contents, and `/etc/caddy/current`
names the set last loaded. Caddy starts from that set, or, on a new volume,
from an empty configuration that serves nothing until the first deploy's
reload. Every file in the volume is root's, and Caddy only reads them.
Caddy's admin endpoint is on `localhost:2019` in its own network namespace,
which only a process in its container, the deploy's `docker exec`, reaches.

The imports differ by environment. `deploy/dynamic-dns.public` holds the
dynamic DNS block, imported into the global options; local staging's
`deploy/dynamic-dns.local` is a comment alone, so it never changes the real
record. Grafana's site comes from `deploy/grafana-site.local`, or
`deploy/grafana-site.public`, a comment alone until a public environment
serves Grafana. Caddy serves HTTP/1.1 and HTTP/2 only, so it advertises no
HTTP/3 on a UDP port no stack publishes.

## The images

`scripts/build-images` builds the images from Dockerfiles in `deploy/`:

| Image | Holds |
|---|---|
| `nommie-backend` | The server, the migration runner and `cmd/healthcheck`, on a base with no shell, as a non-root user. Never the fake provider |
| `nommie-frontend` | The front end's build, made inside the image's build, and the publish step |
| `nommie-deployer` | The commit's `deploy/` folder, with bash, curl and the Docker command |
| `nommie-fakeidp` | The fake identity provider |
| `nommie-caddy` | Caddy and its plugins (above) |

The backend's image carries `nommie.commit-time`, its commit's committer
time in seconds since 1970, which a deploy compares to find a rollback; a
`-dirty-` build carries its base commit's. The deployer holds the whole tag
it was built with, in `/deploy/built-from`, and no file of values or
development secret, whatever the checkout holds. Each image carries the
label `org.opencontainers.image.source`, which links a published package to
the repository; it is written in each Dockerfile, so that Caddy's tag
changes with it.

Local staging runs them under these names. A public environment runs them
under the registry's prefix, written once in `deploy/registry`:
`ghcr.io/robpatriot/nommie-backend`, and so on. The fake provider is never
published. The two names keep a local build from passing for a published
image while the registry is down, since one machine holds both stagings.
`deploy/scripts/deploy` looks for every image, the deployer's included, before
it changes anything, and pulls nothing.

All but Caddy are tagged with the full commit, and the tag is the last line
`scripts/build-images` prints. An image whose tag is already on the machine
is not built again: a new build of the same commit could only differ from
what ran. A checkout with uncommitted changes or untracked files is refused
unless `--allow-dirty` is given, which tags the images
`<commit>-dirty-<UTC time>`; the server reports that tag as its commit at
`GET /api/version` (`docs/api.md`). So no image claims a commit it was not
built from, and each dirty build has a name of its own, without which Swarm
would not update a service. `scripts/staging up` passes it. No image is
tagged `latest`. The Go, Node and pnpm versions come from `go.mod`, `.nvmrc`
and `web/package.json`.

The images are built at once, from the list in `deploy/images.hcl`. The two
Go builds share BuildKit caches of modules and compiled packages, as do all
checkouts on the machine, so a rebuild after a small change takes seconds.
`docker builder prune` clears them with the rest of the build cache.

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

`IMAGE_TAG=<tag> deploy/scripts/deploy <environment>` deploys images already on
Docker's host and stops non-zero at the first step that fails. It runs
wherever the Docker command reaches the daemon: on the host, in the
deployer's container with the host's socket, or on another machine with
`DOCKER_HOST`. Swarm's tasks are judged settled by the daemon's clock, not
the script's.

0. Render every stack and look for every secret and image, changing
   nothing, and name each one missing.
1. Make the network `nommie-<environment>-grafana`, which Caddy shares with
   Grafana, when it is missing, and on a first deploy the main stack, so
   that Postgres and the network exist; the backends restart until the
   migration has run. A deploy does nothing else for monitoring.
2. Wait until Postgres is healthy.
3. Run the migration job and read its result.
4. Deploy the main stack and wait until every service runs as many tasks of
   its new spec as it has replicas, each for at least five seconds, with no
   update under way.
   - Every service rolls back an update that fails: Swarm restores its
     definition from before the deploy, the backends starting a new task
     before stopping an old one, as in an update. The deploy waits for the
     rollback, up to 120 seconds from when it first sees one
     (`ROLLBACK_TIMEOUT`), holding the lock, then fails naming each service
     rolled back or still rolling back.
   - A rollback of Caddy can take over a minute with the site down: Swarm
     sometimes waits a fixed minute for a task it never places, Caddy's
     ports being in host mode.
   - An update or rollback that Swarm pauses fails the deploy at once,
     naming the service and the state, unless another service is still
     rolling back.
   - Once the stack has converged, Caddy's files are copied into its volume
     through its one running container, unless that set is there already,
     and Caddy reloads them. When Caddy accepts the set, `current` names it
     and every other set is removed. When it refuses, it goes on serving
     the set before; the deploy removes the set it copied and fails, naming
     Caddy with Caddy's own error. A deploy by a person is then held, since
     its update of the main stack has set the label (below).
   - Before Caddy's files, the deploy names its deployer image
     `nommie-deployer:<environment>` on the host and replaces the config
     `nommie-<environment>_deployed` with `<UTC time> <version> <tag>`
     (below). A later step that fails leaves both: the backends run the
     tag.
5. Run the publish job and read its result.
6. Ask for the page and a signed-out `GetMe` through Caddy, at the site's
   name and port but on the host's own address, for up to 180 seconds: on a
   first deploy Caddy waits for the DNS challenge. Many home routers do not
   pass a request for their own outside address back in, so being
   reachable from outside is checked by hand. `GetMe` is sent with no
   compatibility number and no session, and must answer with the API's own
   error, whichever refusal it is: its detail, `nommie.v1.ErrorDetail`, is written only by
   a backend, so the answer is known to come from one. The certificate is
   verified unless the address is on `localhost`. The request is made from
   a container of the deployer's image on the host's network
   (`deploy/scripts/ask-site`), so that `127.0.0.1` is the daemon's host
   wherever the deploy runs.
7. Where the environment polls, wait up to 60 seconds for the poller to
   run. Step 4 passes over the poller, so that one that does not start never
   keeps the front end from being published; this step then fails, with the
   site on the new version. A poller whose update Swarm rolled back or
   paused fails it at once: the poller restored runs the version before.

A step that fails ends the deploy, and no later step runs.

A rollback swaps steps 4 and 5: the front end is published before the
backends are replaced, so that no page is newer than the backend that
answers it. A deploy is a rollback when the target backend image's
`nommie.commit-time` is lower than that of the image the backend service
runs (`deploy/scripts/order`); equal times, or a missing one, give the ordinary
order. It reads the service, not the site, so it works when the site is
down, and needs no git history: `main` is linear and only GitHub commits to
it, by squash, so time order is commit order. The migration still runs
first, so that one that fails leaves everything as it was; an older
migration step changes nothing in a newer schema, since the migration
library passes over migrations it does not know.

The one-shot steps are stacks of their own because a stack deploy runs
every job in the stack again beside every service's update: a job in the
main stack would run during the backends' update, not before or after it
(`docs/adr/0036-a-script-orders-a-deploy-each-one-shot-step-a-stack.md`).
A job, or the wait of step 4, that has not finished in 120 seconds has
failed. A failed migration leaves the backends as they were.

Backends are updated one at a time, a new one started and healthy before an
old one stops. Each has fifteen seconds to stop, above the server's own ten.

The publish step, `deploy/scripts/publish`, puts the new assets in the volume
Caddy serves before it replaces `index.html`, so no page names a file not yet
there or half written. A page loaded before the deploy still names its own
build's files, so they stay for thirty days after the build is replaced.

### The deploy's report

As it ends, if it held the lock, every deploy writes its report, whether it
succeeded or failed, and whoever started it: how it ended, its exit
code, who started it (`manual` or `automatic`), the tag and the version it
deployed, and what `deploy/scripts/status` then prints. The admin page
shows it (`docs/admin.md`, "The deploys"). It replaces the one row of the
table `deploy_report`, through `psql` run in Postgres's own container with
`docker exec`, as the restricted role `nommie_app`: the image lets a
connection from inside the container sign in as any role with no password
(`local all all trust`, written when the volume is first set up), so the
deployer needs no client and no secret. Each value is a `psql` variable,
never part of the statement. The report is printed to the deploy's log
too, each line marked `report:`, so an automatic deploy's reaches Loki
with its container's log. There the emails of `SITE_ADMIN_EMAIL` and
`SITE_ALLOWED_EMAILS` are masked, `alex.smith@example.com` as
`a***@example.com`; a `*@domain` entry is kept.

The lock is released before the report is written: the report may take
longer than the 10 seconds `docker stop` allows before it kills the
deploy, and a lock left held never expires. A second `INT` or `TERM` while
the deploy ends is ignored. Storing the report never changes how the
deploy ends: a report that cannot be stored (no running Postgres, `psql`
failing, or `REPORT_TIMEOUT`, 30 seconds, passed) is logged, and the exit
code is as it would have been. `status` has the same limit and gives the
registry 15 of those seconds (`REGISTRY_TIMEOUT`), past which `highest:`
reads `unknown`. A deploy that ends before it holds the lock writes
nothing, and one killed outright writes nothing: the row keeps the report
before it, with its time.

## What Caddy serves

`deploy/Caddyfile` serves every environment; its address comes from the
Caddy service's `SITE_ADDRESS`.

- `/api/*` goes to the backends by the service's name, unbuffered so a
  stream's messages pass at once. Swarm picks a healthy backend that is not
  stopping for each connection, and Caddy keeps no connection for reuse, so
  Swarm picks for every call. A kept connection would bypass that choice: a
  call written on one as its backend stops is lost, and Caddy never resends
  a POST
  (`docs/adr/0062-caddy-makes-a-new-connection-to-the-backends-for-every-call.md`).
- `/healthz` and `/readyz` answer 404: they are for Swarm's health checks.
  So does `/.meta`, where the publish step keeps its own records.
- A file under `/assets/` is served with
  `Cache-Control: public, max-age=31536000, immutable`; a missing one is a
  404.
- Any other path is the app's page, `no-cache`, which the app routes.
- Responses are compressed when the caller accepts it.
- On a public name, port 80 redirects to https. A certificate for
  `localhost` comes from Caddy's own authority, so local staging never asks
  Let's Encrypt.
- On local staging, `https://grafana.localhost:8443` is a site of its own
  that passes everything to Grafana, which answers 502 while monitoring is
  down (`docs/monitoring.md`). Nothing of the site is served under that
  name.

Only Caddy publishes ports, and on local staging the fake provider; Postgres
and the backends are reachable only on the stack's network. Caddy, and on
local staging the fake provider, are also on `nommie-<environment>-grafana`,
which they share with Grafana alone. Port 8080 is left to the development
server.

## Signing in on local staging

The backends and the browser both reach the fake provider at
`http://fakeidp.localhost:8091`. A name under `.localhost` is loopback in a
browser and on the machine; inside the stack a network alias makes it the
provider. The provider runs with `-beyond-loopback`, since its container's
address is not loopback, and `-issuer`, since it is not reached at its
listening address. It serves Grafana as a second client, with `-client`,
and has the same alias on the network it shares with Grafana, so Grafana
reaches it at the address the browser uses. The server accepts a plain-http
provider only for a site on the same machine, so it can never sign in to a
public one.

A Swarm service cannot publish a port on loopback alone, so another machine
on the same network can sign in to local staging as anyone. Its data is
throwaway, and no router may forward ports 8443 or 8091.

A program signs in as `docs/sign-in.md` shows, against
`https://localhost:8443`, without verifying the certificate.

## Callers' addresses

Docker Desktop hides callers' addresses: every caller reaches the backends
from Docker's gateway, so on both stagings all callers share one rate
limit. On public staging that is 300 calls and then 50 a second, and ten
sign-in requests and then one every six seconds. A sign-in makes two, so
about five people can sign in at once.

## Who runs as root

| Container | User |
|---|---|
| backend, migration, fake provider | `nonroot`, from the image |
| publish step | 65532, from the image; a new volume takes the owner of the folder it is mounted over |
| Postgres | its own user; only the init process is root |
| Caddy | 65532, from `nommie-caddy`; the binary keeps the capability to bind ports 80 and 443 |
| the deployer, the poller | root: each holds the host's Docker socket, which belongs to root and a group whose number differs between hosts, and holding it amounts to root on the host whoever the user is |
| Alloy | root, for the same reason (`docs/monitoring.md`) |
| Loki | 10001, from the image |

No proxy filters the deployer's and the poller's calls to the socket: they
must create services and containers, and whoever can do that can mount the
host's disk. Neither listens on any port: a deployer is started, by a person
or the poller, and exits; the poller only asks the registry and Docker.

## Public environments

### Versions and the deployer

A version is the name of a git tag on a commit of `main`: `vYYYY.M.N`, the
Nth release of a month, such as `v2027.3.1`, or `vYYYY.M.N-rc.N`, a
candidate for one. It is written nowhere else but in the label a deploy
records (below). Pushing the tag adds the version to the commit's published
images (below).

The deployer is the image `nommie-deployer` of a commit: its `deploy/`
folder, run once and exiting. It deploys the images of the tag it was built
with, whatever name it was started under, so its scripts, the stack files
and the images always belong to one commit. For a public environment it
first brings them to the host with `deploy/scripts/pull-images`; for `local`,
or a deployer built from uncommitted work, it pulls nothing. A version
tagged before the deployer existed, up to `v2026.12.6`, has none, and cannot be
deployed.

Each deploy, once its backends have converged, names the deployer image
of its commit `nommie-deployer:<environment>` on the host, and records in
the config `nommie-<environment>_deployed` the version, the tag and the
time. The deployer of what an environment runs is then started by that
name, with no version to hand, and `status` shows the record on `last
deployed:`. The name is the host's alone, never pushed, so a tag in the
registry is still written once. Both outlive `down`, which removes stacks
and nothing else, so `up` brings back what was taken down. A deployer
started under that name reads its version from the record, when the record
names its own commit, and is `none` otherwise. `docker image prune -a`
removes the name while nothing runs; the deployer is then started by a
version's name, and the next deploy names it again.

`up <environment> <version>` hands over: a deployer deploys only its own
commit, so it pulls that version's deployer (for `local` it must be on the
host) and runs `up <environment>` in a container of it,
`nommie-<environment>-up`, attached. It passes on `--images-on-host`,
`BACKEND_REPLICAS`, `DEPLOY_STARTED_BY` and the registry's credentials, a
`TERM` or `INT`, and the exit code. That deployer takes the lock.

`down <environment>` (`deploy/scripts/down`) holds the lock while it removes
the job stacks and the main stack, then waits up to 60 seconds for the
stack's network to go, so that the next deploy starts clean. Volumes,
secrets, values, the record, images, monitoring and the network shared with
Grafana are kept. Starting again is always a deploy: the images are on the
host already, and the migration changes nothing in a current schema.

Run with `DOCKER_HOST=ssh://<host>`, the deployer's container runs on that
host's Docker, and the socket named in `-v` is the host's own, since Docker
resolves a mounted path on the machine that runs the container.

#### The hold

Every deploy records on the backend service, in the label
`nommie.started-by`, who started it: `manual`, a person, unless
`DEPLOY_STARTED_BY=automatic` was set; any other value is refused. A deploy
by a person holds the environment at that version, and the poller deploys
nothing while it is held. `resume` sets the label to `automatic` and
restarts nothing; the next deploy by a person sets it back.

A deploy by a person whose update of the main stack fails holds too. A
rollback restores the whole definition from before, the label included, so
the deploy sets the label to `manual` again, once the backend has settled,
since setting a label is an update to Swarm; a paused backend carries this
deploy's `manual` already. When the backend's update or
rollback has not ended, or its rollback stopped paused, the deploy leaves
it alone and says the environment may not be held: `status` shows whether
it is. An automatic deploy that fails leaves the label as Swarm left it.

A deploy also records, in the label `nommie.version`, the version it was
started as, which `status` prints. The deployer takes it from the name its
own container was started under: a version's tag, `none` for a commit, or
under `nommie-deployer:<environment>` the version recorded (above).
It finds that container by the host name Docker gives it, so it is never
started with `--hostname` or `--network host`.
One commit may carry several versions, so a release tagged on the commit of
a candidate that runs leaves `version:` at the candidate, and the poller,
which compares commits, deploys nothing for it. Like the hold, the label
belongs to the service: a deploy that changes only the label replaces no
backend, and a rollback restores it with the image. A service deployed from
a commit that predates the label shows `unknown`.

#### Polling

The poller is the main stack's service `poller`, a container of the
deployed version's deployer image running `deploy/scripts/poll`, so every
deploy replaces it. Every `SITE_POLL_INTERVAL` seconds it lists the backend image's tags in the
registry and takes the highest version the environment accepts. When that
version's deployer was built from another commit than the backend runs,
nothing holds the environment and the lock is free, it starts that deployer
as a container of its own, `nommie-<environment>-automatic-deploy`, which
deploys exactly as one started by hand, with `DEPLOY_STARTED_BY=automatic`
and the number of backends the service has. The deploy goes on in that
container while it replaces the poller.

Three stored values set it, with no default:

| Value | What it takes |
|---|---|
| `SITE_DEPLOYS` | `poll`: the poller runs; `manual`: it has no replica |
| `SITE_ACCEPTS` | `candidates`: every version; `releases`: full versions alone |
| `SITE_POLL_INTERVAL` | seconds between looks, a whole number above 0, and so the longest wait between a version's tag and its deploy starting |

Local staging never polls: its poller has no replica, `0/0` in
`docker service ls`. A version that predates the poller has none, and its
deploy removes the poller's service; polling starts again with the next
deploy by hand of a version that has one.

Before it starts a version, the poller records it in the config
`nommie-<environment>_automatic-deploy`, and it never starts a recorded
version again, so one whose deploy fails is not retried: a newer version,
or a deploy by a person, follows. A container that Docker fails to start
never ran, so its record is removed and the next look tries again. After a
deploy by hand of an older version and `resume`, the site stays there
until a newer version is tagged.

Nothing sends a message when an automatic deploy fails. The admin page's
Deploys tab, `status` and the poller's log say what happened, and the deploy's container is kept, for its
exit code and log, until the next automatic deploy. The poller logs a line
only when what it finds changes.

#### Publishing

CI publishes a commit's images to GitHub's container registry (GHCR) only
once every job of its push to `main` has passed: the `publish` job pushes
the images `staging-build` built and `staging-deploy` and
`staging-browser` tested, and builds nothing. A published image is
therefore the proof that CI passed, and is the only one a deploy asks
for. A merge is no evidence: work merges before `release-test`, which
deploys versions on local staging, and `release-publishing` have run. A commit
that changed documents alone has no images. GHCR now and then fails a push
with "unknown blob", a fault of its own: run the `publish` job again, which
pushes only what is missing.

A tag in the registry is written once: `scripts/publish-images` and
`scripts/publish-version` leave a tag that is there, and push nothing
unless the registry answers that a tag is absent. The backend is written
last, so that its tag means the others are there. Asking and pushing are
not one step: two runs on `main` that both rebuilt Caddy after a change to
its Dockerfile can both find its tag absent, and the second push replaces
the first. Both images passed CI; a version already tagged on the first
then fails in the release workflow with "names another digest". Pushing a
version's tag runs `.github/workflows/release.yml`, which adds the version
as a tag to all four images; a version pushed before its commit's images
are published fails there, and the job is run again by hand.

The package `nommie-deployer` is set public by hand once, as the others
were; until then a deploy is refused as denied.

`deploy/scripts/pull-images` asks about all four images first, and refuses when
any is absent or denied, which usually means a package is still private. When
the registry cannot be reached, or Docker fails to pull an image it has, it
goes on with the image on the host and says so. A version whose commit
predates published images is refused. The packages are public, so a deploy
needs no credentials; `REGISTRY_USER` and `REGISTRY_PASSWORD`, when set, are
passed to the registry for its token.

#### Rolling back

A rollback is a new version tagged on an earlier commit, deployed by its
own deployer, which runs the older commit's scripts. The database is not
rolled back: the earlier backends run on the schema as it is. One version
back is always safe, since a removal waits one release; further back is
safe only when nothing the earlier version reads was removed since, which
`scripts/check-removals <that version>`, in a checkout of the version
running, checks (below).

If the backends' update then fails, Swarm restores the newer backends and
the older front end stays published, which the deploy says. A newer backend
serves the older page, unless it raised its compatibility number since,
when the page asks to reload and gets itself again until the next deploy.

#### Images built elsewhere

When the registry cannot serve the images, they are built from a clean
checkout under the published names, loaded onto the host and deployed with
that commit's deployer given `--images-on-host`. It pulls nothing and asks
the registry about no image, says so in the log, and refuses the deploy
naming each image missing from the host. Only the deploy's report asks the
registry, for the highest version, which reads `unknown` when it cannot
answer. Without the flag an answer of absent refuses a deploy, so that an
untested commit cannot pass for a published one unnoticed; an automatic
deploy can never pass it. A clean build has the name the published image
would have, so the next pull replaces it. In an emergency, `--allow-dirty`
beside `--public` builds a checkout with local changes, and
`deploy/scripts/deploy` takes any tag.

## Changing the schema

While the schema is edited in place before go-live, a goose migration that
has already run is not run again, so a deploy of a changed schema needs a
new database. Caddy's volume `<stack>_caddy-data` is kept: it holds the
certificate, and Let's Encrypt limits how often one is issued for a name.

During a deploy the old backend and the new one share one database, and the
migration runs before either is replaced. So a migration removes a table or
a column only once the version already deployed has stopped using it: a
removal waits one release. A version that removes from the schema is
tagged only once the version before it runs everywhere it will be
deployed, since a deploy that skips the one between runs its old backend
against a schema without what it reads.

`scripts/check-removals`, run by `scripts/lint`, compiles the queries of the
highest full version among the checkout's tags against the working tree's
migrations with `sqlc`, and fails when one no longer compiles. It skips,
passing, when the checkout has no full version, and while the first
migration differs from the version's: that database is recreated (above),
so the rule protects nothing. A local run compares with the tags the
checkout has: `git fetch --tags` brings them up to date, or
`scripts/fetch-release-tag` fetches the highest full version's alone. CI
runs the latter.

The word `CASCADE` is refused in a migration, except in `ON DELETE CASCADE`
and `ON UPDATE CASCADE` written on one line: it drops what depends on the
object without naming it, where the check cannot see it. Text after `--` is
not read.

The check cannot see, and review must:

- a column whose type changes;
- a `NOT NULL` column added with no default, which the old backend's inserts
  leave out. Postgres refuses it on a table with rows, so the migration
  fails with the old version still serving; on an empty table it gets
  through;
- an enum that loses a value or is replaced;
- a column that keeps its name and changes its meaning.
