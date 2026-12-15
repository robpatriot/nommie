# Deployment: steps 9 to 11

Local staging is built (`docs/staging.md`): the images, the stack files,
the Caddyfile and the deploy script that production will use too. Read D-06, D-09, D-44,
D-47 to D-50, "Stopping a server" in `docs/live-updates.md`, and the open items O-31 and O-32 before starting.

The build order ends with three deployment steps (D-47, D-51): step 9
deploys one backend by a script run on the host, and the first version goes
live there; step 10 makes deployment automatic; step 11 adds rolling updates
and the second backend instance in production. Steps 10 and 11 are learning
goals: explain the reasoning while building each of the three, since
understanding it is a goal, not only having it work.

D-47, D-48 and D-50 hold the agreed approach: Docker Swarm from step 9; the
version as the name of a git tag; a rollback as a new release; a nudged
pull for step 10; backups to Cloudflare R2, encrypted with `age`; external
monitoring deferred. This file holds only what a session needs beyond
those decisions.

## Environments

- **Development:** the development machine, with the backend and the
  frontend dev server running on it directly and only Postgres in Docker,
  under Compose, with settings in `.env`.
- **Staging:** the same machine, running the whole stack on Swarm from the
  production images: `docs/staging.md`. Local staging is built; public
  staging, the same stack under a real name, is the back end track's next
  unit (`backend-stream.md`).
- **Production:** the production host. It is under this project's control,
  not a shared machine in someone else's care. Keep what the project asks
  of it light, and have a deploy touch only this project's containers.

Every environment shares `deploy/stack.yaml`, with a small file of
differences for each.

All work on the deployment process is done on the development machine. The
production host is touched only in a separate, later step, once the setup
is settled.

## The Swarm spike

A throwaway spike, run on 2026-12-13 on the development machine (Docker
Desktop 29.10.1 in WSL2, Caddy 2.11.9, Postgres 18.7), showed that the
one-shot steps work as Swarm jobs and that rolling updates keep streams and
calls working. Both are now built into `deploy/` (`docs/staging.md`, and
record 36 in `docs/adr/`). Its files are on the unmerged branch
`spike-swarm`, under `spike/`. **Keep the branch** until the check of
callers' addresses on the production host is done: it holds the only copy
of `spike/address/`. Delete it then.

### Rolling updates and streams

Updated start-first, one task at a time, with the backend's health check
and `stop_grace_period: 15s`. A page held `WatchUser` open throughout while
a loop called `GetMe` every 100 ms; one replica and two, twelve updates in
all.

- Reaching the backends **by the service's name** did as well as by the
  tasks' own addresses (`dynamic a tasks.backend 8080`), so the name is
  used.
- Every stream on a stopping task ended within 10 ms of its SIGTERM and was
  working again within 10 ms more, on a task not being stopped.
- No unary call failed (about 6,700), and no request reached a task after
  its SIGTERM. Old tasks exited 0.27 to 0.42 s after SIGTERM.
- One replica, updated start-first, did as well as two: the new task is
  ready before the old one stops. This bears on O-32.

### Callers' addresses: deferred to the production step

Docker Desktop's own network stands between every caller and every
container on the development machine, so the question cannot be answered
there. Caddy saw Docker Desktop's gateway (`172.19.0.1`) with its port
published in host mode, and an ingress network address (`10.0.0.2`)
through the ingress network. On a Linux host, host mode publishes as
`docker run -p` does, which keeps the caller's address; that is expected,
not shown.

The first check when production is set up: `spike/address/` (stock Caddy
answering with the address it sees, on one port in host mode and one
through ingress), called from the host's network and from the internet.
If host mode does not show callers' addresses there, Caddy runs outside
Swarm in front of the stack; leaving Swarm is not the fallback.

### Smaller points

- **Two `-c` files** combine as wanted (`docker stack config -c base -c
  diff` shows the result): maps, `environment` included, merge by key with
  the second file winning; `ports` merge by published port; other lists
  (`command`) and scalars (`replicas`) are replaced.
- **A failed update** (an image that does not exist; a health check that
  never passes) pauses after 15 s and 88 s; the old tasks keep serving,
  and the next good deploy clears the pause. The deploy script sends the
  stack detached and reads the tasks and the update status itself: a
  paused or rolled-back update fails the deploy at once, with the
  service and Swarm's message, and a service not converged within 120 s
  fails it too, as when the same broken images are deployed again and
  Swarm starts no update.
- **Start-up with nothing ordering it.** With no schema the backends exit
  and restart every 5 or 6 s until the migration has run, then come up
  within 6 s. A real restart of the host or the daemon was not tried, so
  whether completed jobs run again then is unknown.
- **Swarm's ports** after the `docker swarm init` of `docs/staging.md`,
  autolock off: 2377/tcp and 7946/tcp and udp listen on loopback alone;
  4789/udp (VXLAN) listens on every address whatever `init` is given. On
  production, a firewall rule drops 4789/udp from outside.
- **Compose beside Swarm:** `scripts/test backend --integration` passes
  with the swarm active and a stack deployed.

## Learned the hard way

- `node:26` ships no corepack: the front end's image installs pnpm with
  `npm install --global` at the version `web/package.json` names.
- A name under `.localhost` looked up from a container before the network
  alias that makes it a service exists is passed by Docker to the host's
  resolver, which answers loopback. Once the aliased task runs, lookups
  reach it.
- `timeout docker run …` ends the client and leaves the container running.

## A point to raise

The CI job `staging` is to be made a required check on `main` once it has
passed a few times. The ruleset is a setting on GitHub, changed there by
the repository's owner; `docs/development.md` is edited when it is, not
before.

## Step 9

- Both database roles of D-47 arrive here. Until then one role owns the
  schema and runs the tests. When the second arrives, the test databases
  need its privileges granted too: default privileges belong to one
  database and are not copied from the server.
- Production gets a file of differences beside `deploy/stack.local.yaml`,
  and with it the parts local staging left out: credentials in Swarm's
  secret store, the two database roles, the commit stamped into the server
  and the endpoint that returns it, the removal of a replaced build's
  files after thirty days, deploying a named version tag, the reversed
  order of a rollback, and backups.

Points to check or propose while building step 9:

- On production, first of all, check that callers' real addresses arrive
  with Caddy's ports in host mode, with `spike/address/` (the spike,
  above), then that ports 80 and 443 reach Caddy and that the addresses
  are logged and counted by the rate limits. Check that the host's router
  forwards the ports rather than proxying them. If host mode fails, Caddy
  runs outside Swarm.
- Make the containers that production can run without (the backup job, and
  later the metrics exporter, monitoring and any deployer) genuinely
  optional, so that a fault in one never stops a deploy. Compose profiles
  were the first thought; a separate stack works, joining the main
  stack's network by a fixed name, as the spike's jobs do.
- A command that shows production's logs, pretty-printed by `jq`.
- Production runs `deploy/deploy` and the build directly, not through
  `just`: `just` loads `.env` into every recipe, so a stray `.env` on the
  host could reach a deploy, and it would be one more tool to install
  there. `just` stays for local staging on the development machine.

## Step 10

D-47's stage two holds the design. Open: what the "check now" listener is
(O-31), which must also be startable from the host without the external
call. To settle with it: after a failed deploy `production` still differs
from what runs, so a restart of the deployer, or the next call, would try
the same commit again, while D-47 says a failed deploy is not tried again
by itself. No plan of pull requests is approved: propose one when step 10
is reached.

Before the first automatic deploy to production, run the whole of it end to
end on staging, with its own OAuth redirect address and its own secrets,
following a tag that accepts pre-release versions, so that a release
candidate can be deployed there without moving `production`.

Points to weigh when this step is designed, none decided:

- Naming a release's images by digest in a release manifest, where the
  present design moves a registry tag: a digest cannot be pointed at
  different contents later.
- Signing the "check now" call, against the present design's unsigned
  call that carries no instruction.

## Step 11

D-47's stage three holds the design; with Swarm in place from step 9 it is
configuration and proof. Open: O-32, on which the spike bears (one backend
updated start-first did as well as two).

A point to weigh when this step is designed, not decided:
`failure_action: rollback` on the backends' update, which the spike did not
try, so that a failed update restores the previous backends by itself where
today it pauses.

At go-live, before any page is served to players, restore the comparison
of the API's definitions with `main` in `scripts/lint`:
`buf breaking --against '.git#ref=origin/main'`, with a check that
`origin/main` has been fetched, and give the `checks` job in
`.github/workflows/ci.yml` the full history again (`fetch-depth: 0`), so
that CI has `main` to compare with. It was removed while nothing was deployed,
so that a field could change type in place; `buf.yaml` still holds its
rules. From then on a change that would break a page loaded before it
fails the lint.

## Records

`docs/adr/` takes a record when the work it describes is finished. Record
36, the order of a deploy, came with local staging. When each step is built, write records for the decisions of
2026-12-12 that it carries out: Swarm on one host (or the fallback), the
version as the name of a tag, and backups, at step 9; the nudged pull at
step 10.
