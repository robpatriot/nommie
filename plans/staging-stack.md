# Local staging: the whole stack on Docker Swarm

## Goal

Run the whole site on the development machine as production will run it:
Caddy, the backends and Postgres as a Docker Swarm stack, from the
production images, with the migration and the publishing of the front end as
one-shot jobs that a deploy script runs in order. This is **local staging**:
`https://localhost:8443`, signing in through the fake identity provider. One
command builds the images, one starts staging, and one check, run in CI on
every change, shows that the stack works.

Staging is built in two steps. This unit is the first. The second, **public
staging**, has its own design session and is not built here: the same stack
under a real name on port 443, with Google sign-in, a real certificate and
credentials in Swarm's secret store. This unit is shaped so that public
staging adds a file of differences and changes little.

The front end's browser test of a complete game against two backends runs on
local staging, so this unit unblocks it.

### Background

- A throwaway spike proved the approach on this machine. Its findings are in
  `docs/setup/deployment-stream.md` ("The Swarm spike: done"); read that
  section first. Its files are on the unmerged branch `origin/spike-swarm`
  under `spike/`: read one with `git show origin/spike-swarm:spike/deploy`.
  They are a proven starting point, not a design: the spike's settings, tags
  and names were for the spike alone.
- The decisions behind the stack are in `docs/rewrite/decisions.md`: "Caddy
  as the single front door", "Designed for horizontal scaling from the
  start", "Task runner, toolchains and environment" and "Deployment" (its
  sections "Building", "Images and containers", "Docker Swarm", "Migrations"
  and "Publishing the frontend").
- The machine keeps an active swarm (`docker info --format
  '{{.Swarm.LocalNodeState}}'` prints `active`), started with
  `docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377
  --data-path-addr 127.0.0.1`.

## Acceptance criteria

Each criterion names what shows it: **check** is the staging check
(`scripts/test staging --integration`), **unit** is a Go unit test, **hand**
is a check made once by hand before the unit is presented, its result
recorded in Notes.

Building the images

1. On a checkout with nothing uncommitted and no untracked file,
   `scripts/build-images` builds `nommie-backend`, `nommie-frontend` and
   `nommie-fakeidp`, each tagged with the full forty-character commit, and
   prints that tag alone as the last line of its standard output. (the CI
   job's log: it runs the command on a clean checkout. It cannot be shown
   by hand while the unit is uncommitted)
2. With an uncommitted change or an untracked file that git does not ignore,
   `scripts/build-images` exits non-zero, names the reason and builds
   nothing. (hand)
3. In the same state, `scripts/build-images --allow-dirty` builds the three
   images from the working tree, tagged
   `<commit>-dirty-<YYYYMMDDTHHMMSS>`, the time in UTC, and prints that tag. Two runs a second
   or more apart give different tags. (hand)
4. No image under `nommie-backend`, `nommie-frontend` or `nommie-fakeidp`
   is tagged `latest`. (hand: `docker image ls` after a build)
5. The backend image holds the server, the migration runner and the health
   check and nothing of the fake identity provider; it has no shell
   (`docker run --rm --entrypoint /bin/sh <image>` fails to start) and its
   configured user is not root (`docker image inspect --format
   '{{.Config.User}}'`). (hand)

The health check program

6. `cmd/healthcheck` exits 0 when `GET /readyz` on the address it is given,
   a host and port such as `localhost:8080` as its one argument, answers with a 2xx status, and 1, with a line on standard error, when the
   status is anything else, when nothing listens there, or when no answer
   comes within three seconds. With no argument it asks `localhost:8080`.
   (unit)

The fake identity provider

7. `cmd/fakeidp` still refuses a listening address that is not loopback
   unless `-beyond-loopback` is given, with the message it gives today.
   (unit)
8. With `-beyond-loopback -addr :8091 -issuer http://fakeidp.localhost:8091`
   it listens on every address, and its discovery document
   (`/.well-known/openid-configuration`) names
   `http://fakeidp.localhost:8091` as the issuer and as the base of every
   endpoint. Without `-issuer` the issuer is `http://` followed by `-addr`,
   as today. (unit)

Starting staging

9. With no swarm active, `scripts/staging up` exits non-zero, prints the
   `docker swarm init` command above and changes nothing. It never starts a
   swarm itself. (hand, in CI's log or on a machine without a swarm; if
   neither is practical, by reading: record which in Notes)
10. After `scripts/staging reset`, `scripts/staging up` exits 0, and
    `GET https://localhost:8443/` then answers 200 with the app's page (its
    body holds `<div id="root">`). (check)
11. Local staging publishes ports 8443 and 8091 and no other, so `just dev`
    runs beside it. With staging up, `scripts/test backend --integration`
    passes. (hand)

What Caddy serves

12. A call of the API made with no session, `GetMe`, answers through
    `https://localhost:8443` with the API's own signed-out error
    (`docs/api.md`), not with a page. (check)
13. `GET /healthz` and `GET /readyz` on `https://localhost:8443` answer 404.
    (check)
14. A path under `/assets/` that names no file answers 404. Any other path
    that names no file and is not under `/api/` (for example `/games/1`)
    answers 200 with the app's page. (check)
15. The app's page, at `/` and at any path that falls back to it, carries
    `Cache-Control: no-cache`. A file under `/assets/` that the page names
    carries `Cache-Control: public, max-age=31536000, immutable`. (check)
16. A response is compressed when the request offers gzip: the page's
    JavaScript file answers with `Content-Encoding: gzip`. (check)
17. A server stream is not held back: `WatchUser`, called by a signed-in
    user through `https://localhost:8443`, delivers its first message within
    two seconds while the stream stays open. (check)

Signing in

18. The two requests of `docs/sign-in.md` ("A program signs in"), made
    against `https://localhost:8443` without verifying the certificate, end
    with a cookie named `__Host-nommie_session`, and `GetMe` with that
    cookie returns the email that was signed in. (check)

Two backends

19. With `BACKEND_REPLICAS=2`, `docker service ls` shows
    `nommie-local_backend` with 2 of 2 replicas once `scripts/staging up`
    has returned. With the variable unset it shows 1 of 1. (check for two;
    hand for one)
20. With two backends, after twenty calls of `GetMe` made at the same time,
    the output of `docker service logs nommie-local_backend` holds a request
    line for `GetMe` from each of the two tasks. (check)

Deploying again

21. A second `scripts/staging up` with nothing changed exits 0. The
    migration job has run again (the newest task of
    `nommie-local-migrate_migrate` is `complete` and its log holds "the
    schema is already current"), the publish job has run again (the newest
    task of `nommie-local-publish_publish` is `complete`), each job's run
    number (`docker service inspect --format
    '{{.JobStatus.JobIteration.Index}}'`) is higher than before the deploy,
    two backends still run, and a session made before it still works.
    (check)
22. A deploy whose migration fails exits non-zero within sixty seconds,
    prints the failed task's log, and leaves the backends as they were: the
    ids from `docker service ps -q nommie-local_backend` are the same before
    and after. The next ordinary deploy succeeds. (check)
23. `scripts/build-images --allow-dirty` after a change to a Go file,
    followed by a deploy of the new tag, replaces every backend task, and
    `GET /` answers 200 afterwards. (hand)

Stopping staging

24. `scripts/staging down` removes the stacks and keeps the data: after
    `up` again, a session made before the `down` still works. (hand)
25. `scripts/staging reset` removes the stacks, the three volumes and every
    image tagged `-dirty-`, and no other image. (hand)
26. A second `scripts/staging` command started while one is running exits
    non-zero, saying that staging is busy, and changes nothing. (hand)

The deploy's last check

28. A deploy ends by requesting, at the address people reach the site at,
    the page (`/`, which must answer 200 with the app's page) and `GetMe`
    with no session (which must answer with the API's own signed-out error,
    so that the answer is known to come from a backend). It tries for up to
    thirty seconds, since Caddy may have just been replaced. If either
    still fails, the deploy exits non-zero and says which. The certificate
    is not verified when the address is on `localhost`, and is verified
    otherwise. (check, for a deploy that passes: every `scripts/staging up`
    runs it. hand, for one that fails: deploy with the Caddyfile's
    `reverse_proxy` pointed at a port no backend listens on, see the deploy
    fail at this step, then restore the file)

CI

27. A third CI job, `staging`, runs on every pull request and every push to
    `main`, beside the two existing jobs: it starts a swarm, builds the
    images and runs the staging check with two backends. A failure of the
    check fails the job. (the pull request's own run)

## Decisions

1. **Staging is built in two steps: local staging now, public staging
   next.** Local staging can be checked entirely by tests and CI. Public
   staging depends on a router, DNS and a client registered at Google, so
   part of its checking is by hand, and its own choices (how the certificate
   is obtained, the Caddy plugins, the secret store) deserve a design
   session. Rejected: one unit for both, which makes a large pull request
   and keeps the front end's browser test waiting; public first, which
   delays that test and the CI check.
2. **Local and public staging are separate stacks,** each with its own name,
   volumes and ports, so a test run never disturbs the public one. The
   environment's name is the one argument of the deploy script: `local`
   deploys the stack `nommie-local` from `deploy/stack.yaml` and
   `deploy/stack.local.yaml`.
3. **Local staging signs in through the fake identity provider, reached by
   the browser and the backends alike at `http://fakeidp.localhost:8091`.**
   A browser test and CI must sign in with nobody present. The provider's
   address must be one address for both parties: a name ending in
   `.localhost` resolves to loopback in a browser and on the host with no
   configuration, and inside the stack's network it resolves to the
   provider by a network alias. This was checked by experiment: a static Go
   program in a container resolved the alias to the provider's container and
   fetched from it, and on the host the name resolved to `127.0.0.1` and
   `::1`. The server accepts a plain-http provider only when `PUBLIC_URL` is
   on this machine, which `https://localhost:8443` is, so the fake provider
   can never serve public staging or production. Rejected: the plain name
   `fakeidp`, which needs a resolver rule in every browser or a hosts entry;
   a real Google client for local staging, which a test cannot sign in
   through. Google sign-in on staging is wanted and belongs to public
   staging.
4. **The fake provider is a service in local staging's file of differences,
   with its port published on every address of the machine.** A Swarm
   service cannot publish a port on loopback alone. Another machine on the
   same network can therefore sign in to local staging as anyone. Accepted:
   local staging holds only throwaway data, and no router forwards its
   ports. Rejected: an ordinary container beside the stack, bound to
   loopback, which closes that gap but is a second way of running a
   container, outside the stack's files. The provider appears in `deploy/stack.local.yaml` alone, never in
   `deploy/stack.yaml`, and has an image of its own.
5. **Local staging serves `https://localhost:8443` with Caddy's own
   certificate and publishes no plain-http port.** On an https site the
   session cookie takes its `__Host-` name and is marked `Secure`, as in
   production. Port 8080 is not published: the development server listens
   there. Public staging will serve a real name on port 443 with a real
   certificate.
6. **The Caddy image is the stock one, pinned to a version.** The two
   production plugins (the Cloudflare DNS challenge and dynamic DNS) are for
   a real name on a changing address, so whether and when the custom image
   is built is decided with public staging.
7. **The number of backends is one variable, `BACKEND_REPLICAS`, read when
   the stack is deployed, defaulting to one. Caddy reaches the backends by
   the service's name.** One is the count everywhere but in the tests that
   need two. The spike found reaching them by name as good as by each task's
   address, and it is simpler: Swarm picks a backend for each new
   connection. A test tells which backend answered from
   `docker service logs`, which labels every line with its task. Rejected: a
   response header naming the backend, which changes the server for a
   test's sake and shows callers an internal detail; always two on staging,
   which departs from one setting honoured everywhere.
8. **CI builds the images and runs the staging check, in a job of its own
   beside the existing two.** Without it the stack files and the deploy
   script are exercised only by hand and drift. The front end's browser test
   will run in the same job. Rejected: building only.
9. **This unit builds only what local staging needs.** Left out, with where
   each goes:
   - credentials in Swarm's secret store, and the two database roles: public
     staging or the first production deploy. Local staging's credentials are
     the fake provider's and a throwaway database password, written plainly
     in `deploy/stack.local.yaml`;
   - the commit stamped into the server and the public endpoint that returns
     it; removing a replaced build's files after thirty days; deploying a
     named version tag; the reversed order of a rollback; backups: the first
     production deploy.
   Rejected: bringing the secret store and the roles in now so that the
   shared stack file has its final shape, which adds a change to the
   server's settings code to a unit that otherwise leaves the server alone.
10. **The image build refuses uncommitted work unless told otherwise.**
    `--allow-dirty` builds the working tree and tags it
    `<commit>-dirty-<time>`, so no image claims a commit it is not. Only the
    local staging commands pass it. Work stays uncommitted until it is
    approved, and the staging check must run before that. The time is in the
    tag because Swarm updates a service only when its image's name changes:
    a second dirty build under one tag would deploy nothing. Rejected: always
    refusing; adding the refusal later, which designs the rule twice.
11. **The health check is a program of its own, `cmd/healthcheck`, in the
    backend image.** The image has no shell, so Swarm cannot run `curl`
    there. The program is about twenty-five lines and reads no settings.
    Rejected: a mode of the server, which gives `cmd/server/main.go` a
    second job and a flag that exists only for the container.
12. **The order of a deploy lives in a script, and each one-shot step is a
    stack of its own. ADR.** A stack file ignores `depends_on`, and a stack
    deploy runs every job in the stack again beside its services' updates,
    so a job inside the main stack would run during the backends' update,
    not before or after it. The script deploys the migration's stack, waits
    for that run's task by polling it, updates the main stack, then deploys
    the publish stack. `--detach=false` is not used to wait for a job: it
    never returns when a job fails. Rejected: jobs inside the main stack;
    migrating when a backend starts.
13. **The front end is built inside its image's build,** in a stage that
    runs `pnpm` on a Node image, not on the machine beforehand as the spike
    did. One command then builds everything from a checkout, with no
    toolchain but Docker, on the host and in CI alike.
14. **The publish step copies and removes nothing.** It copies the new
    assets into the volume, then replaces `index.html` last by a rename, so
    no page is served that names a file not yet there. Old assets stay.
    Recording each build's files and removing them after thirty days comes
    with the first production deploy (decision 9).
15. **The staging check is Go tests behind a build tag, run by
    `scripts/test staging --integration`.** Every test in the repository
    runs through `scripts/test`, and the test engineer writes test files
    from the criteria above. The scope is run only when named: `scripts/test`
    with no area, and `scripts/test --all-tiers`, do not run it, because it
    resets local staging and takes minutes. It resets local staging before
    it starts and leaves it running when it ends. These tests wait on real
    time, which `docs/testing.md` forbids everywhere else: they watch real
    containers, so they poll with a limit (two seconds for a stream's first
    message, sixty for a deploy that must fail, ten for log lines to
    appear). `docs/testing.md` states the exception (task 14).
16. **Staging reads nothing from `.env`.** `just` loads `.env` into every
    recipe, and a stack file takes `${NAME}` from the environment of the
    deploy. The stack files therefore use no variable that `.env` or
    `scripts/dev-env` sets. The only variables they read are `IMAGE_TAG`,
    `BACKEND_REPLICAS`, `STACK`, `CADDYFILE_HASH` and
    `MIGRATE_DATABASE_URL`.
17. **One staging for the machine.** Its stack name and ports are fixed, so
    it belongs to no checkout: whichever checkout runs `scripts/staging up`
    replaces what was deployed. A lock stops two commands running at once.
    Worktrees get no staging of their own.
18. **The branch `spike-swarm` is kept; this unit deletes no branch.** It
    holds the only copy of `spike/address/`, which is the first check on
    the production host. Rejected: bringing `spike/address/` into `deploy/` now, for a
    check that is made once.
19. **The `staging` job becomes a required check on `main` once it has
    passed a few times.** The ruleset is a setting on GitHub, changed there
    by the repository's owner, not by this unit. `docs/development.md`
    records the ruleset and is edited when the setting is made, not before.
20. **The staging check is run before presenting a unit only when the unit
    changes `deploy/`, a Dockerfile, `scripts/staging` or
    `scripts/build-images`.** CI runs it on every change, so a unit that
    touches none of these waits for CI. Rejected: running it before every
    unit that changes code, which adds minutes to each for little.
21. **A deploy ends by asking the site through Caddy.** Swarm's health
    checks show that each backend can reach the database. They do not show
    that Caddy serves the page or reaches the backends: Caddy has no health
    check, and nothing else in a deploy asks from outside. One request for
    the page and one call of the API close that gap. Rejected: a health
    check on Caddy alone, which still asks from inside the container;
    leaving it to the staging check, which is a test and not part of a
    deploy.

## Affected

### Binding

Commands and their behaviour

- `scripts/build-images [--allow-dirty]`: as criteria 1 to 4. It builds from
  the repository root with one Dockerfile for each image and passes the Go
  version from `go.mod` and the Node version from `.nvmrc` to the builds, so
  neither version is written in a Dockerfile.
- `deploy/deploy <environment>`: deploys in this order and stops, non-zero,
  at the first step that fails:
  1. if the stack's network does not exist, deploy the main stack, so that
     Postgres and the network exist (the backends restart until the
     migration has run);
  2. wait until Postgres is running and healthy;
  3. run the migration job and wait for its result;
  4. deploy the main stack and wait until its services have converged;
  5. run the publish job and wait for its result;
  6. ask the site, from outside the stack and through Caddy, for its page
     and for one call of the API, and fail if either does not answer as
     criterion 28 says.
  It reads `IMAGE_TAG`, which is required, and `BACKEND_REPLICAS`, which
  defaults to 1. It refuses an environment with no
  `deploy/stack.<environment>.yaml`. It builds nothing. A job that has not
  finished in 120 seconds has failed. Every `docker service logs` call has a
  timeout: it has been seen to print and never exit.
- `scripts/staging up | down | reset`:
  - `up`: checks that a swarm is active (criterion 9), runs
    `scripts/build-images --allow-dirty`, then `deploy/deploy local` with
    the tag it printed;
  - `down`: removes the job stacks, then the main stack, and waits until the
    stack's network is gone. The job stacks go first: one still attached
    stops the network from being removed;
  - `reset`: `down`, then removes the volumes of `nommie-local` and the
    images tagged `-dirty-` under `nommie-backend`, `nommie-frontend` and
    `nommie-fakeidp`.
  All three hold one lock for the machine (criterion 26).
- `just build-images`, `just staging`, `just staging-down` and
  `just staging-reset` run those commands and add nothing.
- `scripts/test staging --integration`: resets local staging, starts it with
  `BACKEND_REPLICAS=2`, and runs the staging check. `scripts/test --help`
  lists the area. Every other scope of `scripts/test` behaves as it does
  today, and `staging` with any tier but `--integration` exits 3.
- A test of the staging check that deploys again (criteria 21 and 22) runs
  `deploy/deploy local` itself, not `scripts/staging up`, so nothing is
  built twice. It sets `BACKEND_REPLICAS=2`, and takes `IMAGE_TAG` from the
  image the backend service is running (`docker service inspect
  nommie-local_backend --format
  '{{.Spec.TaskTemplate.ContainerSpec.Image}}'`, the part after the colon).
  Every test leaves two healthy backends on that tag, so the tests pass in
  any order.

Names

- Images: `nommie-backend`, `nommie-frontend`, `nommie-fakeidp`.
- Stacks: `nommie-local`, with the jobs' stacks `nommie-local-migrate` and
  `nommie-local-publish`. Services: `postgres`, `backend`, `caddy`,
  `fakeidp` in the main stack; `migrate` and `publish` in theirs.
- The site: `https://localhost:8443`. The fake provider:
  `http://fakeidp.localhost:8091`.

Programs

- `cmd/healthcheck`: as criterion 6.
- `cmd/fakeidp` gains two flags and keeps the rest:
  - `-beyond-loopback`: allows a listening address that is not loopback;
  - `-issuer URL`: the provider's issuer, when it is not `http://` followed
    by `-addr`.
  Its opening comment says when listening beyond loopback is acceptable: in
  a container, for a site on this machine.
- The lint rule that keeps `internal/fakeidp` out of every program but
  `cmd/fakeidp` (`.golangci.yml`) is unchanged, and the backend image is
  built without `cmd/fakeidp`.

The stack

- `deploy/stack.yaml` defines `postgres`, `backend` and `caddy` once, with
  nothing that differs between environments. `deploy/stack.local.yaml`
  holds only local staging's differences: the settings and credentials, the
  published ports, and the `fakeidp` service.
- The backend: `LISTEN_ADDR` `:8080`; `TRUSTED_PROXIES` `private`; the
  health check runs `/usr/local/bin/healthcheck` in the `CMD` form;
  `stop_grace_period` of 15 seconds, with a comment giving the reason (the
  server's own shutdown takes up to ten, and Docker's default is also ten,
  after which it kills the process); updates start-first, one task at a
  time.
- Only Caddy and the fake provider publish ports. Postgres and the backends
  are reachable only on the stack's network.
- Caddy forwards `/api/*` and nothing else to `backend:8080`, without
  buffering (`flush_interval -1`). It serves the front end's files from a
  volume mounted read-only, of which the publish job is the only writer.
- Postgres is the stock image at the version `deploy/compose.yaml` names,
  with the same `init` and health check, and a volume of its own. It does
  not carry the development settings (`fsync=off` and the rest).
- Each container gets only the variables it needs.

Must not change

- `cmd/server`, `internal/config` and everything the server is built from.
- `deploy/compose.yaml`, `deploy/compose.dev.yaml`, `just dev` and the
  development database.

### Suggested shape

None of this has been built or run, except where the spike is named.

Files

```
deploy/
  Dockerfile.backend            + .dockerignore beside each Dockerfile,
  Dockerfile.frontend             named Dockerfile.<x>.dockerignore
  Dockerfile.fakeidp
  Caddyfile
  stack.yaml
  stack.local.yaml
  migrate.yaml
  migrate.local.yaml
  publish.yaml
  deploy
scripts/
  build-images
  staging
cmd/healthcheck/main.go
internal/stagingcheck/          doc.go, and *_test.go under `//go:build staging`
```

`deploy/Dockerfile.backend`: start from the spike's
(`git show origin/spike-swarm:spike/Dockerfile.backend`). Take the Go image's
version from a build argument; build `./cmd/server`, `./cmd/migrate` and
`./cmd/healthcheck` with `CGO_ENABLED=0 -trimpath`; base
`gcr.io/distroless/static-debian13:nonroot`. The `.dockerignore` lets in
`go.mod`, `go.sum`, `cmd` and `internal` alone.

`deploy/Dockerfile.fakeidp`: as the spike's, building `./cmd/fakeidp`, with
the flags of local staging given as the service's `command` in
`stack.local.yaml`, not baked into the image.

`deploy/Dockerfile.frontend`: a first stage on `node:<version>` that enables
`pnpm` through `corepack` (the version is `packageManager` in
`web/package.json`), copies `web/`, runs `pnpm install --frozen-lockfile`
and `pnpm build`; a final stage on a pinned `busybox` holding `/dist`, a
`/site` folder owned by a non-root user, that user, and the copy as its
command:

```sh
set -e
mkdir -p /site/assets
cp -R /dist/assets/. /site/assets/
# Everything else at the top of the build but index.html (the favicon).
# index.html last, by a rename, so no page names a file not yet copied.
cp /dist/index.html /site/index.html.new
mv /site/index.html.new /site/index.html
echo published
```

Docker gives a new, empty volume the owner of the folder it is first mounted
over, which is how the non-root publish step can write `/site`. Not checked:
if it does not hold, record the publish step as running as root, with the
reason, in the staging document.

`deploy/Caddyfile`, one for every environment, its address from the
environment:

```
{
	admin off
}
{$SITE_ADDRESS} {
	encode zstd gzip
	@private path /healthz /readyz
	respond @private 404
	handle /api/* {
		reverse_proxy backend:8080 {
			flush_interval -1
		}
	}
	handle /assets/* {
		root * /srv
		header Cache-Control "public, max-age=31536000, immutable"
		file_server
	}
	handle {
		root * /srv
		try_files {path} /index.html
		header Cache-Control "no-cache"
		file_server
	}
}
```

Caddy issues a certificate from its own authority for a `localhost` address
with no `tls` line, so the file needs none for local staging. The `header`
on `/assets/*` must not mark a 404; if it does, apply it only to files that
exist (a `file` matcher). Files at the top of the build other than
`index.html` take `no-cache` here, which is right for names that are not
hashed.

`deploy/stack.yaml`: start from the spike's `stack.yaml`, without the fake
provider, the settings and the ports:

```yaml
services:
  postgres:
    image: postgres:18.7
    init: true
    healthcheck: # as deploy/compose.yaml
    volumes: [postgres-data:/var/lib/postgresql]
  backend:
    image: nommie-backend:${IMAGE_TAG:?}
    environment:
      LISTEN_ADDR: ":8080"
      TRUSTED_PROXIES: private
    healthcheck:
      test: ["CMD", "/usr/local/bin/healthcheck"]
      interval: 2s
      timeout: 3s
      retries: 3
      start_period: 20s
      start_interval: 1s
    stop_grace_period: 15s
    deploy:
      replicas: ${BACKEND_REPLICAS:-1}
      update_config: {parallelism: 1, order: start-first, monitor: 5s}
  caddy:
    image: caddy:2.11.9
    configs: [{source: caddyfile, target: /etc/caddy/Caddyfile}]
    volumes: [site:/srv:ro, caddy-data:/data]
networks:
  # attachable, as the spike had it: its jobs joined a network set so.
  default: {name: "${STACK:?}_default", attachable: true}
configs:
  caddyfile:
    # A config cannot be changed in place: a new name for new contents.
    name: caddyfile-${CADDYFILE_HASH:?}
    file: ./Caddyfile
volumes:
  postgres-data:
  site: {name: "${STACK:?}_site"}
  caddy-data:
```

Give each service a limit on its logs (`logging`, the `json-file` driver
with `max-size` and `max-file`), so that they cannot fill the disk.

`deploy/stack.local.yaml`:

```yaml
services:
  postgres:
    environment:
      POSTGRES_USER: nommie
      POSTGRES_PASSWORD: nommie-local
      POSTGRES_DB: nommie
  backend:
    environment:
      DATABASE_URL: postgres://nommie:nommie-local@postgres:5432/nommie
      PUBLIC_URL: https://localhost:8443
      OIDC_ISSUER_URL: http://fakeidp.localhost:8091
      GOOGLE_CLIENT_ID: nommie-local
      GOOGLE_CLIENT_SECRET: nommie-local-secret
      ADMIN_EMAIL: admin@example.test
  caddy:
    environment:
      SITE_ADDRESS: https://localhost:8443
    ports:
      - {target: 8443, published: 8443, protocol: tcp, mode: host}
  fakeidp:
    image: nommie-fakeidp:${IMAGE_TAG:?}
    command: ["-beyond-loopback", "-addr", ":8091",
              "-issuer", "http://fakeidp.localhost:8091",
              "-client-id", "nommie-local",
              "-client-secret", "nommie-local-secret",
              "-redirect-url", "https://localhost:8443/api/auth/callback"]
    networks:
      default:
        aliases: [fakeidp.localhost]
    ports:
      - {target: 8091, published: 8091, protocol: tcp, mode: host}
```

The alias was checked for a container started with `docker run
--network-alias` on an attachable overlay network, not for a service's
`aliases` in a stack file. Check it first (task 1): if a backend cannot
resolve `fakeidp.localhost`, stop and ask.

`deploy/migrate.yaml` and `deploy/publish.yaml`: the spike's, with
`nommie-backend:${IMAGE_TAG:?}` and `nommie-frontend:${IMAGE_TAG:?}`, the
network `${STACK}_default` and the volume `${STACK}_site` as `external`.
`deploy/migrate.local.yaml` gives the migration its database:

```yaml
services:
  migrate:
    environment:
      # Overridden only by the staging check, to show that a failing
      # migration stops a deploy.
      DATABASE_URL: ${MIGRATE_DATABASE_URL:-postgres://nommie:nommie-local@postgres:5432/nommie}
```

`deploy/deploy`: start from the spike's
(`git show origin/spike-swarm:spike/deploy`), whose `run_job` and
`wait_service` are proven. Changes: the environment as its argument,
`STACK=nommie-$1` exported; `CADDYFILE_HASH` computed from the Caddyfile
(the first twelve characters of its SHA-256); the job files as
`-c migrate.yaml -c migrate.$1.yaml`; `timeout` on `docker service logs`;
no `ARRANGEMENT`, no `DEPLOY_ID`. Keep `--resolve-image never` and
`--prune`. For the last check, read the site's address from the Caddy
service as deployed, so that it is written in one place
(`docker service inspect nommie-local_caddy`, the `SITE_ADDRESS` in
`.Spec.TaskTemplate.ContainerSpec.Env`), and ask with `curl`, with
`--insecure` only for a `localhost` address.

`scripts/staging`: the lock with `flock` on a file under `/tmp` named for
the stack, not for the checkout.

`scripts/test`: `staging` as a third area with the integration tier alone,
left out of `all`. Its runner: `scripts/staging reset`, then
`BACKEND_REPLICAS=2 scripts/staging up`, then
`go test -tags staging -count=1 ./internal/stagingcheck`.

`internal/stagingcheck`: tests that speak to `https://localhost:8443` with a
client that does not verify the certificate, and run `docker` and
`scripts/staging` through `os/exec`. The tests do not run in parallel:
criteria 21 and 22 deploy. For criterion 22, run the deploy with
`MIGRATE_DATABASE_URL` naming a database that does not exist. A `doc.go`
with no build tag keeps the package visible to `go vet ./...` and the
linter; confirm that the linter also reads the tagged files (a `build-tags`
setting in `.golangci.yml`).

`.github/workflows/ci.yml`, a third job:

```yaml
  staging:
    runs-on: ubuntu-24.04
    timeout-minutes: 15
    steps:
      - checkout (persist-credentials: false)
      - setup-go (go-version-file: go.mod, cache: false)
      - run: docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1
      # Without the flag, on CI's clean checkout: criterion 1. The build
      # inside the check then finds every layer already built.
      - run: scripts/build-images
      - run: scripts/test staging --integration
```

Pin each action to the commit the other jobs use. The checkout in CI is
clean, and `scripts/staging up` passes `--allow-dirty`, which on a clean
checkout tags by the commit alone.

## Open questions

None.

## Tasks

- [ ] 1. Check, before anything else, that a service in a stack reaches
      another by a network alias ending in `.localhost` from the distroless
      image (the note under `stack.local.yaml`). Record the result in Notes.
- [ ] 2. `cmd/healthcheck`, with its unit test.
- [ ] 3. `cmd/fakeidp`: the two flags, with unit tests of the refusal and of
      the issuer.
- [ ] 4. The three Dockerfiles with their `.dockerignore` files, and
      `scripts/build-images`.
- [ ] 5. `deploy/Caddyfile`, `stack.yaml`, `stack.local.yaml`,
      `migrate.yaml`, `migrate.local.yaml`, `publish.yaml`.
- [ ] 6. `deploy/deploy`.
- [ ] 7. `scripts/staging` and the four `just` commands.
- [ ] 8. The `staging` area of `scripts/test`, and the `internal/stagingcheck`
      package with its `doc.go`.
- [ ] 9. Give criteria 10 and 12 to 22 to the test engineer for
      `internal/stagingcheck`, with this plan's path.
- [ ] 10. The CI job.
- [ ] 11. Make the checks marked "hand" and record each result in Notes.
- [ ] 12. Check the user each container runs as (Caddy, Postgres, the
      backend, the fake provider, the two jobs). Record in the staging
      document each that runs as root, with the reason.
- [ ] 13. Write the record for decision 12 in `docs/adr/`.
- [ ] 14. Permanent documents:
      - a new `docs/staging.md`: what local staging is, how it is built,
        started, stopped and reset, the order of a deploy and why the jobs
        are stacks of their own, what Caddy serves and refuses, the fake
        provider and who can reach it, that staging belongs to the machine
        and not to a checkout, and that it reads nothing from `.env`;
      - `docs/architecture.md`: Caddy's configuration is now in the
        repository; add `cmd/healthcheck` and what `deploy/` holds to the
        map, and `docs/staging.md` to the topic documents;
      - `docs/testing.md`: the `staging` scope, what it resets, that it
        is run only when named, and that its tests alone may wait on real
        time, each wait with a limit;
      - `docs/sign-in.md`: the fake provider's two flags and its use on
        local staging;
      - `scripts/check-doc-paths` passes.
- [ ] 15. `docs/rewrite/decisions.md`, edited where this unit contradicts
      it:
      - "Task runner, toolchains and environment": local staging's
        credentials are throwaway and written in its file of differences;
        the secret store holds those of public staging and production;
      - "Deployment", "Building": the build refuses uncommitted changes
        unless `--allow-dirty` is given, which only local staging passes and
        which tags the images `<commit>-dirty-<time>`;
      - "Caddy as the single front door" and "Designed for horizontal
        scaling from the start": staging is local and public, and the
        two-instance browser test runs on local staging;
      - "Caddy as the single front door", "Task runner, toolchains and
        environment" and "Deployment", "Images and containers": local
        staging runs the stock Caddy image, and the custom image is decided
        with public staging;
      - "Deployment", "Building": the deploy script deploys images already
        built and builds nothing; the command that builds and then deploys
        is `scripts/staging up` on local staging, and the host's own is
        written with the first production deploy;
      - "Continuous integration from the first commit": remove the build of
        the production images from the checks still to add.
      Leave what describes work not yet built, such as the removal of old
      assets by the publish step: it is still what the first production
      deploy builds.
- [ ] 16. `docs/setup/`, so that a new session can take the next unit:
      - `backend-stream.md`: remove this unit, and with it the instruction
        to delete the spike branches (decision 18). Add the next, **public
        staging**, with what is known and what its design session decides.
        Known: staging is to be reachable from the internet on port 443,
        forwarded by the router of the development machine's connection;
        that port is free there now and stays free, since nothing else on
        that connection uses it; it signs in through
        Google, for which the server needs an https `PUBLIC_URL` and a
        client registered at Google with the redirect address
        `PUBLIC_URL` followed by `/api/auth/callback`; it is a second stack,
        `nommie-staging`, with `deploy/stack.staging.yaml` and
        `deploy/migrate.staging.yaml`; the fake provider cannot serve it. To
        decide: the name and how its DNS record follows a changing address;
        how the certificate is obtained (Caddy's own challenge on port 443
        with the stock image, or the Cloudflare DNS challenge with the
        custom image and its two plugins); credentials in Swarm's secret
        store, which needs the server to read a setting from a file named
        by a variable ending in `_FILE`; whether the two database roles
        come with it; `ALLOWED_EMAILS`, so that strangers cannot sign up;
        that Docker Desktop hides callers' addresses on this machine, so
        every outside caller shares one rate limit there; whether a deploy
        to it uses a clean build and a version tag;
      - `deployment-stream.md`: local staging is built; point "Environments"
        at `docs/staging.md`; keep the spike's findings that later steps
        still need and remove those this unit has turned into code and
        comments; add under "Learned the hard way" whatever this unit
        learned that has no check or comment to live in;
      - `frontend-stream.md`: the two-instance test runs with
        `scripts/test staging --integration` on local staging, signs in at
        `https://localhost:8443` as `docs/sign-in.md` shows, and tells the
        backends apart by `docker service logs`;
      - `deployment-stream.md` also: `spike-swarm` is kept until the check
        of callers' addresses on the production host is done, and is deleted
        then; and, as a point to raise, that the `staging` job is to be made
        a required check on `main` once it has passed a few times, with
        `docs/development.md` edited when it is (decision 19);
      - `deployment-stream.md`, as points to weigh when their steps are
        designed, none decided. Under "Step 10": naming a release's images
        by digest in a release manifest, where the present design moves a
        registry tag, since a digest cannot be pointed at different
        contents later; signing the "check now" call, against the present
        design's unsigned call that carries no instruction. Under
        "Step 11": `failure_action: rollback` on the backends' update, which
        the spike did not try, so that a failed update restores the previous
        backends by itself where today it pauses;
      - `handover-to-claude-code.md`: the status lines of the back end and
        deployment tracks, and the order of work.
- [ ] 17. `CLAUDE.md`, "How we work": to the checks made before presenting
      a unit, add `scripts/test staging --integration` for a unit that
      changes `deploy/`, a Dockerfile, `scripts/staging` or
      `scripts/build-images` (decision 20).
- [ ] 18. The checks before presenting: `scripts/lint`, `scripts/test`,
      `scripts/generate` twice, `scripts/test backend --integration`,
      `scripts/vuln`, `scripts/test staging --integration`.

## Notes
