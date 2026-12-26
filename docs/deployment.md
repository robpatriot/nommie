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
`deploy/scripts/deployer`, polling in `deploy/scripts/poll`, and publishing
in `scripts/publish-images` and `scripts/publish-version`.

## Commands

On a host the deployer runs every command (below). The scripts in a
checkout serve local staging, CI and emergencies.

| Command | What it does |
|---|---|
| `just staging` (`scripts/staging up`) | Builds the images from the working tree, makes local staging's secrets if they are missing, and deploys local staging |
| `just staging-down` | Removes local staging's stacks with `deploy/scripts/down`; the data and the secrets are kept |
| `just staging-reset` | `down`, then removes the data and the secrets, the record of the last deploy and the name `nommie-deployer:local`, and the network shared with Grafana unless monitoring runs |
| `just build-images` (`scripts/build-images`) | Builds the images alone; `--public` under the published names, `--tags-as-held` when origin cannot be reached |
| the deployer, `nommie-deployer:<environment> <command> <environment>` | `up` deploys its own commit's images, or with a version hands over to that version's deployer; `down` takes the site down; and it runs `status`, `values`, `resume`, `unlock`, `poll` and `monitoring`. It needs nothing on the host but Docker |
| `deploy/scripts/down <environment>` | Removes the environment's stacks, keeping its data, secrets, values and images |
| `IMAGE_TAG=<tag> deploy/scripts/deploy <environment>` | Deploys images already on Docker's host |
| `status <environment>`, of the deployer or in `deploy/scripts/` | Says where the environment stands: what runs, what was last deployed, whether it is held or polls, how the last automatic deploy ended, the registry and the number of backends, whether every secret exists, and each stored value with what the next deploy changes in it; it changes nothing |
| `status`, `values`, `resume`, `lock`, `down` and `poll` in `deploy/scripts/` | What the deployer's commands run, from a checkout |
| `deploy/scripts/monitoring <environment> up\|down\|logs` | Starts, stops or reads the environment's monitoring, which no deploy touches (`docs/monitoring.md`) |
| `scripts/publish-images <commit>`, `scripts/publish-version <version>` | Publish a commit's images, and add a version to them; run by CI |
| `scripts/test e2e` | Resets local staging, starts it with two backends and runs the end-to-end tests: `--deploy` the staging check alone, `--browser` the browser test alone; `--release`, named alone, deploys versions; `--publishing`, named alone, tests the publishing scripts and starts no staging (`docs/testing.md`) |
| `scripts/check-environments` | Checks that the stacks differ only where they may; `scripts/lint` runs it |
| `scripts/check-images` | Checks that every image is named by its digest and that the versions agree; `scripts/lint` runs it |
| `scripts/scan-images` | Looks for known vulnerabilities in the images published; the workflow `scan.yml` runs it |
| `scripts/check-removals [base]` | Checks that the queries of the highest full version, or of the base named, compile against the schema; `scripts/lint` runs it |
| `scripts/schema-record` | Prints which earlier versions the working tree's schema serves; `scripts/build-images` runs it |
| `deploy/scripts/serves` | Says whether a deploy's schema serves the backend running and the target; a deploy and the poller run it |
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
`scripts/staging up` only once its build is done, through its deploy. A lock that cannot be taken
for another reason, such as no swarm, is reported with Docker's own message.

A deploy killed outright, or a host that lost power, leaves the lock. It
never expires by itself, since no age shows that a deploy is over: it is
cleared by hand, once nothing is deploying.

Local staging has a second lock, the run lock (`scripts/staging-run-lock`):
one user of the staging at a time, across many deploys. An end-to-end run
(`scripts/test e2e`, less `--publishing`) holds it from before its reset to
its end, and `scripts/staging up`, `down` and `reset` each for the whole
command, so a second `up` is refused before its build. Another run or
command is refused at once, naming what holds it, from which checkout and
since when. The deploy lock cannot serve: the end-to-end tests deploy, and
take and check it themselves. The run lock is a `flock` on one file for the
machine, `~/.local/state/nommie/local-staging-run.lock`, so it is freed when its
holder ends, however it ends, and is never cleared by hand. A container does
not see it: a deploy made with `deploy/scripts/deploy local` or the deployer
during a run is stopped only by the deploy lock.

## The files

The main stack is `deploy/postgres.yaml`, which defines `postgres`, and
`deploy/stack.yaml`, which defines `backend`, `caddy` and `poller`, with
everything that does not differ between environments. Postgres has a file of
its own so that a deploy can update it alone ("A deploy", below). One file of
differences is added to the two, chosen by the environment's name:

| Environment | File of differences | Values |
|---|---|---|
| `local` | `stack.local.yaml`: the address, the fake provider's settings, port 8443, the `fakeidp` service, which serves Grafana as a second client, and a raised sign-in burst (`SIGN_IN_BURST`) for the browser tests' sign-ins at once | none |
| any other name | `stack.public.yaml`: the address, Google's settings, the allowlist, the admin, the DNS record, ports 80 and 443 | stored in the swarm |

So a new public environment needs only its values and its secrets.

The migration and the publish step are stacks of their own,
`<stack>-migrate` and `<stack>-publish`, from `migrate.yaml` and
`publish.yaml`. Local staging adds `migrate.local.yaml`, which only the
staging check uses, to point the migration at a database that does not
exist.

`scripts/check-environments` renders local staging and the public file with
the same settings and fails on any difference not on its list. It also
fails when Postgres, the backend, Caddy, the poller or a job lacks one of the limits of
"What a container may do" below, when the public stacks, rendered as production with the example's
values, hold the word `staging`, and when the public file renders with a
value unset. It needs no daemon or swarm.

## Secrets

Every credential is a swarm secret named `<stack>_<name>`. A container reads
it as a file under `/run/secrets/`, so `docker inspect` shows none. A
secret cannot be changed in place: it is removed and made again while
nothing uses it.

| Secret | Read by |
|---|---|
| `database_owner_password` | Postgres, which sets it for its superuser `nommie` only when its volume is new, so a new one is also set in the database; the migration step |
| `database_password` | the backends and the migration step, which sets it for the restricted role `nommie_app` on every run |
| `google_client_secret` | the backends |
| `cloudflare_api_token` | Caddy |

The backends connect as `nommie_app`, which reads and writes rows, may only
read some tables, and can do nothing else (`docs/architecture.md`). Of the
server's databases it can connect to `nommie` alone. On every run the
migration step sets its password and rights afresh and clears the settings
made on the role. `database_password` is printable ASCII: the migration step
refuses any other, and the deploy fails with the old backends serving.

The migration step connects as `nommie`, and so does the deploy, which needs
no secret for it ("The deploy's report"). `nommie` owns the schema, and is
the superuser of the whole database server, which the Postgres image
creates: it can also run programs in Postgres's container and read its
files. `docs/adr/0044-the-backend-connects-as-a-restricted-role.md` says why
there is no third account between `nommie` and `nommie_app`.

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
connection's address where `SITE_DNS_RECORD` is `dynamic`. `deploy/Dockerfile.caddy` pins every version but those of
Alpine's packages, which are current when it is built. Dependabot
updates Caddy; update the plugins, and the libraries the file replaces, by
hand. The image is tagged with
the first twelve characters of the file's SHA-256, not the commit, so a
deploy replaces Caddy, dropping every connection, only when the image or
Caddy's environment changed. On a push to `main`, CI takes the published
image, or builds one when it cannot pull it; its cache of the image serves
pull requests, `release-test` and `monitoring`.

The Caddyfile and the files it imports are not in the image. Each
deploy copies them into Caddy's volume, `caddy-config` at `/etc/caddy`, and
has the running Caddy reload them, which drops no connection. Each set sits
in a folder named after a hash of its contents, and `/etc/caddy/current`
names the set last loaded. Caddy starts from that set, or, on a new volume,
from an empty configuration that serves nothing until the first deploy's
reload. Every file in the volume is root's, and Caddy only reads them.
Caddy's admin endpoint is on `localhost:2019` in its own network namespace,
which only a process in its container, the deploy's `docker exec`, reaches.

The imports differ by environment. The dynamic DNS import, in the global
options, is `deploy/dynamic-dns.dynamic` with the stored zone, and the
record's label taken from `SITE_HOST`, written in by the deploy where
`SITE_DNS_RECORD` is `dynamic`, and `deploy/dynamic-dns.manual`, a comment
alone, where it is `manual` and on local staging, which never changes the
real record. The values are in the
files, not Caddy's environment, because a Caddy that starts reads the set
before: one started with new settings would meet values its set cannot
read. A change of them is a reload, so it drops no connection. Since they
become Caddy's configuration, `deploy/scripts/values` allows only DNS
names: a `SITE_HOST`, with a zone or without, and a zone, which is
`SITE_HOST` or holds it. The
label is never a value of its own, since the record is always the site's
name. Grafana's site comes from `deploy/grafana-site.local`, or
`deploy/grafana-site.public`, a comment alone until a public environment
serves Grafana. The HSTS header comes from `deploy/hsts.public`, or
`deploy/hsts.local`, a comment alone: a browser keeps it for a host whatever
the port, so from local staging it would force https on the development
server. Caddy serves HTTP/1.1 and HTTP/2 only, so it advertises no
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
`-dirty-` build carries its base commit's. With `nommie.serves-from` and
`nommie.tags-as-held`, which say which earlier versions its schema serves,
it is the image's record ("What a deploy refuses", below); the
deployer's image carries the same three, for the poller. A build of either
image therefore asks origin for its version tags. The deployer holds the
whole tag it was built with, in `/deploy/built-from`, and no file of values or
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
tagged `latest`.

Every image a Dockerfile builds on is named by its tag and digest, so its
contents change only with a commit. Those run as their publishers make them,
Postgres and monitoring's, are named in `deploy/Dockerfile.upstream`, which is
never built: Dependabot updates it, `deploy/scripts/upstream <name>` prints a
line's image, and the scripts pass it to the stack and Compose files. A changed
line replaces that service at the next deploy, so an update of Postgres
restarts it. The list also names the Go image, which nothing runs, so that
Dependabot proposes each new version of Go. pnpm's version comes from `web/package.json`, and the build
installs it only if it has the hash in `web/pnpm-lock.yaml`.
`docs/development.md` says how updates and vulnerabilities are handled.

The Go programs are compiled outside Docker, by the machine's own Go from its
own caches, so a rebuild after a small change takes seconds, and copied into
the images. The compiler is the version `go.mod` names, which `go` fetches if
the machine has another, and no Go setting of the machine reaches the
programs: a commit gives the same ones on every machine of one architecture.
The images are then built at once, from the list in `deploy/images.hcl`.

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
   Grafana, and the edge network ("Networks", below), when either is
   missing, and read the edge network's address range. On a first deploy, or
   the first after a take-down, make the main stack with no backend, so that
   Postgres and its network exist. A deploy does nothing else for monitoring.
2. Wait until Postgres is healthy.
3. Check that the schema the migration would leave serves the backend
   running and the target, and refuse the deploy otherwise, or when the
   database's record cannot be read ("What a deploy
   refuses", below). Nothing but the networks of step 1 has changed by then; a main stack made at step 1 is
   taken down again, so that refusal's report is not stored. An image that
   carries no record is refused at step 0. Then update
   Postgres alone and wait until it has settled, and only then run the
   migration job and read its result. Postgres is replaced only when its
   definition changed, its image included; calls then fail for some seconds,
   and pages reconnect. An update of Postgres that fails is rolled back and
   ends the deploy before the migration.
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
     its update of the main stack has set the label
     (`deploy/scripts/resume`).
   - Before Caddy's files, the deploy names its deployer image
     `nommie-deployer:<environment>` on the host and replaces the config
     `nommie-<environment>_deployed` with `<UTC time> <version> <tag>`. A later step that fails leaves both: the backends run the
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
runs (`deploy/scripts/order`); equal times give the ordinary order. It reads the service, not the site, so it works when the site is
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
shows it at `/admin/deploys`. It replaces the one row of the
table `deploy_report`, through `psql` run in Postgres's own container with
`docker exec`, as the superuser, `nommie`; the restricted role may only
read the table. The image lets a connection from inside the container, over
its socket or its own loopback, sign in as any role with no password (`trust`
rules written when the volume is first set up), so the deployer needs no
client and no secret. The deploy reads the schema record the same way. Each value is a `psql` variable,
never part of the statement. The deploy's log gets one line, such as
`succeeded, started by manual, tag <tag>, version <version>`, or
`failed with exit code 1, ...`, and nothing of what `status` printed, which
holds emails.

The lock is released before the report is written: the report may take
longer than the 10 seconds `docker stop` allows before it kills the
deploy, and a lock left held never expires. A second `INT` or `TERM` while
the deploy ends is ignored. Storing the report never changes how the
deploy ends: a report that cannot be stored (no running Postgres, `psql`
failing, or `REPORT_TIMEOUT`, 30 seconds, passed) is logged, and the exit
code is as it would have been. `status` has the same limit and gives the
registry 15 of those seconds (`REGISTRY_TIMEOUT`), past which `highest:`
reads `unknown`, and the database a few, past which `schema:` does. A deploy that ends before it holds the lock writes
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
  (`deploy/Caddyfile` says why).
- A request's headers have ten seconds to arrive on a new connection, and
  its body is cut off after ten seconds at less than 1024 bytes a second.
  These hold for every site Caddy serves. A body on the main site may be
  128 KB at most, above the backends' own limit of 64 KB. None of them ends
  a stream of answers, which begins once its request has arrived.
- Every answer of the main site, `/api` and Caddy's own errors included,
  carries a content policy (`Content-Security-Policy`),
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`. The
  policy lets a page load the site's own files and `data:` images alone, and
  lets no site show this one in a frame (`docs/web-app.md`, "The content
  policy"). On a public environment `Strict-Transport-Security` has browsers
  use https alone for a year from the last visit, for the site's own name
  only
  (`docs/adr/0071-browsers-are-held-to-https-for-the-sites-own-name-alone.md`).
  Grafana's site gets none of these: Grafana sends headers of its own.
- `/healthz` and `/readyz` answer 404: they are for Swarm's health checks.
  So does `/.meta`, where the publish step keeps its own records.
- A file under `/assets/` is served with
  `Cache-Control: public, max-age=31536000, immutable`; a missing one is a
  404.
- Any other path is the app's page, `no-cache`, which the app routes.
- The front end's files are compressed when the caller accepts it. Caddy
  leaves `/api` alone: the backend compresses an answer of 10 KiB or more,
  and a smaller one, such as a game's, goes uncompressed, since one round
  trip carries it either way. Caddy's own defaults would compress the JSON
  answers of 512 bytes or more that the browser receives.
- On a public name, port 80 redirects to https. A certificate for
  `localhost` comes from Caddy's own authority, so local staging never asks
  Let's Encrypt.
- On local staging, `https://grafana.localhost:8443` is a site of its own
  that passes everything to Grafana, which answers 502 while monitoring is
  down (`docs/monitoring.md`). Nothing of the site is served under that
  name.

Only Caddy publishes ports, and on local staging the fake provider. Port 8080
is left to the development server.

## Networks

Each service shares a network only with those it works with:

| Network | Who is on it |
|---|---|
| `nommie-<environment>_default`, the data network | Postgres, the backends, the migration; it has no way out |
| `nommie-<environment>_edge` | Caddy, the backends and, on local staging, the fake provider |
| `nommie-<environment>_poller` | the poller |
| `nommie-<environment>-publish_default` | the publish step; it has no way out |
| `nommie-<environment>-grafana` | Caddy, Grafana and, on local staging, the fake provider (`docs/monitoring.md`) |

- Every service names its networks in its stack file.
  `scripts/check-environments` holds the list and fails on any other, and the
  staging check reads them from the running containers.
- The data network and the publish step's are `internal`: they give a
  container no way out of Docker. Postgres, the migration and the publish step
  are on no other, so they reach neither the host's network nor the internet.
  The backends go out by the edge network, to the identity provider, and
  Caddy by the edge network and Grafana's.
- None but monitoring's own is attachable, which only a container started
  with `docker run` needs.
- Docker never changes whether a network that exists is internal or
  attachable: a change of either takes a take-down.
- The deploy makes the edge network, because the backends are given its
  range ("Callers' addresses", below). It is labelled as the main stack's,
  so `docker stack rm` removes it with the stack.
  `docs/adr/0072-each-service-shares-a-network-only-with-those-it-works-with.md`
  has the reasons.

## Signing in on local staging

The fake provider and its flags are in `docs/sign-in.md`. The backends and
the browser both reach it at `http://fakeidp.localhost:8091`. A name under
`.localhost` is loopback in a browser and on the machine; inside the stack
an alias on the edge network makes it the provider. It has the same alias on
the network it shares with Grafana, its second client, so Grafana reaches it
at the address the browser uses. The server accepts a plain-http provider only for
a site on the same machine, so it can never sign in to a public one.

A Swarm service cannot publish a port on loopback alone, so another machine
on the same network can sign in to local staging as anyone. That includes
Grafana, as an Admin, since the fake provider serves Grafana too. Local
staging's data must therefore stay throwaway: real data goes only where
sign-in is real. No router may forward ports 8443 or 8091.

## Callers' addresses

The backends believe Caddy about a caller's address (`docs/api.md`, "Whose
address"). `TRUSTED_PROXIES` is the range of the edge network, which each
deploy reads from Docker: Swarm chooses it when the network is made, and a
take-down followed by a deploy may change it. It is not Caddy's own address,
since a connection made to a service's name arrives from an address of the
network's own.

Docker Desktop hides callers' addresses: every caller reaches the backends
from Docker's gateway, so on both stagings all callers share one rate
limit. On public staging that is 300 calls and then 50 a second, and ten
sign-in requests and then one every six seconds. A sign-in makes two, so
about five people can sign in at once. They also share the 100 streams one
address may have open on each backend, two for each open tab.

## Who runs as root

| Container | User |
|---|---|
| backend, migration, fake provider | `nonroot`, from the image |
| publish step | 65532, from the image; a new volume takes the owner of the folder it is mounted over |
| Postgres | its own user, `postgres`, named in the stack file, the init process included |
| Caddy | 65532, from `nommie-caddy`; the binary keeps the capability to bind ports 80 and 443 |
| the deployer, the poller | root: each holds the host's Docker socket, which belongs to root and a group whose number differs between hosts, and holding it amounts to root on the host whoever the user is |
| Alloy | root, for the same reason (`docs/monitoring.md`) |
| Loki | 10001, from the image |

No proxy filters the deployer's and the poller's calls to the socket: they
must create services and containers, and whoever can do that can mount the
host's disk. Neither listens on any port: a deployer is started, by a person
or the poller, and exits; the poller only asks the registry and Docker.

## What a container may do

Postgres, the backends, Caddy, the poller, the migration and the publish step
each have a read-only root filesystem, no Linux capability but those below, a
memory limit and a limit of 200 processes.

| Container | Capabilities | Writes to | Memory limit |
|---|---|---|---|
| Postgres | none | its data volume; a `tmpfs` at `/var/run/postgresql`, for its socket | 1 GB |
| each backend | none | nothing | 512 MB |
| Caddy | `NET_BIND_SERVICE`, without which its binary does not start | its volumes at `/data` and `/etc/caddy` | 512 MB |
| poller | none | a `tmpfs` at `/tmp`; the Docker socket | 128 MB |
| migration | none | nothing | 256 MB |
| publish step | none | the volume Caddy serves | 128 MB |

The deploy's `docker exec` into Caddy as root has no more than Caddy's own
capabilities. It needs none: everything it touches in the volume is root's.

The poller's limits keep a fault in it from exhausting the host. They do not
contain it: holding the Docker socket amounts to root on the host whatever the
container may do. The deployer, which runs only for a deploy, has none for
that reason, and the fake provider has none because it runs on local staging
alone.

`docker stack deploy` ignores an option it does not support, such as
`security_opt`, with only a warning: confirm a container's settings with
`docker inspect`, as the staging check does. The host of a
public environment is asked to set `no-new-privileges`, which Swarm cannot
set for a service (`docs/deployment-host.md`, "What the host provides").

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
- **The poller:** normally the command it is running is ended. The poller logs
  that the look failed and looks again at the next. Swarm starts another only
  when the script itself is ended. A deploy it started goes on, in a container
  of its own.
- **A job:** it fails, and the deploy stops there. A failed migration leaves
  the backends as they were, and a failed publish step the page before.

## What a deploy refuses

The migration only goes forward, so after a rollback the schema is still the
newer one. A deploy is refused, with nothing changed, unless the schema it
leaves serves both the backend running and the target
(`deploy/scripts/serves`). Each image carries which earlier versions its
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
