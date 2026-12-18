# Deployment: steps 9 to 12

Local and public staging are built (`docs/staging.md`): the images, the
stack files, the Caddyfile, the secrets and the deploy script that
production will use too. Before starting, read D-06, D-09, D-44, D-47,
D-49, D-50, "Stopping a server" in `docs/live-updates.md`, and the open
items O-31 and O-32.

The build order ends with four deployment steps (D-47, D-51). Steps 9 to
11 are built and proven on public staging, because the production host
cannot be reached for now: step 9 deploys one backend, from images CI
publishes, by a script given a version tag; step 10 makes deployment
automatic; step 11 adds rolling updates and proves two backends side by
side. Step 12 sets up production, puts the first version live there by
hand, and confirms steps 10 and 11 on it. Steps 10 and 11 are learning
goals: explain the reasoning while building each of the three, since
understanding it is a goal, not only having it work.

D-47 and D-50 hold the agreed approach. This file holds only what a session
needs beyond those decisions.

## Environments

- **Development:** the development machine, with the backend and the
  frontend dev server running on it directly and only Postgres in Docker,
  under Compose, with settings in `.env`.
- **Staging:** the same machine, running the whole stack on Swarm from the
  production images: `docs/staging.md`. Local staging, and public
  staging, the same stack under a real name, are built.
- **Production:** the production host, which an external party may provide.
  D-47 ("Docker Swarm") says what is always needed of it and what has a
  fallback.

Every environment shares `deploy/stack.yaml`, with a small file of
differences: local staging has its own, and public staging and production
share one, with values stored in the swarm for each (D-47).

All work on the deployment process is done on the development machine. The
production host is touched only in a separate, later step (step 12), once the setup
is settled.

## The Swarm spike

A throwaway spike showed that the one-shot steps work as Swarm jobs and
that rolling updates keep streams and calls working; both are built into
`deploy/` (`docs/staging.md`, ADR 0036). Its files are on the unmerged
branch `spike-swarm`, under `spike/`. **Keep the branch** until the check
of callers' addresses on the production host is done: it holds the only
copy of `spike/address/`. Delete it then.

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

- **Start-up with nothing ordering it.** A real restart of the host or the
  daemon was not tried, so whether completed jobs run again then is unknown.
- **Swarm's ports** after the `docker swarm init` of `docs/staging.md`,
  autolock off: 2377/tcp and 7946/tcp and udp listen on loopback alone;
  4789/udp (VXLAN) listens on every address whatever `init` is given. On
  production, a firewall rule drops 4789/udp from outside.

## Points to raise

- The CI job `staging` is to be made a required check on `main` once it has
  passed a few times. The ruleset is a setting on GitHub, changed there by
  the repository's owner; `docs/development.md` is edited when it is, not
  before.
- The `staging` job's first run on `main` after images were published from
  CI took 6m18s, against a budget of about five minutes
  (`docs/setup/test-speed.md`). Watch whether that repeats.

## Step 9

Finished and proven on public staging: deploying a version by its tag,
scripts that delete no image, publishing from CI and pulling, and removing
the files of replaced builds (`docs/staging.md`, ADRs 46 and 47). Public
staging runs `v2026.12.7`, which has a deployer and no poller; the next
version is `v2026.12.8`, or the first of a later month.

### Images left behind

What a design needs to know about images on a host, found on the
development machine:

- A stopped container keeps its image from being deleted, and Swarm keeps
  stopped ones as history: five tasks for each service slot, the running one
  included, and the last five runs of each job. The history is bounded and
  needs no cleaning.
- Docker's builder caps its own cache, at about 20 GiB here.

## Step 10

D-47's stage two holds the design. It is built on public staging, where the
deployer accepts candidates. Its units, in this order, each with its own
design session and pull request:

1. **The deployer, started by hand.** Built and proven on public staging
   (ADRs 48, 49 and 50, `docs/staging.md`).
2. **Polling.** Built (ADRs 51 and 52, `docs/staging.md`, "Polling").
   Next: its proof on public staging (below).
3. **The entry point GitHub calls.** It settles O-31.

### Unit 2's proof on public staging

For whoever runs the site, once unit 2 has merged:

1. Store the values again with the two new lines, `SITE_DEPLOYS=poll` and
   `SITE_ACCEPTS=candidates`: `deploy/values staging show >
   deploy/staging.env`, add them, `deploy/values staging set <
   deploy/staging.env`. Keep the copy off the machine, then delete the
   file.
2. Tag a version on this unit's merge commit and deploy it by hand with its
   deployer, as `docs/staging.md` shows under "Deploying". Check that
   `docker service ls` shows `nommie-staging_poller` at `1/1`.
3. Run the deployer's `resume staging`.
4. Tag a version on a later commit of `main` that has published images, and
   watch it arrive with the deployer's `status staging` and
   `docker service logs nommie-staging_poller`, then at
   `https://<the site's name>/api/version`.
5. A version whose deploy fails is not tried again: `status` shows it
   failed, and the poller's log that it was already started.

### For unit 3

- The poller is written as a look that anything can trigger
  (`deploy/poll --once`), and it listens to nothing.

Public staging is down while the development machine is off or asleep, so a
call to it fails then.

## Step 11

D-47's stage three holds the design. It is built on public staging; with
Swarm already in place it is configuration and proof. One backend updated
start-first is the default; two running all the time must be tested and
shown to work with no fault. Open: O-32.

A point to weigh when this step is designed, not decided:
`failure_action: rollback` on the backends' update, which the spike did not
try, so that a failed update restores the previous backends by itself where
today it pauses.

## Step 12

Production needs its values, written from `deploy/public.env.example` and
stored with `deploy/values production set`, and its four secrets, and nothing else from the
stack files (`docs/staging.md`). The first version goes live with a deploy
started by hand; then steps 10 and 11 are confirmed on production.

Weigh again a message sent when an automatic deploy fails or holds, by
email or a webhook from the poller: rejected for public staging, which has
one operator, and buildable on the poller's record.

Its last unit is **pruning**: the deployer removes unused images of this
project after a deploy that succeeded. It is for production alone, so it
must be proved without running it on the development machine's images.

Check on the host before relying on the design:

- its architecture: x86_64, as built for since images were published from CI;
- outbound HTTPS to `ghcr.io` and `pkg-containers.githubusercontent.com`
  for this project's images, and to Docker Hub for Postgres's;
- SSH access to its Docker;
- one trial emergency deploy, from images built on the development machine.

Points to check or propose while building step 12:

- On production, first of all, check that callers' real addresses arrive
  with Caddy's ports in host mode, with `spike/address/` (the spike,
  above), then that ports 80 and 443 reach Caddy and that the addresses
  are logged and counted by the rate limits. Check that the host's router
  forwards the ports rather than proxying them. If host mode fails, Caddy
  runs outside Swarm.
- Nothing on production runs through `just`: it loads `.env` into every
  recipe, so a stray `.env` could reach a deploy, and it would be one more
  tool on the host. `just` stays for local staging on the development
  machine.

At go-live, before any page is served to players, restore the comparison
of the API's definitions with `main` in `scripts/lint`:
`buf breaking --against '.git#ref=origin/main'`, with a check that
`origin/main` has been fetched, and give the `lint` job in
`.github/workflows/ci.yml` the full history again (`fetch-depth: 0`), so
that CI has `main` to compare with. It was removed while nothing was deployed,
so that a field could change type in place; `buf.yaml` still holds its
rules. From then on a change that would break a page loaded before it
fails the lint.

## Records

`docs/adr/` takes a record when the work it describes is finished. Each unit
writes its own: the call, at step 10's unit 3; Swarm on one host (or the
fallback), at step 12.
