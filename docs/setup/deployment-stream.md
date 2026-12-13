# Deployment: steps 9 to 11

Nothing here is built but the Swarm spike. Read D-06, D-09, D-44,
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
- **Staging:** the same machine, running the whole stack in Docker exactly
  as production does, from the same images and on Swarm. D-47's command
  that runs the production stack locally is what starts it.
- **Production:** the production host. It is under this project's control,
  not a shared machine in someone else's care. Keep what the project asks
  of it light, and have a deploy touch only this project's containers.

Staging and production share one stack definition, with a small file of
differences for each.

## The Swarm spike: done

Staging and production run on Docker Swarm (D-47). A throwaway spike, run
on 2026-12-13 on the development machine (Docker Desktop 29.10.1 in WSL2,
Caddy 2.11.9, Postgres 18.7), answered two of its three questions and
passed both. The third, whether Caddy sees callers' addresses, cannot be
answered on this machine and is the first check of the production step.
Its files, which reproduce every finding, are on the unmerged branch
`spike-swarm`, under `spike/`; its `README.md` says how to run each part.
The branch is deleted once the staging stack is built, by the back end
track.

All work on the deployment process, staging included, is done on the
development machine. The production host is touched only in a separate,
later step, once the setup is settled.

### One-shot steps as jobs: passed

- A migration and a publish step each run as a `replicated-job` with
  `restart_policy: condition: none`.
- **A `docker stack deploy` runs every job in the stack again on every
  deploy,** even with nothing changed, and sends every service's update at
  once. A job inside the main stack would therefore run beside the
  backends' update, not before or after it.
- **`--detach=false` never returns on a job that fails.** It reports a job
  that succeeds ("job complete"), and nothing else.
- What works: each job in **a stack of its own** (`migrate.yaml`,
  `publish.yaml`), joining the main stack's network and volume by fixed
  names (`networks: default: name: …, attachable: true` in the main stack;
  `external: true` in the job's). The deploy script deploys the job's
  stack, reads the run's number, then loops once a second until that run's
  task has finished:

  ```sh
  docker stack deploy --detach=true --prune --resolve-image never -c migrate.yaml spike-migrate
  run=$(docker service inspect spike-migrate_migrate --format '{{.JobStatus.JobIteration.Index}}')
  # for each task id from: docker service ps -q --no-trunc spike-migrate_migrate
  docker inspect "$task" --format '{{.JobIteration.Index}} {{.Status.State}}'
  # complete: go on. failed, rejected, shutdown or orphaned: print the
  # task's log (docker service logs --raw "$task") and stop the deploy.
  ```

- Shown: three deploys in a row, each rerunning both jobs (a migration and
  a publish take about 2.5 s each); a migration pointed at a database that
  does not exist stops the deploy in 3 s with exit 1, the backends
  untouched. `spike/deploy` is the whole script.
- A first deploy has no network for the migration to join: the script
  deploys the main stack first when the network is absent, and the
  backends restart until the migration has run.
- Remove the job stacks before the main stack: a job's stack still
  attached to the network stops the network from being removed.

### Rolling updates and streams: passed

Updated start-first, one task at a time, with the backend's health check
(below) and `stop_grace_period: 15s`. Two ways of pointing Caddy at the
backends, each with one replica and with two, three updates each, twelve
in all. A page held `WatchUser` open throughout while a loop called
`GetMe` every 100 ms.

- **By the service's name** (`reverse_proxy backend:8080`) and **by the
  tasks' own addresses** (`dynamic a tasks.backend 8080`, refresh 1 s,
  active health check on `/readyz`, `lb_try_duration 2s`) gave the same
  result. The first is enough; the second adds nothing.
- Every stream on a stopping task ended within 10 ms of its SIGTERM and was
  working again (status 200 and first bytes) within 10 ms more, on a task
  not being stopped. With two old backends a stream sometimes moved to the
  other old one, then moved again at its own SIGTERM, as quickly.
- No unary call failed: about 6,700 calls, every one answered.
- No request reached a task after its SIGTERM, in either arrangement.
- Old tasks exited 0.27 to 0.42 s after SIGTERM, with code 0.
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

- **Two `-c` files** combine as wanted, in Docker 29's stack format
  (rendered as version 3.13, no `version:` key needed);
  `docker stack config -c base -c diff` shows the result.
  - Maps, `environment` included, merge by key; the second file wins and
    adds keys. `environment` written as a list is merged the same way.
  - `ports` merge by published port: one in both files is replaced by the
    second file's; others are added.
  - Other lists (`command`) and scalars (`replicas`) are replaced.
  - Nothing the stack needed was refused: `replicated-job`, health checks
    with `start_interval`, named `configs`, `init`. `${VAR:-default}`
    is read from the deploy's environment.
  - `docker compose config` was not needed.
- **`--detach=false` on services** sends every update, then waits service
  by service for its tasks to run, then about 5 s more "to verify that
  tasks are stable", unchanged services included: about 20 s a deploy. A
  task with a health check counts as running only once healthy. A failed
  update (an image that does not exist; a health check that never passes)
  exits 1, after 15 s and 88 s, with "update paused"; the old tasks keep
  serving, and the next good deploy clears the pause. `failure_action:
  rollback` was not tried.
- **Start-up with nothing ordering it.** With the schema in place, the
  whole stack started at once (three times, and once with every task
  killed together) brought both backends up in 6 to 11 s, none exiting:
  the server's ten-second start-up check covered Postgres's two seconds.
  With no schema, the backends exit and restart every 5 or 6 s (Swarm's
  default restart policy: always, 5 s delay, no limit) until the
  migration has run, then come up within 6 s. The service name of a task
  not yet running does not resolve: the spike's first migration failed on
  "no such host". Swarm restarting the backend appears enough. A real
  restart of the host or the daemon was not tried (another worktree's
  Postgres shares the daemon), so whether completed jobs run again then is
  unknown.
- **Readiness in an image with no shell:** a small Go program in the
  image (`spike/probe`) requests `/readyz` and exits 0 or 1, named in the
  `healthcheck` with the `CMD` form. The real image needs such a means;
  whether a program of its own or a mode of the server is step 9's choice.
- **Swarm's ports** after `docker swarm init --advertise-addr 127.0.0.1
  --listen-addr 127.0.0.1:2377 --data-path-addr 127.0.0.1`, autolock off:
  2377/tcp and 7946/tcp and udp listen on loopback alone; 4789/udp (VXLAN)
  listens on every address whatever `init` is given. On production, a
  firewall rule drops 4789/udp from outside. This is the swarm kept on the
  development machine for staging.
- **Compose beside Swarm:** `scripts/test backend --integration` passed
  with the swarm active and the spike's stack deployed.
- **Learned the hard way:**
  - `docker service logs` without `-f` once wrote its whole output and
    never exited; give it a timeout in scripts.
  - A local image gets a warning on every deploy that it "could not be
    accessed on a registry"; `--resolve-image never` silences it.

**Next: the staging stack** (`backend-stream.md`, the ninth pull request's
second unit) is designed from these findings, on Swarm.

## Step 9

- Both database roles of D-47 arrive here. Until then one role owns the
  schema and runs the tests. When the second arrives, the test databases
  need its privileges granted too: default privileges belong to one
  database and are not copied from the server.
- Behind Caddy in production, as in staging: forward `/api` alone, keep
  `/healthz` and `/readyz` private, and set `TRUSTED_PROXIES` to `private`
  (`backend-stream.md`, the staging stack).

Points to check or propose while building step 9:

- On production, first of all, check that callers' real addresses arrive
  with Caddy's ports in host mode, with `spike/address/` (the spike,
  above), then that ports 80 and 443 reach Caddy and that the addresses
  are logged and counted by the rate limits. Check that the host's router
  forwards the ports rather than proxying them. If host mode fails, Caddy
  runs outside Swarm.
- Set each backend's `stop_grace_period` above its shutdown deadline (about
  ten seconds). Docker's default is also ten seconds, after which it
  kills the process, so the two collide unless one is changed. The spike
  used 15 s, and the server exited within half a second. Put the reason
  in a comment beside the setting.
- Make the containers that production can run without (the backup job, and
  later the metrics exporter, monitoring and any deployer) genuinely
  optional, so that a fault in one never stops a deploy. Compose profiles
  were the first thought; a separate stack works, joining the main
  stack's network by a fixed name, as the spike's jobs do.
- A `just` command that shows production's logs, pretty-printed by `jq`.

## Step 10

D-47's stage two holds the design. Open: what the "check now" listener is
(O-31). To settle with it: after a failed deploy `production` still differs
from what runs, so a restart of the deployer, or the next call, would try
the same commit again, while D-47 says a failed deploy is not tried again
by itself. No plan of pull requests is approved: propose one when step 10
is reached.

Before the first automatic deploy to production, run the whole of it end to
end on staging, with its own OAuth redirect address and its own secrets,
following a tag that accepts pre-release versions, so that a release
candidate can be deployed there without moving `production`.

## Step 11

D-47's stage three holds the design; with Swarm in place from step 9 it is
configuration and proof. Open: O-32, on which the spike bears (one backend
updated start-first did as well as two).

## Records

`docs/adr/` takes a record when the work it describes is finished, so none
is written yet. When each step is built, write records for the decisions of
2026-12-12 that it carries out: Swarm on one host (or the fallback), the
version as the name of a tag, and backups, at step 9; the nudged pull at
step 10.
