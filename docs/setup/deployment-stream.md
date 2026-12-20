# Deployment: steps 9 to 13

Before starting, read `docs/staging.md`, `docs/deployment-host.md`, the
deployment records in `docs/adr/` (ADR 36 and ADRs 42 to 58 and 62), and
"Stopping a server" in `docs/live-updates.md`. They hold the agreed
approach; this file holds only what a session needs beyond them.

Steps 9 to 11 are finished on public staging, because the production host
cannot be reached for now. Step 12 has a failed update of the backends roll
back by itself, also built on public staging. Step 13 sets up production,
puts the first version live there by hand, and confirms steps 10 to 12 on
it.

The production host, which an external party may provide, is touched only
in step 13; all other work on deployment is done on the development
machine. `docs/deployment-host.md` says what is always needed of the host
and what has a fallback.

**Every session of this work runs on Opus.** Whether a unit has a design
session of its own, and whether any of its work runs on Fable, is decided
for each unit when it starts.

## Ideas

Two proposals to make the deployment easier to operate. Neither is
scheduled; each is taken up when asked for. The approach is sound, but
operating it is hard to learn, because
`docs/staging.md` mixes everyday commands, emergency recipes and rationale,
and offers several ways to do one thing.

### An operator's guide

A short document, separate from `docs/staging.md`, for running a public
environment with no checkout on the host: what a person actually does, in
plain steps. `docs/staging.md` stays the reference. Documents alone, so it
needs no plan and is done in one session.

- Everyday tasks first: release a version (push a tag, the poller deploys
  it), check what runs (`status`, `/api/version`), roll back (tag the
  earlier commit as a new version).
- Then what to do when something goes wrong: a failed automatic deploy, a
  lock left behind, the hold and `resume`, changing a value, replacing a
  secret, and deploying images built locally when the registry or GitHub
  cannot serve them.
- On the host every command is the deployer image's, run with
  `docker run`. `deploy/deploy-version` is left out: it needs a checkout
  and is a testing tool (next idea).
- Open point: the `docker run` line is long. A short wrapper on the host
  (a script or shell alias) would make each command one word, but it is a
  file made by hand on the host. To decide in that session.

### Fold `deploy/deploy-version` into the release test

For a public environment, `deploy-version` does what the deployer image
does, from a checkout instead of the host: a second path to the same deploy.
Its one job nothing else does is the release test's: deploying a series of
versions, a rollback among them, to local staging, each built from its own
commit and deployed by its own scripts (`scripts/test`,
`internal/stagingcheck/release_test.go`).

The proposal: the release test checks out, builds and deploys each version
itself, and `deploy-version` and `internal/deployscripts/deployversion_test.go`
are removed, so `deploy/` keeps one way to deploy. A code change, so it
needs a design session and a plan. Points for that design:

- The release test is the main proof that a deploy keeps games playing;
  it must prove the same after the change.
- What `deploy-version` checks today (the tag on `origin`, its commit on
  `origin/main`, a clean copy whatever the checkout holds) is kept where
  the test needs it, and is otherwise the deployer's to guarantee.
- `docs/staging.md`, `docs/testing.md` and the records that name
  `deploy-version` (ADRs 45, 46, 48 and 49) change with it.

## Step 12

`failure_action: rollback` on the backends' update, so that a failed
update restores the previous backends by itself where today it pauses. It
changes what a failed deploy leaves behind. Its design starts from these
findings, none of them tested:

- A paused update leaves the service's definition naming the new image
  while the old backends run, so a later restart of a backend, after a
  crash or a reboot of the host, may start the broken version. Test this
  first.
- Who started a deploy is a label on the same definition, so a rollback
  would put the label back too, and the hold with it.
- The rollback itself replaces backends and needs its own order set to
  start a backend before it stops one.
- It needs a test with a backend made to fail as it starts, and the
  nearest such test takes 25 seconds in the `staging` job.

## Step 13

Production needs its values, written from `deploy/public.env.example` and
stored with `deploy/values production set`, and its four secrets, and nothing else from the
stack files (`docs/staging.md`). The first version goes live with a deploy
started by hand; then steps 10 to 12 are confirmed on production.

A deploy that skips a version is guarded by the deployer: before it
migrates, it refuses when a full release lies between the running version
and the one it deploys, unless a flag says `scripts/check-removals <running
version>` was run by hand. The removal check compares with the highest full
version alone, so a jump over a release that stopped using a column, to one
that drops it, is otherwise unguarded, and production may lag behind public
staging. Rejected as much larger: the deployer compiling the running
version's queries before it migrates, which needs `sqlc` and both versions'
files in its image, and the poller deploying each version in turn.

Production relies on nightly backups (`docs/future-ideas.md`, "Offsite
backups"), built when asked for.

Nothing refuses an edit to the first migration after go-live, and the
removal check skips whenever it is edited. To raise at go-live, when the
file is frozen.

Its last unit is **pruning**: the deployer removes unused images of this
project after a deploy that succeeded. It is for production alone, so it
must be proved without running it on the development machine's images.
What its design needs to know, found on the development machine:

- A stopped container keeps its image from being deleted, and Swarm keeps
  stopped ones as history: five tasks for each service slot, the running one
  included, and the last five runs of each job. The history is bounded and
  needs no cleaning.
- Docker's builder caps its own cache, at about 20 GiB here.

Check on the host before relying on the design:

- its architecture: x86_64, which the images CI publishes are built for;
- outbound HTTPS to `ghcr.io` and `pkg-containers.githubusercontent.com`
  for this project's images, and to Docker Hub for Postgres's;
- one trial emergency deploy, from images built on the development machine.

Points to check or propose while building step 13:

- On production, first of all, check that callers' real addresses arrive
  with Caddy's ports in host mode. Docker Desktop hides them, so this
  cannot be checked on the development machine. Use `spike/address/` on
  the unmerged branch `spike-swarm`: stock Caddy answering with the address
  it sees, on one port in host mode and one through ingress, called from
  the host's network and from the internet. **Keep the branch** until this
  check is done: it holds the only copy. Then check that ports 80 and 443
  reach Caddy, that the addresses are logged and counted by the rate
  limits, and that the host's router forwards the ports rather than
  proxying them. If host mode fails, Caddy runs outside Swarm in front of
  the stack; leaving Swarm is not the fallback.
- Swarm's ports, after the `docker swarm init` of `docs/staging.md`,
  autolock off: 2377/tcp and 7946/tcp and udp listen on loopback alone;
  4789/udp (VXLAN) listens on every address whatever `init` is given. A
  firewall rule drops 4789/udp from outside.
