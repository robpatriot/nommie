# Swarm spike (throwaway)

These files answered, by experiment, whether staging and production run on
Docker Swarm. They live on the `spike-swarm` branch, which is never merged.
The findings, and the verdict, are in `docs/setup/deployment-stream.md` on
`main`; this branch holds only what reproduces them.

Nothing here is a design for staging. Sign-in through the fake identity
provider, plain settings in the stack file and the tags `a` and `b` exist
for the spike alone.

## What is here

| File | What it is |
| --- | --- |
| `Dockerfile.backend` | `server`, `migrate` and `probe` on a distroless base: no shell, non-root |
| `Dockerfile.fakeidp`, `fakeidp/main.go` | the fake identity provider, listening on every address of its container |
| `Dockerfile.frontend` | the publish step: `web/dist` and a `cp` into the volume Caddy serves |
| `probe/main.go` | the health check: `GET /readyz`, exit 0 or 1 |
| `stack.yaml`, `stack.local.yaml` | the main stack: a base and a file of differences |
| `migrate.yaml`, `publish.yaml` | the one-shot steps, each a replicated job in a stack of its own |
| `Caddyfile.byname`, `Caddyfile.bytask` | Caddy to the backends by the service's name, or by the tasks' own addresses |
| `deploy` | the deploy: migrate, update the backends, publish; stops at a failure |
| `watch/` | the watchers of a rolling update, and `analyse.py`, which lines up their records |
| `address/` | the stack used on the production host to see the address Caddy reports |

## Running it

From the repository root, with a swarm active
(`docker swarm init --advertise-addr 127.0.0.1 --listen-addr 127.0.0.1:2377`):

```sh
pnpm --dir web build
docker build -f spike/Dockerfile.backend -t nommie-spike-backend:a .
docker tag nommie-spike-backend:a nommie-spike-backend:b
docker build -f spike/Dockerfile.fakeidp -t nommie-spike-fakeidp .
docker build -f spike/Dockerfile.frontend -t nommie-spike-frontend .
spike/deploy                       # first deploy creates the stack
BACKEND_TAG=b spike/deploy         # a rolling update
```

The site is `https://localhost:8443` (Caddy's own certificate). A browser
must map `fakeidp` to `127.0.0.1` to sign in
(`--host-resolver-rules=MAP fakeidp 127.0.0.1`).

How the base and the differences combine:
`docker stack config -c spike/stack.yaml -c spike/stack.local.yaml`.

A failing migration: `MIGRATE_DATABASE_URL=postgres://nommie:spike@postgres:5432/nosuchdb spike/deploy`
exits 1 and leaves the backends as they were.

A rolling update under watch (installs Playwright's Chromium once):

```sh
cd spike/watch && pnpm install --ignore-workspace && npx playwright install chromium
./rolling byname 2 /tmp/run1     # or bytask; 1 or 2 replicas
python3 -I analyse.py /tmp/run1
```

The address test on another host: see `address/README.md`.

## Removing it

```sh
# The job stacks first: a job still attached to spike_default stops the
# main stack's network from being removed.
docker stack rm spike-migrate spike-publish
docker stack rm spike
docker volume rm spike_postgres-data spike_site spike_caddy-data
# The stack's configs go with `docker stack rm`.
docker image rm nommie-spike-backend:a nommie-spike-backend:b nommie-spike-fakeidp nommie-spike-frontend
```
