# Local staging

The whole site on the development machine, as production runs it: Caddy,
the backends and Postgres as a Docker Swarm stack, from the production
images. It serves `https://localhost:8443` and signs in through the fake
identity provider. Development (`just dev`) is separate and runs beside it.

## Commands

| Command | What it does |
|---|---|
| `just staging` (`scripts/staging up`) | Builds the images from the working tree and deploys them |
| `just staging-down` | Removes the stacks; the data is kept |
| `just staging-reset` | `down`, then removes the data and every image tagged `-dirty-` |
| `just build-images` (`scripts/build-images`) | Builds the images alone |
| `scripts/test e2e` | Resets staging, starts it with two backends and runs the end-to-end tests: `--deploy` the staging check alone, `--browser` the browser test alone (`docs/testing.md`) |

`BACKEND_REPLICAS` sets the number of backends for `up`, one when unset.

Staging needs a swarm, kept to this machine. `up` refuses to start without
one and prints the command:

```
docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
```

There is one local staging for the machine. Its stack name and ports are
fixed, so whichever checkout runs `up` replaces what was deployed, and a
worktree has none of its own. A lock lets one `scripts/staging` command run
at a time; a second says that staging is busy.

Staging reads nothing from `.env`. The stack files read only `IMAGE_TAG`,
`BACKEND_REPLICAS`, `STACK`, `CADDYFILE_HASH` and `MIGRATE_DATABASE_URL`,
none of which development sets.

## The images

`scripts/build-images` builds three, each from a Dockerfile in `deploy/`:

| Image | Holds |
|---|---|
| `nommie-backend` | The server, the migration runner and `cmd/healthcheck`, on a base with no shell, as a non-root user. Never the fake provider |
| `nommie-frontend` | The front end's build, made inside the image's build, and the publish step |
| `nommie-fakeidp` | The fake identity provider |

Each is tagged with the full commit, and the tag is the last line the
command prints. A checkout with uncommitted changes or untracked files is
refused unless `--allow-dirty` is given, which tags the images
`<commit>-dirty-<UTC time>`: no image claims a commit it was not built from,
and each dirty build has a name of its own, without which Swarm would not
update a service. Only `scripts/staging up` passes it. No image is tagged
`latest`. The Go, Node and pnpm versions come from `go.mod`, `.nvmrc` and
`web/package.json`.

The three are built at once, from the list in `deploy/images.hcl`. The two
Go builds share BuildKit caches of modules and compiled packages, as do all
checkouts on the machine, so a rebuild after a small change takes seconds.
`docker builder prune` clears them with the rest of the build cache.

## The stacks

`deploy/stack.yaml` defines `postgres`, `backend` and `caddy` once, with
nothing that differs between environments; `deploy/stack.local.yaml` adds
local staging's settings, throwaway credentials, ports and the `fakeidp`
service. The stack is `nommie-local`. The migration and the publish step
are stacks of their own, `nommie-local-migrate` and `nommie-local-publish`.

Only Caddy (8443) and the fake provider (8091) publish ports; Postgres and
the backends are reachable only on the stack's network. Port 8080 is left
to the development server.

## A deploy

`IMAGE_TAG=<tag> deploy/deploy local` deploys images already built, and
stops non-zero at the first step that fails:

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
   address, for up to thirty seconds. `GetMe` must answer with the API's
   own error, so the answer is known to come from a backend. The
   certificate is verified unless the address is on `localhost`.

The one-shot steps are stacks of their own because a stack deploy runs
every job in the stack again beside every service's update: a job in the
main stack would run during the backends' update, not before or after it
(`docs/adr/0036-a-script-orders-a-deploy-each-one-shot-step-a-stack.md`).
A job, or the wait of step 4, that has not finished in 120 seconds has
failed. A failed
migration leaves the backends as they were.

Backends are updated one at a time, a new one started and healthy before an
old one stops. Each has fifteen seconds to stop, above the server's own ten.

The publish step copies the new assets into the volume Caddy serves, then
replaces `index.html` by a rename, so no page names a file not yet there.
It removes nothing: a page loaded before the deploy still names its files.

## What Caddy serves

`deploy/Caddyfile` serves every environment; its address comes from the
Caddy service's `SITE_ADDRESS`.

- `/api/*` goes to the backends by the service's name, unbuffered so a
  stream's messages pass at once. Swarm picks a backend for each
  connection.
- `/healthz` and `/readyz` answer 404: they are for Swarm's health checks.
- A file under `/assets/` is served with
  `Cache-Control: public, max-age=31536000, immutable`; a missing one is a
  404.
- Any other path is the app's page, `no-cache`, which the app routes.
- Responses are compressed when the caller accepts it.

## Signing in

The backends and the browser both reach the fake provider at
`http://fakeidp.localhost:8091`. A name under `.localhost` is loopback in a
browser and on this machine; inside the stack a network alias makes it the
provider. The provider runs with `-beyond-loopback`, since its container's
address is not loopback, and `-issuer`, since it is not reached at its
listening address. The server accepts a plain-http provider only for a site
on this machine, so it can never sign in to a public one.

A Swarm service cannot publish a port on loopback alone, so another machine
on the same network can sign in to local staging as anyone. Its data is
throwaway, and no router forwards its ports.

A program signs in as `docs/sign-in.md` shows, against
`https://localhost:8443`, without verifying the certificate. Every caller
reaches the backends from Docker's gateway, so all share one rate limit.

## Who runs as root

| Container | User |
|---|---|
| backend, migration, fake provider | `nonroot`, from the image |
| publish step | 65532, from the image; a new volume takes the owner of the folder it is mounted over |
| Postgres | its own user; only the init process is root |
| Caddy | root: the stock image runs so. Whether a custom image is built is decided with public staging |

