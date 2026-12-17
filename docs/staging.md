# Staging

The whole site as production runs it: Caddy, the backends and Postgres as a
Docker Swarm stack, from the production images, on the development machine.
There are two, beside development (`just dev`) and each other:

- **Local staging**, stack `nommie-local`, serves `https://localhost:8443`
  and signs in through the fake identity provider. CI runs it on every
  change.
- **Public staging**, stack `nommie-staging`, serves a real name on port 443
  with a Let's Encrypt certificate and signs in through Google. It is
  deployed by hand.

## Commands

| Command | What it does |
|---|---|
| `just staging` (`scripts/staging up`) | Builds the images from the working tree, makes local staging's secrets if they are missing, and deploys local staging |
| `just staging-down` | Removes local staging's stacks; the data and the secrets are kept |
| `just staging-reset` | `down`, then removes the data and the secrets |
| `just build-images` (`scripts/build-images`) | Builds the images alone; `--public` under the published names |
| `deploy/deploy-version <environment> <version>` | Deploys the commit a version's tag names: built on `local`, pulled from the registry elsewhere (below) |
| `IMAGE_TAG=<tag> deploy/deploy <environment>` | Deploys images already on the machine |
| `deploy/pull-images <commit>` | Pulls a commit's published images (below) |
| `deploy/ask-registry <image>` | Says whether the registry has an image: `present <digest>`, `absent`, `denied` or `unknown` |
| `scripts/publish-images <commit>`, `scripts/publish-version <version>` | Publish a commit's images, and add a version to them; run by CI (below) |
| `scripts/test e2e` | Resets local staging, starts it with two backends and runs the end-to-end tests: `--deploy` the staging check alone, `--browser` the browser test alone; `--release`, named alone, deploys versions (`docs/testing.md`) |
| `scripts/check-environments` | Checks that the stacks differ only where they may (below); `scripts/lint` runs it |

`BACKEND_REPLICAS` sets the number of backends for `up`, `deploy/deploy` and
`deploy/deploy-version`, one when unset.

Staging needs a swarm, kept to this machine. `up` refuses to start without
one and prints the command:

```
docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
```

There is one local staging for the machine. Its stack name and ports are
fixed, so whichever checkout runs `up` replaces what was deployed, and a
worktree has none of its own. A lock, `/tmp/nommie-local.lock`, lets one
`scripts/staging` command or `deploy/deploy-version local` run at a time; a
second says that staging is busy. Every environment has such a lock.

## The files

`deploy/stack.yaml` defines `postgres`, `backend` and `caddy` once, with
everything that does not differ between environments. One file of
differences is added to it:

| Environment | File of differences | Values |
|---|---|---|
| `local` | `stack.local.yaml`: the address, the fake provider's settings, port 8443 and the `fakeidp` service | none |
| any other name | `stack.public.yaml`: the address, Google's settings, the allowlist, the admin, the DNS record, ports 80 and 443 | `deploy/<name>.env` |

`deploy/deploy` finds them by that rule, so production needs only
`production.env` in `deploy/` and its secrets. A public environment is refused
without its values file. The values are `SITE_` variables, listed with
made-up values in `deploy/public.env.example`. Every one must be set, and
`SITE_ALLOWED_EMAILS` must be written even when empty, since empty lets
anyone sign up. Values files are ignored by git, because the repository is
public and they hold the site's name and personal emails. Keep a copy off
the machine with the environment's credentials.

The script reads only the values file. It unsets every `SITE_` variable
before reading it, and the stack files read nothing else from the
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
Caddy changed. CI keeps it in its cache. Dependabot does not cover it:
update its versions by hand.

The dynamic DNS block is in `deploy/dynamic-dns.public`, which the Caddyfile
imports into its global options. Local staging imports
`deploy/dynamic-dns.local`, a comment alone, so it never changes the real
record. Caddy serves HTTP/1.1 and HTTP/2 only, so it advertises no HTTP/3 on
a UDP port no stack publishes.

## The images

`scripts/build-images` builds the images from Dockerfiles in `deploy/`:

| Image | Holds |
|---|---|
| `nommie-backend` | The server, the migration runner and `cmd/healthcheck`, on a base with no shell, as a non-root user. Never the fake provider |
| `nommie-frontend` | The front end's build, made inside the image's build, and the publish step |
| `nommie-fakeidp` | The fake identity provider |
| `nommie-caddy` | Caddy and its plugins (above) |

Each carries the label `org.opencontainers.image.source`, which links a
published package to the repository. It is written in each Dockerfile, so
that Caddy's tag, a hash of its Dockerfile, changes with it.

Local staging runs them under these names. A public environment runs the
backend, the front end and Caddy under the registry's prefix, written once
in `deploy/registry`: `ghcr.io/robpatriot/nommie-backend`, and so on. The
fake provider is never published. The two names keep a local build from
passing for a published image while the registry is down, since this
machine holds both stagings. `deploy/deploy` sets `IMAGE_PREFIX`, which the
stack files put before each name, and looks for every image before it
changes anything, naming each one missing in full. It pulls nothing.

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
the machine, and stops non-zero at the first step that fails:

0. render every stack and look for every secret and image, changing
   nothing;
1. on a first deploy, the main stack, so that Postgres and the network
   exist; the backends restart until the migration has run;
2. wait until Postgres is healthy;
3. the migration job, and its result;
4. the main stack, waiting until every service runs as many tasks of its
   new spec as it has replicas, each running for at least five seconds,
   with no update under way. An update that Swarm pauses or rolls back
   fails the deploy at once, naming the service and the state;
5. the publish job, and its result;
6. the page and a signed-out `GetMe`, asked through Caddy at the site's
   name and port but on this machine's own address, for up to 180 seconds:
   on a first deploy Caddy waits for the DNS challenge. Many home routers do
   not pass a request for their own outside address back in, so being
   reachable from outside is checked by hand. `GetMe` must answer with the
   API's own error, so the answer is known to come from a backend. The
   certificate is verified unless the address is on `localhost`.

A rollback swaps steps 4 and 5: the front end is published before the
backends are replaced, so that no page is newer than the backend that
answers it. The script calls a deploy a rollback when the target tag's
commit is an ancestor of the one in the running backend service's image tag
(`deploy/order`); it reads the service, not the site, so it works when the
site is down. A tag that is not a whole commit, such as a `-dirty-` one,
gets the ordinary order, and so do two commits git cannot compare, which
the script says. The migration still runs first, so that one that fails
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
Caddy service's `SITE_ADDRESS`.

- `/api/*` goes to the backends by the service's name, unbuffered so a
  stream's messages pass at once. Swarm picks a backend for each
  connection.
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

Only Caddy publishes ports, and on local staging the fake provider; Postgres
and the backends are reachable only on the stack's network. Port 8080 is
left to the development server.

## Signing in on local staging

The backends and the browser both reach the fake provider at
`http://fakeidp.localhost:8091`. A name under `.localhost` is loopback in a
browser and on this machine; inside the stack a network alias makes it the
provider. The provider runs with `-beyond-loopback`, since its container's
address is not loopback, and `-issuer`, since it is not reached at its
listening address. The server accepts a plain-http provider only for a site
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

## Public staging

Public staging is down while the development machine is off or asleep.

### Setting it up

Once, by whoever runs the site, who types every value and credential:

1. At Cloudflare, an API token limited to the site's zone, with Zone Read
   and DNS Edit. Public staging's own, not production's.
2. At Google, an OAuth client of the web type, with the redirect address
   `https://<the site's name>/api/auth/callback/google`.
3. `staging.env` in `deploy/`, copied from `deploy/public.env.example`, with the
   real values.
4. The four secrets, each pasted at a silent prompt, so that it is never
   written to a file or the shell's history, and holds no newline:

   ```
   for name in database_owner_password database_password google_client_secret cloudflare_api_token; do
     read -rsp "$name: " value && echo &&
       printf '%s' "$value" | docker secret create "nommie-staging_$name" - >/dev/null
   done; unset value
   ```

   Keep a copy of the secrets and of `staging.env` somewhere safe off the
   machine, if wanted: every one of them can be made again (below).
5. The router forwards TCP 443 to the development machine, and the
   machine's firewall lets it in. Port 80 may be forwarded too, for the
   redirect to https. Ports 8443 and 8091 are never forwarded: the fake
   provider signs in anyone.

### Deploying

A version is the name of a git tag, and is written nowhere else: `vYYYY.M.N`,
the Nth release of a month, such as `v2027.3.1`, or `vYYYY.M.N-rc.N`, a
candidate for one. The tag names a commit of `main`:

```
git tag v2027.3.1 <commit>
git push origin v2027.3.1
deploy/deploy-version staging v2027.3.1
```

`deploy-version` refuses a tag that is not on `origin`, a local tag that
names another commit than `origin`'s, and a commit that is not on
`origin/main`. It then checks the commit out in a temporary clone, whatever
state the checkout it is run from is in. The clone's `deploy/pull-images`
brings the commit's published images to this machine, and its own
`deploy/deploy` deploys them. Only `staging.env` comes from the checkout,
linked into the clone. The clone is removed however the command ends, short
of being killed outright. On `local` the clone's `scripts/build-images`
builds the images instead.

Check that the site runs the commit, then from a device outside the home
network that it opens:

```
curl https://<the site's name>/api/version
```

#### Publishing

CI publishes a commit's images to GitHub's container registry (GHCR) only
once every job of its push to `main` has passed: the `publish` job pushes
the images the `staging` job built and tested, and builds nothing. A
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
three images; a version pushed before its commit's images are published
fails there, and the job is run again by hand.

`deploy/pull-images` asks about all three images first, and refuses when
any is absent, naming the three causes (CI has not finished, a job failed,
or the commit changed documents alone), or denied, which usually means a
package is still private. When the registry cannot be reached, or Docker
fails to pull an image it has, it goes on with the image on this machine
and says so. An answer of absent or denied is always obeyed. A version
whose commit predates published images is refused.

`REGISTRY_USER` and `REGISTRY_PASSWORD`, when set, are passed to the
registry for its token; the packages are public, so a deploy needs neither.

#### Rolling back

Tag the earlier commit with a new version and deploy it. Its images are
pulled again, or taken from the machine if the registry cannot be reached;
the deploy publishes before it replaces the backends (above). A rollback
goes one deploy back only. The database is not rolled back: the earlier
backends run on the schema as it is.

#### Deploying by hand

When the registry cannot serve the images, build a clean checkout of the
commit under the published names and deploy them:

```
IMAGE_TAG=$(scripts/build-images --public | tail -n 1) deploy/deploy staging
```

In an emergency, `--allow-dirty` beside `--public` builds a checkout with
local changes. A clean build has the name the published image would have;
the next pull replaces it.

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

Edit `staging.env` in `deploy/` and deploy again. The allowlist is checked only
when an account is created.

### A changed schema

While the schema is edited in place before go-live, a deploy of a changed
schema needs a new database: take the site down, remove the volume
`nommie-staging_postgres-data`, then deploy. Keep
`nommie-staging_caddy-data`, which holds the certificate: Let's Encrypt
limits how often one is issued for a name.
