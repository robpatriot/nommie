# Deployment: steps 9 to 12

Local and public staging are built (`docs/staging.md`): the images, the
stack files, the Caddyfile, the secrets and the deploy script that
production will use too. Before starting, read D-06, D-09, D-44, D-47,
D-49, D-50, "Stopping a server" in `docs/live-updates.md`, and the open
items O-31, O-32, O-43 and O-44.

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
share one, with a file of values each (D-47).

All work on the deployment process is done on the development machine. The
production host is touched only in a separate, later step (step 12), once the setup
is settled.

## The Swarm spike

A throwaway spike on the development machine showed that the one-shot steps
work as Swarm jobs and that rolling updates keep streams and calls working;
both are built into `deploy/` (`docs/staging.md`, ADR 0036). Its files are
on the unmerged branch `spike-swarm`, under `spike/`. **Keep the branch**
until the check of callers' addresses on the production host is done: it
holds the only copy of `spike/address/`. Delete it then.

### Rolling updates and streams

Start-first, one task at a time, with the backend's health check and
`stop_grace_period: 15s`, reaching the backends by the service's name:
every stream on a stopping task ended at its SIGTERM and was working again
within milliseconds on another task, and no unary call failed. One replica,
updated start-first, did as well as two: the new task is ready before the
old one stops.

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

Built on public staging: the parts of stage one that staging left out and
that need no production host. Its units, in this order, each with its own
design session and pull request:

1. **Deploying a version by its tag: built.** `deploy/deploy-version`,
   the commit at `GET /api/version`, the rollback order in `deploy/deploy`,
   and the CI job `release-test`, which runs on `main` only
   (`docs/staging.md`, `docs/testing.md`). Proven on public staging with
   unit 3.
2. **Images are no longer deleted by scripts: built.** Neither
   `scripts/staging reset` nor the release test deletes an image. The
   development machine is pruned by hand, with the command in
   `docs/staging.md`, which also describes a clean commit as public
   staging's normal path, not a guarantee.
3. **Publish from CI and pull: built and proven on public staging.**
   CI's `publish` job pushes the images the `staging` job tested to GHCR
   once every job on `main` has passed; `.github/workflows/release.yml`
   adds a version to them on the push of its tag; `deploy/deploy-version`
   pulls them for a public environment, and their being there replaces the
   release gate that asked GitHub's API (`docs/staging.md`, ADRs 46 and
   47). Public images are named under `ghcr.io/robpatriot/`, local ones
   not. The production host is x86_64, so images are built for amd64
   alone. The proof: `v2026.12.1` on `5102f22`, `v2026.12.2` on
   `b15969d`, then `v2026.12.3` on `5102f22` again, each deployed with
   `deploy/deploy-version staging` from the published images. The first
   replaced Caddy, whose image was renamed, and the others left it alone;
   the third was taken for a rollback and published before it replaced
   the backend, which the deploy's log and the start times of Swarm's
   tasks both showed. Public staging runs `v2026.12.3`; the next version
   is `v2026.12.4`, or the first of a later month.
4. **The published files: built; one deploy left to prove.**
   `deploy/publish`, which the front end's image runs, removes a build's
   files thirty days after it was replaced, by their modification times
   and the list `.meta/published` in the volume, a folder Caddy answers
   404 for (`docs/staging.md`). `v2026.12.4` on `147fa90` was deployed to
   public staging and its publish wrote the list, then at `/.published`,
   where Caddy served it; `v2026.12.5` names the same commit and was
   deployed too. Left, when told to: once CI has published the images of
   the merge that moved the list, tag it `v2026.12.6` and deploy
   it to public staging; then remove the old list, which nothing else
   removes, with the front end's image the deploy pulled:
   `docker run --rm -v nommie-staging_site:/site ghcr.io/robpatriot/nommie-frontend:<commit> rm /site/.published`.
   `/.published`, `/.meta/` and `/.meta/published` on the site then answer
   404. The first publish into `.meta` finds no list there and so counts
   every file as replaced at that publish: nothing is due for removal for
   thirty days.

Step 9 is finished once unit 4 is proven. Next: step 10's unit 1.

At the end of step 9, after unit 4:

- **Two publishes racing on Caddy's tag.** `scripts/publish-images` asks
  whether a tag is there, then pushes. Two runs on `main` that both
  rebuilt Caddy after a change to its Dockerfile can both find it absent,
  and the second push replaces the first, against "a tag is written once".
  Accepted for now and described in `docs/staging.md`. A concurrency group
  on the `publish` job was considered and not taken: GitHub cancels a
  waiting job when a third run arrives, which would leave a commit
  unpublished until its job is run again by hand.

Learned in unit 3:

- `docker stack config` does not refuse an unset `${VAR?}` when another
  variable follows in the same value, as the tag does in every image's
  name. `deploy/deploy` always sets `IMAGE_PREFIX`.
- `docker buildx imagetools create` writes to a registry on `localhost` over
  plain http. Without `--prefer-index=false` it wraps a single image in an
  index, whose digest differs.
- On Docker Desktop the daemon reaches a container published as
  `-p 127.0.0.1:0:5000`, but not as `-p 127.0.0.1::5000`, whose port the
  desktop's own proxy gives: the release test's registry uses the first.
- A version's images are tagged one after another, the backend last, so a
  later deployer can take a version's backend tag to mean all three are
  there.
- GHCR answers a signed-in caller `absent` about a package that does not
  exist yet, not `denied`.
- The packages were public from their first publish, as the repository is,
  which the images' source label links them to: none is set public by hand.
- GHCR now and then fails a `docker push` with "unknown blob" after some
  layers have gone up; other projects report the same. It is the registry,
  not the images: the runner's Docker (28.0.4, the classic image store, not
  containerd) saved, loaded and pushed the same kind of image to a plain
  registry without fault, and the failed job, run again on the same
  artifact, pushed all three. The answer is to run the job again; layers
  that went up stay. A retry inside `scripts/publish-images` was
  considered and not taken.
- The `staging` job took 6m18s on the first run on `main` (5m20s on its
  pull request), over its budget of about five minutes. Watch whether that
  repeats.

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

1. **The deployer, started by hand.** The container, the lock in the swarm,
   the hold's label, and `resume`. It includes making `deploy/deploy`'s last
   check work from anywhere, since inside a container `127.0.0.1` is the
   container; the same change makes a deploy over SSH work. It settles
   O-43.
2. **Polling.** It settles O-44.
3. **The entry point GitHub calls.** It settles O-31.

Points to weigh in unit 1, none decided:

- Asking the site from a container on the stack's network would serve all
  three ways of deploying, but does not show that the published ports
  answer.
- Which commit's `deploy/` the deployer runs, its own or the version's.
  `deploy/deploy-version` uses the version's, since the stack files must
  match the images. That takes a checkout from `github.com`, and so does
  the order of a rollback, which compares commits.
- How the deployer's own image is published and replaced. It must not
  replace itself during a deploy.
- `deploy/deploy` judges a task settled by comparing the task's time with
  the clock of the machine the script runs on. Over SSH those are two
  clocks.

For unit 2: after a failed update the service already names the new image,
so its image does not show whether a deploy succeeded. That a version
failed must be recorded in some other way.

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

Production needs its file of values, made from `deploy/public.env.example`
(O-43 asks where it lives), and its four secrets, and nothing else from the
stack files (`docs/staging.md`). The first version goes live with a deploy
started by hand; then steps 10 and 11 are confirmed on production.

Its last unit is **pruning**: the deployer removes unused images of this
project after a deploy that succeeded. It is for production alone, so it
must be proved without running it on the development machine's images.

Check on the host before relying on the design:

- its architecture: x86_64, as built for since step 9's unit 3;
- outbound HTTPS to `ghcr.io` and `pkg-containers.githubusercontent.com`
  for this project's images, to Docker Hub for Postgres's, and to
  `github.com` if the deployer checks commits out;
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
writes its own: the deployer and the hold, at step 10's unit 1; polling, and the call, at its
units 2 and 3; Swarm on one host (or the fallback), at step 12.
