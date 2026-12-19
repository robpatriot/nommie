# Deployment: steps 9 to 12

Local and public staging are built (`docs/staging.md`): the images, the
stack files, the Caddyfile, the secrets and the deploy script that
production will use too. Before starting, read `docs/staging.md`,
`docs/deployment-host.md`, the deployment records in `docs/adr/` (ADR 36 and
ADRs 42 to 58), and "Stopping a server" in `docs/live-updates.md`.

The build order ends with four deployment steps. Steps 9 to
11 are built and proven on public staging, because the production host
cannot be reached for now: step 9 deploys one backend, from images CI
publishes, by a script given a version tag; step 10 makes deployment
automatic; step 11 adds rolling updates and proves two backends side by
side. Step 12 sets up production, puts the first version live there by
hand, and confirms steps 10 and 11 on it. Steps 10 and 11 are learning
goals: explain the reasoning while building each of the three, since
understanding it is a goal, not only having it work.

`docs/staging.md` and the deployment records hold the agreed approach. This
file holds only what a session needs beyond them.

## Environments

- **Development:** the development machine, with the backend and the
  frontend dev server running on it directly and only Postgres in Docker,
  under Compose, with settings in `.env`.
- **Staging:** the same machine, running the whole stack on Swarm from the
  production images: `docs/staging.md`. Local staging, and public
  staging, the same stack under a real name, are built.
- **Production:** the production host, which an external party may provide.
  `docs/deployment-host.md` says what is always needed of it and what has a
  fallback.

Every environment shares `deploy/stack.yaml`, with a small file of
differences: local staging has its own, and public staging and production
share one, with values stored in the swarm for each (`docs/staging.md`).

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
the files of replaced builds (`docs/staging.md`, ADRs 46 and 47).

### Images left behind

What a design needs to know about images on a host, found on the
development machine:

- A stopped container keeps its image from being deleted, and Swarm keeps
  stopped ones as history: five tasks for each service slot, the running one
  included, and the last five runs of each job. The history is bounded and
  needs no cleaning.
- Docker's builder caps its own cache, at about 20 GiB here.

## Step 10

Finished and proven on public staging: the deployer started by hand, and
polling (ADRs 48 to 52, `docs/staging.md`).

## Step 11

Built on public staging; with Swarm already in place it is configuration
and proof. The design:

- A deploy starts a backend on the new version and waits for it to report
  ready before the old one is told to stop. The old one shuts down
  gracefully (`docs/live-updates.md`, "Stopping a server"), and its streams
  reconnect to the new one at once. Swarm's rolling update performs the
  switch; the spike moved every stream within about 20 ms, with no failed
  call.
- One backend is the default, and a second exists only during a deploy,
  started first. Two running all the time is supported and must be tested
  and shown to work with no fault. Caddy spreads calls across the two and
  sends none to an instance that is not yet ready or is stopping.
- Old and new backends share one database during a deploy, and at most two
  backend versions run together. A migration must leave the schema usable
  by the version still running (ADR 58).
- A page is never newer than a backend that may answer it: the frontend is
  published only once every backend is on the new version. A rollback goes
  the other way: frontend first, then backends.
- A page older than the backend works by default. Pages the backend must
  refuse, and the reload prompt, are built (ADRs 53 and 57).
- Proof: deploy while a game is in play; nobody is disconnected for longer
  than a stream takes to reconnect, and no move is lost.

Built: the backend refuses a page older than its compatibility number with
`CLIENT_TOO_OLD`, the page shows a screen asking for a reload, and the lint
compares the API's definitions with the base commit's, a raised number
being its only override (`docs/api.md`, ADR 53). A page that still works
offers a reload once a different page is published, by a build id that is a
hash of the built page, and every call sends that id for the request log
(`docs/web-app.md`, "A newer page"; ADR 57). The lint checks that a
removal from the schema waits a release, by compiling the highest full
version's queries against the schema with `sqlc`; it skips while the first
migration is edited in place (`docs/staging.md`, "Removing from the
schema"; ADR 58).

The unit still to build, designed in its own session: the proof on public
staging, a deploy while a game is in play.

Open points:

- `failure_action: rollback` on the backends' update, which the spike did
  not try, so that a failed update restores the previous backends by itself
  where today it pauses. To weigh when designed, not decided.
- Nothing refuses an edit to the first migration after go-live, and the
  removal check skips whenever it is edited. To raise at go-live, when the
  file is frozen.

## Step 12

Production needs its values, written from `deploy/public.env.example` and
stored with `deploy/values production set`, and its four secrets, and nothing else from the
stack files (`docs/staging.md`). The first version goes live with a deploy
started by hand; then steps 10 and 11 are confirmed on production.

Weigh again guarding a deploy that skips a version. The removal check
compares with the highest full version alone, so a jump over a release
that stopped using a column, to one that drops it, is not guarded; the rule
for releases and a hand check cover it (`docs/staging.md`, "Deploying").
Production may lag behind public staging, which makes such a jump likelier.
Rejected for step 11 as much larger: the deployer compiling the running
version's queries before it migrates, which needs `sqlc` and both versions'
files in its image, and the poller deploying each version in turn.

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
- Take a dump of the database immediately before a migration that removes
  anything (`docs/staging.md`, "Removing from the schema").

## Records

`docs/adr/` takes a record when the work it describes is finished. Each unit
writes its own: Swarm on one host (or the fallback), at step 12.
