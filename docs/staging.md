# Staging

The whole site as production runs it: Caddy, the backends and Postgres as a
Docker Swarm stack, from the production images, on the development machine.
There are two, beside development (`just dev`) and each other:

- **Local staging**, stack `nommie-local`, serves `https://localhost:8443`
  and signs in through the fake identity provider. CI runs it on every
  change.
- **Public staging**, stack `nommie-staging`, serves a real name on port 443
  with a Let's Encrypt certificate and signs in through Google. It is
  deployed by a person, or, with polling on, deploys each new version by
  itself (below).

How to run a public environment, task by task, is in
`docs/operator-guide.md`; this document is the reference behind it.

## Commands

| Command | What it does |
|---|---|
| `just staging` (`scripts/staging up`) | Builds the images from the working tree, makes local staging's secrets if they are missing, and deploys local staging |
| `just staging-down` | Removes local staging's stacks; the data and the secrets are kept |
| `just staging-reset` | `down`, then removes the data and the secrets, and the network shared with Grafana unless monitoring runs |
| `just build-images` (`scripts/build-images`) | Builds the images alone; `--public` under the published names |
| the deployer, `nommie-deployer:<tag> deploy <environment>` | Deploys its own commit's images, pulled from the registry for a public environment; needs nothing on the host but Docker (below) |
| `deploy/deploy-version <environment> <version>` | Deploys the commit a version's tag names from a checkout: built on `local`, pulled from the registry elsewhere (below) |
| `IMAGE_TAG=<tag> deploy/deploy <environment>` | Deploys images already on Docker's host |
| `deploy/pull-images <commit>` | Pulls a commit's published images (below) |
| `deploy/values <environment> show\|set` | Shows or stores a public environment's values (below) |
| `deploy/lock clear <environment>` | Removes a lock left by a deploy killed outright (below) |
| `deploy/resume <environment>` | Lifts the hold a deploy by a person leaves (below) |
| `deploy/status <environment>`, the deployer's `status <environment>` | Says what runs and the version it was deployed as, whether it is held and polls, the highest version accepted, and how the last automatic deploy ended (below) |
| `deploy/poll <environment>` | The poller, which deploys each new version (below); run by its service, `--once` to look once |
| `deploy/list-tags <image>`, `deploy/highest-version candidates\|releases` | List an image's tags in the registry, and pick the highest version of a list |
| `deploy/ask-registry <image>` | Says whether the registry has an image: `present <digest>`, `absent`, `denied` or `unknown` |
| `scripts/publish-images <commit>`, `scripts/publish-version <version>` | Publish a commit's images, and add a version to them; run by CI (below) |
| `scripts/test e2e` | Resets local staging, starts it with two backends and runs the end-to-end tests: `--deploy` the staging check alone, `--browser` the browser test alone; `--release`, named alone, deploys versions (`docs/testing.md`) |
| `deploy/monitoring <environment> up\|down\|logs` | Starts, stops or reads the environment's monitoring, which no deploy touches (`docs/monitoring.md`) |
| `scripts/check-environments` | Checks that the stacks differ only where they may (below); `scripts/lint` runs it |
| `scripts/check-removals [base]` | Checks that the queries of the highest full version, or of the base named, compile against the schema (below); `scripts/lint` runs it |
| `scripts/fetch-release-tag` | Fetches the tag of origin's highest full version alone, for the check above; CI runs it before the lint |

`BACKEND_REPLICAS` sets the number of backends for `up`, `deploy/deploy`,
`deploy/deploy-version` and the deployer, one when unset.
`DEPLOY_STARTED_BY` is `manual` when unset, or `automatic` (below).

Staging needs a swarm, kept to this machine. `up` refuses to start without
one and prints the command:

```
docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
```

There is one local staging for the machine. Its stack name and ports are
fixed, so whichever checkout runs `up` replaces what was deployed, and a
worktree has none of its own.

## The lock

One deploy at a time changes an environment. Its lock is the swarm's config
`nommie-<environment>_deploy-lock`, which `deploy/deploy` creates once its
arguments are checked and removes when it ends: when it succeeds, when a
step fails, and when it is stopped by Ctrl-C, `SIGTERM` or `docker stop`.
The swarm refuses a second config of one name, so every way of deploying,
from a checkout, from the deployer or from another machine, meets the same
lock. Another deploy is refused, with what holds the lock and since when;
a deploy to another environment is not affected. `scripts/staging down` and
`reset`, `deploy/resume` and `deploy/values set` take it too. `scripts/staging
up` takes it only when its build is done and the deploy starts. A lock that
cannot be taken for another reason, such as no swarm, is reported with
Docker's own message.

A deploy killed outright, or a host that lost power, leaves the lock. It
never expires by itself, since no age shows that a deploy is over. Once
sure that nothing is deploying, clear it with `deploy/lock clear
<environment>`, or the deployer's `unlock <environment>`.

## The files

`deploy/stack.yaml` defines `postgres`, `backend`, `caddy` and `poller` once,
with everything that does not differ between environments. One file of
differences is added to it:

| Environment | File of differences | Values |
|---|---|---|
| `local` | `stack.local.yaml`: the address, the fake provider's settings, port 8443 and the `fakeidp` service, which serves Grafana as a second client | none |
| any other name | `stack.public.yaml`: the address, Google's settings, the allowlist, the admin, the DNS record, ports 80 and 443 | stored in the swarm |

`deploy/deploy` finds them by that rule, so production needs only its
values and its secrets. The values are `SITE_` variables, listed with
made-up values in `deploy/public.env.example`. They are not committed,
because the repository is public and they hold the site's name and
personal emails. They are stored in the swarm as the config
`nommie-<environment>_values`, so that every way of deploying reads the
one copy through Docker; they show nothing new, since the same values are
in the backend service's settings.

```
deploy/values staging set < deploy/staging.env    # store, replacing any before
deploy/values staging show > deploy/staging.env   # print back, to edit
```

`deploy/<environment>.env` is ignored by git, for such a copy. Keep one
off the host with the environment's credentials, and delete it from the
host. Through the deployer, standard input needs `docker run -i`.

`set` refuses a file, naming every fault and keeping what was stored, when a
variable of the example is missing or not in it, when one other than
`SITE_ALLOWED_EMAILS` is empty, or when a line is not blank, a comment
beginning `#`, or `NAME=value` with no space before the name or around the
first `=`, and when `SITE_DEPLOYS` is not `poll` or `manual` or
`SITE_ACCEPTS` not `candidates` or `releases` (below). The allowlist must be written even when empty, since empty lets
anyone sign up. A value is taken literally to the end of the line, and
nothing in it is ever run; one holding a quote or a carriage return is
refused, since a file written for the shell would otherwise change its
meaning unnoticed.

A deploy to a public environment reads only the stored values: it unsets
every `SITE_` variable first, and is refused when none are stored or one is
missing, wrongly empty or not one of its words. The stack files read nothing else from the
environment that development sets, so `.env` never reaches a stack.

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
it as a file under `/run/secrets/`, so `docker inspect` shows none.

| Secret | Read by |
|---|---|
| `database_owner_password` | Postgres, which sets it for the owner `nommie` only when its volume is new; the migration step |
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
token of forty `a`s, since Caddy's DNS plugin does not start without one that
is well formed. `down` keeps them, since the data it keeps was made with
them. `reset` removes them.

`deploy/deploy` renders every stack and looks for every secret they name
before it changes anything, and names each one missing.

## Caddy's image

`nommie-caddy` is Caddy with two plugins: the Cloudflare DNS provider, for
the DNS challenge, and dynamic DNS, which keeps the site's record on the
connection's address. `deploy/Dockerfile.caddy` pins every version. The
image is tagged with the first twelve characters of the file's SHA-256, not
the commit, so a deploy replaces Caddy, dropping every connection, only when
the image or Caddy's environment changed. CI keeps it in its cache.
Dependabot does not cover it: update its versions by hand.

The Caddyfile and the two files it imports are not in the image. Each
deploy copies them into Caddy's volume, `caddy-config` at `/etc/caddy`, and
has the running Caddy reload them (step 4 of a deploy). Each set sits in a
folder named after a hash of its contents, and `/etc/caddy/current` names
the set last loaded. The image starts Caddy from the set `current` names,
or, with no `current`, as on a new volume, from an empty configuration that
serves nothing until the first deploy's reload. Every file in the volume is
root's, and Caddy only reads them. Caddy's admin endpoint is on
`localhost:2019` in Caddy's own network namespace, which only a process in
its container, the deploy's `docker exec`, reaches.

The dynamic DNS block is in `deploy/dynamic-dns.public`, which the Caddyfile
imports into its global options. Local staging imports
`deploy/dynamic-dns.local`, a comment alone, so it never changes the real
record. Caddy serves HTTP/1.1 and HTTP/2 only, so it advertises no HTTP/3 on
a UDP port no stack publishes.

Grafana's site is imported the same way, from `deploy/grafana-site.local`
or `deploy/grafana-site.public`, the latter a comment alone until a public
environment serves Grafana.

## The images

`scripts/build-images` builds the images from Dockerfiles in `deploy/`:

| Image | Holds |
|---|---|
| `nommie-backend` | The server, the migration runner and `cmd/healthcheck`, on a base with no shell, as a non-root user. Never the fake provider |
| `nommie-frontend` | The front end's build, made inside the image's build, and the publish step |
| `nommie-deployer` | The commit's `deploy/` folder, with bash, curl and the Docker command, which deploys the commit's images (below) |
| `nommie-fakeidp` | The fake identity provider |
| `nommie-caddy` | Caddy and its plugins (above) |

The backend's image also carries `nommie.commit-time`, its commit's
committer time in seconds since 1970, which a deploy compares to find a
rollback; a `-dirty-` build carries its base commit's. The deployer holds
the whole tag it was built with, in `/deploy/built-from`, and no file of
values or development secret, whatever the checkout holds.

Each carries the label `org.opencontainers.image.source`, which links a
published package to the repository. It is written in each Dockerfile, so
that Caddy's tag, a hash of its Dockerfile, changes with it.

Local staging runs them under these names. A public environment runs the
backend, the front end and Caddy under the registry's prefix, written once
in `deploy/registry`: `ghcr.io/robpatriot/nommie-backend`, and so on. The
fake provider is never published. The two names keep a local build from
passing for a published image while the registry is down, since this
machine holds both stagings. `deploy/deploy` sets `IMAGE_PREFIX`, which the
stack files put before each name, and looks for every image, the
deployer's included, before it changes anything, naming each one missing in
full. It pulls nothing.

All but Caddy are tagged with the full commit, and the tag is the last line
the command prints. An image whose tag is already on the machine is not
built again: one tagged with a commit was built from that commit, so a new
build could only differ from what ran. A `-dirty-` tag holds the time, so
it is always built. A checkout with uncommitted changes or untracked files is
refused unless `--allow-dirty` is given, which tags the images
`<commit>-dirty-<UTC time>`, and the server reports that tag as its
commit at `GET /api/version` (`docs/api.md`): no image claims a commit it was not built from,
and each dirty build has a name of its own, without which Swarm would not
update a service. `scripts/staging up` passes it. Public staging normally
runs a clean, tested commit, since `deploy/deploy-version` pulls only what CI
published, but `deploy/deploy` takes any tag, so that an emergency release can be built
from a checkout with local changes. No image is tagged `latest`. The Go, Node and pnpm
versions come from `go.mod`, `.nvmrc` and `web/package.json`.

The images are built at once, from the list in `deploy/images.hcl`. The two
Go builds share BuildKit caches of modules and compiled packages, as do all
checkouts on the machine, so a rebuild after a small change takes seconds.
`docker builder prune` clears them with the rest of the build cache.

No script deletes images: both stagings and every checkout share this
machine's Docker, so none can tell which images another still needs. Remove
the unused ones by hand, while no build or deploy is running, or it could
take images built but not yet deployed:

```
docker image ls --filter 'reference=nommie-*' --filter 'reference=ghcr.io/robpatriot/nommie-*' \
  --format '{{.Repository}}:{{.Tag}}' | xargs docker image rm
```

Docker refuses each image that a container holds, running or stopped, so
what the stacks run and what Swarm keeps as their history stays. The command
then exits non-zero, which is expected.

## A deploy

`IMAGE_TAG=<tag> deploy/deploy <environment>` deploys images already on
Docker's host, and stops non-zero at the first step that fails. It runs
wherever the Docker command reaches the daemon: on the host, in the
deployer's container with the host's socket, or on another machine with
`DOCKER_HOST`. Swarm's tasks are judged settled by the daemon's clock, not
the script's.

0. render every stack and look for every secret and image, changing
   nothing;
1. make the network `nommie-<environment>-grafana`, which Caddy shares
   with Grafana, when it is missing, and on a first deploy the main stack,
   so that Postgres and the network exist; the backends restart until the
   migration has run. A deploy does nothing else for monitoring;
2. wait until Postgres is healthy;
3. the migration job, and its result;
4. the main stack, waiting until every service runs as many tasks of its
   new spec as it has replicas, each running for at least five seconds,
   with no update under way. Every service of the main stack rolls back
   an update that fails: Swarm restores its definition from before the
   deploy, the backends' rollback starting a backend before it stops one,
   as their update does. The deploy waits for the rollback to end, up to
   120 seconds from when it first sees one (`ROLLBACK_TIMEOUT`), holding
   the lock, then fails naming each service rolled back, or still rolling
   back as a timeout, and runs no later step. A rollback of Caddy, after a
   change of its image or environment, can take over a minute, with the
   site down: Swarm sometimes waits a fixed minute for a task of Caddy's
   restart policy that it never places, its port being in host mode. An
   update or a rollback that
   Swarm pauses fails the deploy, naming the service and the state, as
   soon as no other service is rolling back, without waiting for other
   updates.
   Once the stack has converged, the deploy copies the Caddyfile and the
   environment's `dynamic-dns.*` and `grafana-site.*` into Caddy's volume
   through its one running container, unless that set is already there,
   and has Caddy reload them, which drops no connection. When Caddy
   accepts the set, `current` names it and every other set is removed.
   When it refuses, it goes on serving the set from before and `current`
   is unchanged; the deploy removes the set it copied and fails within
   seconds, naming the Caddy service with Caddy's own error, and runs no
   later step. A deploy by a person is then held, since its update of the
   main stack has set the label;
5. the publish job, and its result;
6. the page and a signed-out `GetMe`, asked through Caddy at the site's
   name and port but on the host's own address, for up to 180 seconds:
   on a first deploy Caddy waits for the DNS challenge. Many home routers do
   not pass a request for their own outside address back in, so being
   reachable from outside is checked by hand. `GetMe` is sent with no
   compatibility number and no session, and must answer with the API's own
   error, whichever refusal it is: its detail, of type
   `nommie.v1.ErrorDetail`, is written only by a backend, so the answer is
   known to come from one. The
   certificate is verified unless the address is on `localhost`. It is
   asked from a container of the deployer's image on the host's network
   (`deploy/ask-site`), where `127.0.0.1` is the daemon's host and the
   request goes through the published port, wherever the deploy runs;
7. where the environment polls, wait up to 60 seconds for the poller to
   run. Step 4 passes over the poller, so that one that does not start
   never keeps the front end from being published. A poller whose update
   Swarm rolled back or paused fails this step at once, although the
   poller restored runs: it runs the version before.

A rollback swaps steps 4 and 5: the front end is published before the
backends are replaced, so that no page is newer than the backend that
answers it. The script calls a deploy a rollback when the target backend
image's `nommie.commit-time` is lower than that of the image the backend
service runs (`deploy/order`); equal times are ordinary. It reads the
service, not the site, so it works when the site is down, and needs no git
history. `main` is linear and only GitHub commits to it, by squash, so time
order is commit order. An image with no commit time gets the ordinary
order, which the script says. The migration still runs first, so that one that fails
leaves everything as it was; an older migration step changes nothing in a
newer schema, since the migration library passes over migrations it does
not know.

The one-shot steps are stacks of their own because a stack deploy runs
every job in the stack again beside every service's update: a job in the
main stack would run during the backends' update, not before or after it
(`docs/adr/0036-a-script-orders-a-deploy-each-one-shot-step-a-stack.md`).
A job, or the wait of step 4, that has not finished in 120 seconds has
failed. A failed migration leaves the backends as they were.

Backends are updated one at a time, a new one started and healthy before an
old one stops. Each has fifteen seconds to stop, above the server's own ten.

The publish step, `deploy/publish`, copies the new assets into the volume
Caddy serves, then replaces `index.html`, each by a rename, so no page names
a file not yet there or half written. A page loaded before the deploy still
names its own build's files, so they stay for thirty days after the build is
replaced. A file's modification time records when it was last part of the
current build: the step dates the replaced build's files, which
`.meta/published` in the volume lists, to now, then removes every file dated more
than thirty days ago. Without the list, every file already there counts as
replaced just now. Files are removed only by a publish.

## What Caddy serves

`deploy/Caddyfile` serves every environment; its address comes from the
Caddy service's `SITE_ADDRESS`. A deploy hands it to the running Caddy by a
reload (above, "Caddy's image").

- `/api/*` goes to the backends by the service's name, unbuffered so a
  stream's messages pass at once. Swarm picks a backend for each
  connection, only one that is healthy and not stopping, and Caddy keeps
  no connection for reuse, so Swarm picks for every call. A kept
  connection would bypass that choice: a call written on one as its
  backend stops is lost, and Caddy never resends a POST
  (`docs/adr/0062-caddy-makes-a-new-connection-to-the-backends-for-every-call.md`).
- `/healthz` and `/readyz` answer 404: they are for Swarm's health checks.
  So does `/.meta`, the folder in the volume where the publish step keeps
  its own records.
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
which they share with Grafana alone. Port 8080 is
left to the development server.

## Signing in on local staging

The backends and the browser both reach the fake provider at
`http://fakeidp.localhost:8091`. A name under `.localhost` is loopback in a
browser and on this machine; inside the stack a network alias makes it the
provider. The provider runs with `-beyond-loopback`, since its container's
address is not loopback, and `-issuer`, since it is not reached at its
listening address. It serves Grafana as a second client, with `-client`,
and has the same alias on the network it shares with Grafana, so Grafana
reaches it at the address the browser uses. The server accepts a plain-http provider only for a site
on this machine, so it can never sign in to a public one.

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
host's disk. Neither listens on any port: a deployer is started, by a person or the poller, and
exits; the poller only asks the registry and Docker.

## Public staging

Public staging is down while the development machine is off or asleep.

### Setting it up

Once, by whoever runs the site, who types every value and credential:

1. At Cloudflare, an API token limited to the site's zone, with Zone Read
   and DNS Edit. Public staging's own, not production's.
2. At Google, an OAuth client of the web type, with the redirect address
   `https://<the site's name>/api/auth/callback/google`.
3. The values, written in a copy of `deploy/public.env.example` named
   `deploy/<environment>.env` and stored (above):

   ```
   deploy/values staging set < deploy/staging.env
   ```

   Keep the copy off the machine, and delete it here.
4. The four secrets, each pasted at a silent prompt, so that it is never
   written to a file or the shell's history, and holds no newline:

   ```
   for name in database_owner_password database_password google_client_secret cloudflare_api_token; do
     read -rsp "$name: " value && echo &&
       printf '%s' "$value" | docker secret create "nommie-staging_$name" - >/dev/null
   done; unset value
   ```

   Keep a copy of the secrets somewhere safe off the machine, if wanted:
   every one of them can be made again (below).
5. The router forwards TCP 443 to the development machine, and the
   machine's firewall lets it in. Port 80 may be forwarded too, for the
   redirect to https. Ports 8443 and 8091 are never forwarded: the fake
   provider signs in anyone.

### Deploying

A version is the name of a git tag, and is written nowhere else but in the
label a deploy records (below): `vYYYY.M.N`,
the Nth release of a month, such as `v2027.3.1`, or `vYYYY.M.N-rc.N`, a
candidate for one. The tag names a commit of `main`. Pushing it adds the
version to the commit's published images (below), and the version's
deployer then deploys it, on the host, which needs nothing but Docker:

```
git tag v2027.3.1 <commit>
git push origin v2027.3.1
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:v2027.3.1 deploy staging
```

The deployer is the image `nommie-deployer` of the commit: its `deploy/`
folder, run once and exiting. It deploys the images of the tag it was built
with, whatever name it was started under. For a public environment it first
brings them to the host with `deploy/pull-images`; for `local`, or a
deployer built from uncommitted work, it asks no registry. Its other
commands are `resume`, `unlock`, `values`, `status` and `poll` (`--help`). A version tagged
before the deployer existed, up to `v2026.12.6`, has none, and cannot be
deployed by `deploy-version` either.

From a checkout, `deploy/deploy-version staging v2027.3.1` does the same.
It refuses a tag that is not on `origin`, a local tag that names another
commit than `origin`'s, and a commit that is not on `origin/main`, and an
environment with no stored values. It then checks the commit out in a
temporary clone, whatever state the checkout it is run from is in. The
clone's `deploy/pull-images` brings the commit's published images to the
host, and its own `deploy/deploy` deploys them. The clone is removed however
the command ends, short of being killed outright. On `local` the clone's
`scripts/build-images` builds the images instead. With
`DOCKER_HOST=ssh://<host>` it deploys to another machine's Docker, which
needs no checkout and no git.

A version that removes from the schema is tagged only once the version
before it runs everywhere it will be deployed: the removal check compares
with the highest version alone, and a deploy that skips the one between
runs its old backend against a schema without what it reads. To check a
jump, in a checkout of the version to deploy:

```
scripts/check-removals <the version now running>
```

#### The hold

Every deploy records on the backend service, in the label
`nommie.started-by`, who started it: `manual`, a person, unless
`DEPLOY_STARTED_BY=automatic` was set; any other value is refused. A deploy
by a person holds the environment at that version. `deploy/resume
<environment>` (the deployer's `resume <environment>`) sets the label to
`automatic` and restarts nothing; the next deploy that does not say it is
automatic sets it back. The poller deploys nothing while it is held.

A deploy by a person whose update of the main stack fails holds too. A
rollback restores the whole definition from before, the label included, so
the deploy sets the label to `manual` again and says that the environment
is held: the poller must not act while a person sees to the failure. It
sets it only on a backend that has settled, since setting a label is an
update of the service to Swarm; a paused backend carries this deploy's
`manual` already. When the backend's update or rollback has not ended, or
its rollback stopped paused, the deploy leaves it alone and says that the
environment may not be held, since an update that fails later is rolled
back to the label before: `deploy/status` shows whether it is. An
automatic deploy that fails leaves the label as Swarm left it.

A deploy also records, in the label `nommie.version`, the version it was
started as, which `deploy/status` prints on its line `version:`.
`deploy/deploy` takes it from `DEPLOY_VERSION`: a version name, `none` when
unset or empty, or `unknown`; anything else is refused.
`deploy-version` gives it the version it was asked for. The deployer gives
it the tag of the name its own container was started under, which Docker
says: a version's tag, `none` for any other tag, such as a commit, or for
none, and `unknown` when Docker cannot say, the deploy going on. A
`DEPLOY_VERSION` passed to the deployer is not used, and the deployer must
not be started with `--hostname` or `--network host`, since it finds its
container by the host name Docker gives it. One commit may carry several
versions; the label is the one the deploy was started as, so a release
tagged on the commit of a candidate that runs leaves `version:` at the
candidate: the poller, which compares commits, deploys nothing for it. Like the hold, it
belongs to the service, so a deploy that changes only the label replaces no
backend, and a rollback restores it with the image. A version whose
`deploy/stack.yaml` predates the label records none, so a service deployed
by one, as a rollback to an old commit may be, shows `unknown`.

Check that the site runs the commit, then from a device outside the home
network that it opens:

```
curl https://<the site's name>/api/version
```

#### Polling

The poller is the main stack's service `poller`, a container of the
deployed version's deployer image running `deploy/poll`, so that every
deploy replaces it. Every 60 seconds it lists the backend image's tags in
the registry, every page, and takes the highest version the environment
accepts. When that version's deployer was built from another commit than
the backend runs, nothing holds the environment, no deploy is running and
the lock is free, it starts that deployer as a container of its own,
`nommie-<environment>-automatic-deploy`, which deploys exactly as one
started by hand, with `DEPLOY_STARTED_BY=automatic` and the number of
backends the service has. The deploy goes on in that container while the
deploy replaces the poller.

Two stored values set it, with no default:

| Value | Words |
|---|---|
| `SITE_DEPLOYS` | `poll`: the poller runs; `manual`: it has no replica |
| `SITE_ACCEPTS` | `candidates`: every version; `releases`: full versions alone |

Local staging never polls: its poller has no replica, as `0/0` in
`docker service ls` shows. To turn polling on, store the values with
`SITE_DEPLOYS=poll`, deploy a version by hand, which starts the poller,
then `resume`. A deploy waits up to 60 seconds for the poller after the
check of the site, and fails, saying that the site runs the new version,
when it does not start. A version that predates the poller has none, and
its deploy removes the poller's service: polling starts again with the
next deploy by hand of a version that has one.

Before it starts a version, the poller records it in the config
`nommie-<environment>_automatic-deploy`, and it never starts a recorded
version again, so one whose deploy fails is not tried again: a newer
version, or a deploy by a person, follows. A container that Docker fails to
start never ran, so its record is removed and the next look tries again. A deploy by hand of the failed
version holds the environment; `resume` once the site is right. After a
deploy by hand of an older version and `resume`, the site stays there
until a newer version is tagged.

Nothing sends a message when an automatic deploy fails. `status` and the
poller's log say what happened, and the deploy's container is kept, until
the next automatic deploy, for its exit code and log:

```
docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/robpatriot/nommie-deployer:<version> status staging
docker service logs nommie-staging_poller
docker logs nommie-staging-automatic-deploy
```

The poller logs a line only when what it finds changes.

#### Publishing

CI publishes a commit's images to GitHub's container registry (GHCR) only
once every job of its push to `main` has passed: the `publish` job pushes
the images `staging-build` built and `staging-deploy` and
`staging-browser` tested, and builds nothing. A
published image is therefore the proof that CI passed, and is the only one
a deploy asks for. A merge is no evidence: work merges before
`release-test`, which deploys versions on local staging, has run. A commit
that changed documents alone has no images: tag the commit that changed
code. GHCR now and then fails a push with "unknown blob", a fault of its
own: run the `publish` job again, which pushes only what is missing.

A tag in the registry is written once. `scripts/publish-images` and
`scripts/publish-version` ask the registry about every name first
(`deploy/ask-registry`), leave a tag that is there, and push nothing when
any answer is `denied` or `unknown`: only `absent` shows that nothing would
be overwritten. The backend is written last, so that its tag means the
others are there. Asking and pushing are not one step: two runs on `main`
that both rebuilt Caddy after a change to its Dockerfile can both find its
tag absent, and the second push then replaces the first. Both images passed
CI; a version already tagged on the first then fails in the release
workflow with "names another digest". Pushing a version's tag runs
`.github/workflows/release.yml`, which adds the version as a tag to all
four images: Caddy, the front end, the deployer and the backend; a version pushed before its commit's images are published
fails there, and the job is run again by hand.

The package `nommie-deployer` is set public by hand once, as the others
were; until then a deploy is refused as denied.

`deploy/pull-images` asks about all four images first, and refuses when
any is absent, naming the three causes (CI has not finished, a job failed,
or the commit changed documents alone), or denied, which usually means a
package is still private. When the registry cannot be reached, or Docker
fails to pull an image it has, it goes on with the image on the host
and says so. An answer of absent or denied is always obeyed. A version
whose commit predates published images is refused.

`REGISTRY_USER` and `REGISTRY_PASSWORD`, when set, are passed to the
registry for its token; the packages are public, so a deploy needs neither.

#### Rolling back

Tag the earlier commit with a new version and deploy it with its own
deployer, which runs the older commit's scripts. Its images are pulled
again, or taken from the host if the registry cannot be reached; the deploy
publishes before it replaces the backends (above). A rollback
goes one deploy back only. The database is not rolled back: the earlier
backends run on the schema as it is.

If the backends' update then fails, Swarm restores the newer backends and
the older front end stays published, which the deploy says. A newer backend
serves the older page, unless it raised its compatibility number since,
when the page asks to reload and gets itself again until the next deploy.

#### Deploying images built elsewhere

When the registry cannot serve the images, build a clean checkout of the
commit under the published names on any machine, load the four images onto
the host and deploy them with that commit's deployer, asking no registry:

```
tag=$(scripts/build-images --public | tail -n 1)
caddy=$(sha256sum deploy/Dockerfile.caddy | cut -c1-12)
p=ghcr.io/robpatriot
docker save $p/nommie-caddy:$caddy $p/nommie-frontend:$tag $p/nommie-deployer:$tag \
  $p/nommie-backend:$tag | ssh <host> docker load
ssh <host> docker run --rm -v /var/run/docker.sock:/var/run/docker.sock \
  $p/nommie-deployer:$tag deploy staging --images-on-host
```

`--images-on-host` says in the log that no registry was asked, and every
image must then be on the host, or the deploy is refused naming each one
missing. Without it an answer of absent refuses a deploy, so that an
untested commit cannot pass for a published one unnoticed; an automatic
deploy can never pass it. In an emergency, `--allow-dirty` beside
`--public` builds a checkout with local changes. A clean build has the
name the published image would have; the next pull replaces it.

On the host itself, a clone with git and Docker builds and deploys in one
step, with the same flag's effect:

```
IMAGE_TAG=$(scripts/build-images --public | tail -n 1) deploy/deploy staging
```

### Taking it down

```
docker stack rm nommie-staging-publish nommie-staging-migrate nommie-staging
```

The volumes and the secrets are kept.

### Replacing a secret

A secret cannot be changed in place. Take the site down as above, remove the
secret with `docker secret rm`, make it again, and deploy: under a minute
down. The restricted role's password takes effect with that deploy, since
the migration step sets it on every run. A new Google client secret or
Cloudflare token is made at the provider first.

The owner's password is the exception: Postgres takes it only when its
volume is new, so changing it also means changing it in the database, with
`ALTER ROLE nommie PASSWORD '…'`. Inside the Postgres container a
connection over the socket needs no password, so this works even when the
old one is lost:

```
docker exec -it $(docker ps -q --filter name=nommie-staging_postgres) psql -U nommie -d nommie
```

### Changing the allowlist or another value

Print the values to a file, edit it, store it and deploy again, then
delete the file from the host:

```
deploy/values staging show > deploy/staging.env
deploy/values staging set < deploy/staging.env
```

The allowlist is checked only when an account is created.

### A changed schema

While the schema is edited in place before go-live, a deploy of a changed
schema needs a new database: take the site down, remove the volume
`nommie-staging_postgres-data`, then deploy. Keep
`nommie-staging_caddy-data`, which holds the certificate: Let's Encrypt
limits how often one is issued for a name.

### Removing from the schema

During a deploy the old backend and the new one share one database, and the
migration runs before either is replaced. So a migration removes a table or
a column only once the version already deployed has stopped using it: a
removal waits one release.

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
