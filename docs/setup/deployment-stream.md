# Deployment: steps 9 to 11

Nothing here is built. Read D-06, D-09, D-21, D-44, D-47 to D-50 and the
open items O-31 and O-32 before starting.

The build order ends with three deployment steps (D-47, D-51): step 9
deploys one backend by a script run on the host, and the first version goes
live there; step 10 makes deployment automatic; step 11 adds rolling updates
and the second backend instance in production. Steps 10 and 11 are learning
goals: explain the reasoning while building each of the three, since
understanding it is a goal, not only having it work.

The approach was agreed on 2026-12-12 and is recorded in D-47, D-48 and
D-50: Docker Swarm from step 9, after a spike; the version as the name of a
git tag; a rollback as a new release; a nudged pull for step 10; backups to
Cloudflare R2, encrypted with `age`; external monitoring deferred. This
file holds what a session needs beyond those decisions.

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

## First: the Swarm spike

A throwaway spike decides whether Swarm is used. Compose is the fallback if
it fails, and D-47 is then corrected. It answers:

- Whether the one-shot steps (the migration and the frontend publish) work
  as Swarm jobs that run again on each deploy, and whose result a script
  can wait for.
- Whether Caddy, with its ports published in host mode, sees callers'
  addresses. Swarm's ingress network hides them, and the rate limits key
  on them (D-21).
- How streams behave during a rolling update, and whether Caddy stops
  sending to a task that is draining.

Points to settle in the spike, or to carry from it into step 9:

- **Several files.** `docker stack deploy` accepts more than one `-c` file,
  for a base and a file of differences: Docker's documentation and the
  help of Docker 29 both say so (checked on 2026-12-12). An earlier note
  here said it did not. The documentation does not say how the files are
  combined, and a stack reads the older version 3 format, not everything
  Compose accepts. Confirm that the two files combine as wanted. Merging
  them first with `docker compose config` is the alternative.
- **Waiting.** `docker stack deploy` returns at once by default
  (`--detach` is true). See whether `--detach=false` is enough for the
  deploy script to wait on, for services and for jobs.
- **Start-up order.** A stack file ignores `depends_on`. The deploy script
  holds the order of a deploy, but nothing orders the services when the
  host restarts. Today the backend pings the database once and exits.
  Decide whether Swarm restarting it is enough or it should try again
  itself.
- **Unattended restart.** Leave Swarm's autolock off, so that the host
  comes back by itself after a restart.
- **Swarm's own ports** (2377, 7946 and 4789) must not be reachable from
  outside the host's network.

**The staging stack waits for this spike.** It is the second half of the
back end's ninth pull request (`backend-stream.md`) and would have been
built on Compose. With Swarm agreed, the spike comes before that design, or
the staging stack is built twice. `just dev`, the first half, does not
wait. The handover's order of work says the same; `backend-stream.md` does
not yet, and is the back end track's to change.

## Step 9

- **Releases.** The same tags are used from the start: tag the commit, then
  run the deploy script on the host, naming the tag. `v2027.3.1` is the
  first release of March 2027 and `v2027.3.1-rc.1` a candidate for staging.
  Only the commit is built into the binary.
- **The deploy script holds the order:** migrate, update the backends,
  publish the frontend. When its target is an ancestor of the commit that
  is running, it reverses: the frontend first. This settles an earlier
  question here, whether the stack could hold the order so that the script
  stayed thin: it cannot, since a stack file ignores `depends_on`.
- The frontend is published to a Docker volume by a one-shot step, last in
  a deploy and first in a rollback. A build's files are removed once it has
  been replaced for 30 days, and a page that finds one of its files missing
  asks the user to reload.
- **Credentials** live in Swarm's secret store and are read through `_FILE`
  variables. Other settings stay plain variables. Keep a copy of each
  credential in a password manager, off the host: Swarm holds the only
  other one.
- **The database starts empty.** v2 is removed entirely and no data is
  brought across.
- Both database roles of D-47 arrive here. Until then one role owns the
  schema and runs the tests. When the second arrives, the test databases
  need its privileges granted too: default privileges belong to one
  database and are not copied from the server.
- Behind Caddy in production, as in staging: forward `/api` alone, keep
  `/healthz` and `/readyz` private, and set `TRUSTED_PROXIES` to `private`
  (`backend-stream.md`, ninth pull request).
- **Backups (D-48).** A short script of the project's own in a small image:
  `pg_dump`, compress, encrypt with `age` to a public key, upload to
  Cloudflare R2.
  - The private key is kept off the host.
  - The key for R2 can only write to the one bucket, and a rule on the
    bucket deletes after 30 days.
  - Check R2's free terms before setting it up. Backblaze B2 is the
    alternative.
  - The script calls a heartbeat address after a success if one is set,
    and does nothing if none is.
- **A known gap:** external monitoring is deferred (D-50), so a backup job
  that stops goes unnoticed until it exists.

Points to check or propose while building step 9:

- On production, check that ports 80 and 443 reach Caddy and that callers'
  real addresses arrive, as logged and as counted by the rate limits. Check
  that the host's router forwards the ports rather than proxying them.
- Set each backend's `stop_grace_period` above its shutdown deadline (about
  ten seconds, D-21). Docker's default is also ten seconds, after which it
  kills the process, so the two collide unless one is changed. Put the reason
  in a comment beside the setting.
- Make the containers that production can run without (the backup job, and
  later the metrics exporter, monitoring and any deployer) genuinely
  optional, so that a fault in one never stops a deploy. Compose profiles
  were the first thought; check what a stack offers, a separate stack
  being one way.
- A `just` command that shows production's logs, pretty-printed by `jq`.

## Step 10

Decided (D-47, stage two): CI publishes each merge's images to GitHub's
registry. Publishing a GitHub release makes the version tag, and CI points
the registry's `production` tag at that commit's images. The same CI job
then calls the host with "check now", a call that names no commit and whose
content is ignored. The deployer on the host looks up `production` and
deploys if it differs from what runs; it also looks once when it starts,
and never on a schedule. The CI job watches the public version endpoint and
fails if the new commit does not appear within a few minutes, which is how
a failed deploy reaches a person. The address the job calls sits behind
Caddy on one path and is rate limited. Not every merge deploys.

A rollback is a new release published on the earlier commit. Nothing is
rolled back by hand unless the automation is broken, and then `production`
must be moved back too, or the deployer would deploy the fault again when
it next starts.

Open: what the "check now" listener is (O-31). To settle with it: after a
failed deploy `production` still differs from what runs, so a restart of
the deployer, or the next call, would try the same commit again, while
D-47 says a failed deploy is not tried again by itself. No plan of pull
requests is approved: propose one when step 10 is reached.

Before the first automatic deploy to production, run the whole of it end to
end on staging, with its own OAuth redirect address and its own secrets,
following a tag that accepts pre-release versions, so that a release
candidate can be deployed there without moving `production`.

## Step 11

With Swarm in place from step 9, this step is configuration and proof.

What must stay compatible across a deploy is decided (D-47): old pages keep
working unless a change raises the compatibility number; an open page is
prompted to reload when the published build differs from its own; a
migration removes something only one deploy after the backend stopped using
it, which CI checks; a rollback goes back one deploy and never reverses a
migration.

Open (O-32): whether two backends always run, and whether replacing Caddy
or Postgres may interrupt every connection.

Until step 11, build to the scaling rules (D-09) and build graceful shutdown
(D-21), but build nothing else for the later stages. Swarm is the one
exception.

## Records

`docs/adr/` takes a record when the work it describes is finished, so none
is written yet. When each step is built, write records for the decisions of
2026-12-12 that it carries out: Swarm on one host (or the fallback), the
version as the name of a tag, and backups, at step 9; the nudged pull at
step 10.
