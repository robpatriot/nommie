# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

## The AI players

`docs/open-work-ai.md` holds where the players stand, how a change is
judged, the recommended order of work and every idea, tried or not, with
what the simulator would add for them.

## Agreed

### Production

Production runs on a host that an external party may provide;
`docs/deployment-host.md` says what is always needed of it and what has a
fallback. It waits until that host can be reached, and public staging
stands in until then. All other work on deployment is done on the
development machine, and the host is touched only by this work.

First, on the host:

- its architecture is x86_64, which the images CI publishes are built for;
- outbound HTTPS reaches `ghcr.io` and `pkg-containers.githubusercontent.com`
  for this project's images, and Docker Hub for Postgres's;
- callers' real addresses arrive with Caddy's ports in host mode. Docker
  Desktop hides them, so the development machine cannot show it. Use
  `spike/address/` on the unmerged branch `spike-swarm`, which holds the
  only copy and is kept until this is done: stock Caddy answering with the
  address it sees, on one port in host mode and one through ingress, called
  from the host's network and from the internet. Then check that ports 80
  and 443 reach Caddy, that the addresses are logged and counted by the
  rate limits, and that the host's router forwards the ports rather than
  proxying them. If host mode fails, Caddy runs outside Swarm in front of
  the stack; leaving Swarm is not the fallback. On Linux, Docker's port
  rules bypass `ufw`;
- one trial emergency deploy, from images built on the development
  machine.

Then production's values, written from `deploy/public.env.example` and
stored with `deploy/scripts/values production set`, and its four secrets,
and nothing else from the stack files (`docs/public-environments.md`). The
first version goes live with a deploy started by hand; then automatic
deploys, rolling updates and the automatic rollback of a failed update are
confirmed on production. Production relies on offsite backups (below),
built when asked for.

To raise at go-live, when the first migration is frozen: nothing refuses
an edit to it afterwards, and the removal check skips whenever it is
edited.

The last unit is **pruning**: the deployer removes this project's unused
images after a deploy that succeeded. It is for production alone, so it is
proved without running it on the development machine's images. What its
design needs to know:

- A stopped container keeps its image from being deleted, and Swarm keeps
  stopped ones as history: five tasks for each service slot, the running
  one included, and the last five runs of each job. The history is bounded
  and needs no cleaning.
- Docker's builder caps its own cache, at about 20 GiB on the development
  machine.
- The image each deploy names `nommie-deployer:<environment>` is in use
  even when no container holds it: the operator's `deployer` runs it. Keep
  it, and the image it names.

### Grafana on public environments

Grafana runs on local staging alone (`docs/monitoring.md`). Its purpose is
to see what public staging does day to day, and to learn the stack.
Readiness for a load test is configured later, and alerts wait until there
is a baseline to set them against.

Agreed: Grafana is reached through Caddy on a hostname of its own, signed
in with Grafana's own Google sign-in: an OAuth client of its own, its
secret a swarm secret, the password form off, one allowed email. No
backend code. Local staging rehearses all of it but what the design
settles:

- whether Grafana uses its Google provider or the generic one it uses with
  the fake provider on local staging;
- the hostname, its DNS record and its certificate, in
  `deploy/grafana-site.public`, a comment alone until then;
- the allowed email as a stored value of the environment, and the role
  rule built from it (on local staging it is written into
  `deploy/monitoring.local.yaml`);
- Grafana's client secret, which `deploy/scripts/monitoring` makes only for
  `local`;
- how an update to Grafana, Loki or Alloy gets noticed, since Grafana's
  image will face the internet. Dependabot's Docker Compose support reads
  only files with `compose` in their name. Naming `deploy/monitoring.yaml`
  so is an option, not taken so far because it would sit beside
  `deploy/compose.yaml` and `deploy/compose.dev.yaml`, which are run with
  `docker compose`, and pass for one of them. A Dockerfile per image
  holding only a `FROM` line was rejected: two images built and published
  that add nothing.

Rejected, not to reopen without asking:

- A forwarder container binding Grafana to loopback for an SSH tunnel: no
  more containers than needed.
- Caddy admitting Grafana's callers by address: it fails open. Docker
  Desktop shows every caller as its gateway, and on production it depends
  on the address check above.
- A client certificate for Grafana: no sign-in from a new machine.
- Grafana's password form exposed on its own.

### The size of Loki's store

On or after 26 December 2026, a week after monitoring started on public
staging, read the size of `nommie-staging-monitoring_loki-data`
(`docker system df -v`). If it is more than the disk can spare over 30
days, the retention, 30 days with no limit on size, is raised for
decision.

## Future ideas

Ideas worth building one day, none of them agreed or planned. Read them
only when choosing what to do next.

### "Your turn" notifications by Web Push

**The problem.** A game may be paused and resumed later, and survives the
pause, but nothing tells a player that a game is waiting for them. Once
they leave the tab the game stalls until someone chases them by hand.

**The idea.** When it becomes a person's turn and they have no stream open,
send a push notification to each device they have enabled. Tapping it opens
the game. At most one notification per game per wait. A setting turns it on,
and it stays off until the browser has granted permission.

**How Web Push works.**

1. The page asks the browser for a subscription: an endpoint URL at the
   browser maker's push service, and two keys. The page sends it to the
   server, which stores it against the user. One user may have several, one
   for each device.
2. To notify, the server encrypts a short message with the subscription's
   keys and posts it to the endpoint, signed with the project's own key pair
   (VAPID) so that the push service knows the sender.
3. The push service wakes the page's service worker on the device, even with
   the tab closed, and the worker shows the notification.

The endpoints belong to Google (Chrome, Edge, Android), Mozilla (Firefox)
and Apple (Safari). The server needs no account with any of them and treats
every endpoint alike.

**Reach.** Desktop browsers receive it while the browser runs. Android is
reliable. On iPhone and iPad it works only once the site is installed to the
home screen (iOS 16.4 or later), so installing to the home screen belongs in
the same piece of work. That also brings the service worker the two share.

**Points for its design.**

- Keep the message minimal, such as the game's name and that it is the
  reader's turn. The content is encrypted end to end, but the push service
  sees the endpoint, the timing and the size.
- Processes hold no state, so which notifications are due must be decided
  from Postgres, and must survive a restart without sending twice.
- A push service answers 404 or 410 for a subscription that has gone; the
  server then deletes it.
- The VAPID private key is a credential and goes in Swarm's secret store.
- Production needs outbound HTTPS to the push services.
- The standard library has the cryptography needed (`crypto/ecdh`,
  `crypto/hkdf`), so the message encryption can be written without a
  dependency, at perhaps 150 lines. A library such as `webpush-go` is the
  alternative: encryption written by hand is easy to get subtly wrong, so
  the choice needs weighing.
- Email notifications are left out: they bring a mail provider,
  deliverability and personal data in a further system.

### A "Saved" confirmation on the settings page

No setting says that a change was saved: a choice shows at once, and a
typed value (the display name, the pause length) simply stays. A screen
reader hears nothing when a typed value has been stored. A confirmation, if
wanted, is one way for every card, such as a short status line in a polite
live region, cleared by the next change.

### Offsite backups

**The problem.** Finished games are kept indefinitely and the database holds
real accounts, but its only copy is the Docker volume on the host. Losing
the disk or the volume loses everything.

**The idea.** A nightly job dumps the database with `pg_dump`, compresses
and encrypts the dump, and uploads it to object storage off the host.

**Points for its design.**

- Encrypt before upload, with `age`, to a public key: the dump holds
  people's email addresses. The host holds only the public key, so it can
  make a backup and cannot read one. The private key is kept off the host.
- Store the dumps in Cloudflare R2, with a key that can only write to that
  one bucket. Check R2's free terms first; Backblaze B2 is the alternative.
  Public staging may need a bucket apart from production's.
- A rule on the bucket deletes each dump after 30 days, so that stored
  backups never grow without bound.
- The job is a short script of the project's own in a small image, not a
  ready-made backup image. It runs as a stack of its own, so that a fault in
  it never stops a deploy.
- The job also runs by hand, as one command, before a deploy that might
  go wrong. No other dump is taken before a migration: a restore goes back
  to the last backup.
- A missed run goes unnoticed unless something watches for it. The script
  calls a heartbeat address after each success if one is set.
- A script restores a chosen dump into a database. Prove it once for real:
  download a dump, load it into a scratch Postgres with that script, and
  check the row counts. Repeat after any change to the job or the script.

### Monitoring

Logs are the only observability: structured, one line per request,
carrying the trace id, and gathered by Alloy into Loki
(`docs/monitoring.md`).

- **External monitoring.** An uptime check and, once there are offsite
  backups, a receiver for their job's heartbeat, without which a job that
  stops goes unnoticed. The uptime check would fetch the public version endpoint, since `/healthz` and
  `/readyz` are private behind Caddy.
- **Error reporting to a service** such as Sentry.
- **Metrics and dashboards,** part of learning how the system scales. The
  first load test is the natural point. In order, each working before the
  next: Prometheus with its default scrapes and the Postgres exporter;
  tracing, carrying the trace id into spans. Keep about six months of
  each, logs included. The first alerts: the backend's
  response time, and open streams growing faster than signed-in users,
  which points to streams that are not being closed.
  Prometheus would find each backend by Swarm's DNS name `tasks.backend`
  rather than through the Docker socket. The Go metrics library,
  `prometheus/client_golang` or OpenTelemetry, is chosen with tracing in
  view.
- Each of these is an optional container, so a fault in one never stops a
  deploy: production must run without them.
- **The logs of a deploy started by a person in Loki.** Alloy keeps the
  automatic deploy's container, whose log holds the deploy's report, and
  drops every container it does not know. A person's `up` runs in the
  container they start with `docker run --rm`, which has no name Alloy
  knows, or, given a version, in `nommie-<environment>-up`, which Alloy does
  not keep either. Keeping the latter needs only Alloy's rule; the former
  needs a name or label in the command a person types, which nothing
  enforces.
- **The migration and publish jobs' lines in Loki.** Alloy reads only
  containers it finds running, every five seconds, and the jobs exit within
  a second, so a successful run's lines are lost; a failed one's reach Loki
  only through an automatic deploy's own log. Whatever reads them must not
  slow a deploy or tie the site's stacks to monitoring.
- **A filtered proxy in front of the Docker socket,** for Alloy. Alloy only
  reads logs, but the socket amounts to root on the host. A proxy holding
  the socket would allow GET on `_ping`, `version`, `events`,
  `containers/json` and a container's `json` and `logs`, and refuse
  everything else, so that Alloy runs without root and without the socket.
  The filter must match whole paths: one that allows every path under
  `/containers` also lets through `archive` and `export`, which read files,
  secrets included, from any container. `wollomatic/socket-proxy` matches
  each method against an anchored pattern; Tecnativa's
  `docker-socket-proxy` matches by prefix, which is that trap.

### An entry point for GitHub to call the deployer

**The problem.** A poller finds a new version only at its next look, so a
tagged version waits up to one interval before its deploy starts. A host
that can accept an inbound call could start the deploy at once.

**The idea.** When a version is released, GitHub calls the host, and the
poller's look runs now. The call carries no instruction: it only makes the
deployer look, and the deployer learns what to deploy from the registry.
`deploy/scripts/poll --once` is already that look, written so that anything can
trigger it; the poller listens to nothing today. A host that accepts no
inbound call keeps polling.

**What it must settle.**

- Whether the call arrives through Caddy on a path of its own, with a rate
  limit, or another way.
- Whether it is signed.
- Whether what listens is kept apart from what holds Docker's control
  socket, which amounts to control of the host, and whether a proxy limits
  what that socket allows. The deployer started by hand has none: it must
  create services, which can mount the host's disk, so a filter by kind of
  request limits little.
- A service of the host outside Docker, such as a systemd unit, is ruled
  out: nothing is installed on a host that may be an external party's.
- CI must hold no credential that can change an environment.
- Each version is still started once, whether by a poll or a call.

### The deployer refusing a deploy the schema cannot serve

**The problem.** A removal from the schema waits one release, so a deploy
of the next version, or a rollback to the one before, is always safe. A
deploy that skips a version, or rolls back further, can leave the backend
reading a column a later version removed. `scripts/check-removals` finds
that, but only in a checkout with the tags and `sqlc`, which the host has
not. So the deployer refuses a deploy over a full release unless told
that the check was run by hand, and even then the check compares with the
highest full version alone: a jump over a release that stopped using a
column, to one that drops it, is unguarded.

**The idea.** The deployer refuses such a deploy by itself, naming what the
version would read that is gone. It might learn this from a record CI makes
at release of which earlier versions each version's schema still serves.

Rejected as much larger: the
deployer compiling the running version's queries before it migrates, which
needs `sqlc` and both versions' files in its image, and the poller
deploying each version in turn.

### Turning off dynamic DNS for a host

Caddy's dynamic DNS runs in every public environment and sets the site's
record to the address the host's outbound connections come from
(`docs/deployment-host.md`). A host with a fixed address, or one whose
outbound connections leave from an address other than the site's, would be
better served by a record set by hand and a simple setting in the
environment's values that leaves the block out.

### Real snapshots for the front end's tests

**The problem.** The front end's tests build the game snapshots their fake
server sends by hand (`web/src/test/gameSnapshots.ts`). The generated types
keep their shape right, but nothing stops a test sending a state the real
server never produces.

**The idea.** The Go side writes real snapshots to files, from games played
through the engine, and the front end's tests read them, so that the tests
are checked against what the server really sends.

### An accessibility audit

The app keeps to a baseline (`docs/web-app.md`, "Accessibility"). A full
audit against accessibility standards, and testing with screen readers,
are not done.

### Encrypting the connection to Postgres

Today the backend and Postgres share one host's private container network,
and the connection between them is not encrypted. Anyone who can read that
network already has root on the host. If a backend ever runs on another
machine, the connection must use `sslmode=verify-full`. A managed database
supplies its certificates; a self-hosted one can use a single long-lived
self-signed certificate that the backend trusts directly.

### Renaming a game

A game's name cannot be changed after it is created.

### Handing a seat to someone else

A seat's player cannot pass it to another person.

### Showing how many people are watching

The count could be derived from the open streams, so nothing would need
storing.

### Paginating the lobby lists

Not until the lists are long enough to need it.

### Stats and leaderboards

The bids and plays tables keep the data they would need.

### Private games

Who may view a game would be decided: today every signed-in 
user may view every game.

### Test speed

`docs/test-speed.md` says where a run's time goes and how to measure it.
Each point is a decision to raise before any work.

- **The staging path,** which sets the merge time: whether
  `staging-browser` needs Go's setup, which costs a few seconds, and
  starting staging within the test step.
- **Coverage against time on the staging path.** Dropping the deploy test
  that reloads Caddy with a changed Caddyfile saves its time from the
  deploy job only; the browser job would then set the pace. Dropping the
  dead-connection browser test saves little, since the browser step is
  mostly waiting. Each removal loses a check that no other test makes.

Set aside, and not reopened without asking:

- **Fewer requests in the API's whole-game test** (reading the game after a
  move as the next seat): the mover would not read its own move back in
  three moves out of four, and that a player sees the result of its own
  move at once is what the test is for.
- **The race detector off** for the whole-game API test, which runs a real
  server and is where the detector has most to find.
- **More slots for parallel tests** (`-parallel 64`): runs exhausted the
  cap of 150 test databases.
- **One deploy shared by the two deploy tests:** would save about 5 s and
  turn two criteria into one test.
- **A cache of the Playwright browser:** 3 to 4 s at most, before the cost
  of restoring the cache.
- **Dropping the silent-bid fault test,** or folding it into the
  dead-connection one. A move's call has no time limit of its own, so a
  bid sent on a dead connection is freed only when Chromium fails the
  call; no other test shows that. The dead-connection test has no move
  in flight when the path dies.
- **Dropping the backend-replacement monitoring test:** it covers the one
  restart a deploy makes every time.
- **Shorter health-check intervals for monitoring**, to come up faster:
  more frequent checks in production for a test's sake.
- **A shorter monitor or health interval for the backends' rolling
  update**, to make the release test's deploys faster: production
  settings changed for a test's sake.
- **Skipping the release test's restoring deploy on CI** (about 20 s): the
  test would differ between CI and a local run, for a saving that moves
  `publish` only if `release-test` ends after `staging` on CI.
- **Running the read-only monitoring tests at once:** they share one
  monitoring stack that other tests stop and start, so the suite would
  need restructuring for perhaps 20 s, too much for infrastructure that
  is not critical.
- **`publish` waiting on `monitoring`:** monitoring is not critical, and
  a fault in it, such as Docker Hub failing to serve an image, would hold
  up a release.
- **Caching base images between CI runs.** The saving is small, and a
  cache keyed on the project's own files keeps an upstream security update
  out of its builds until those files change.
- **Building the Go binaries on the runner, outside Docker.** The images
  would no longer be built from their pinned Go image, two build paths
  would have to agree, and it changes how images are made, which needs an
  ADR.

### Front end points to raise

- In es-ES at the narrowest screens a seat's "Apuesta 2" and "Bazas 0" are
  cut off at the seat's edges.
- The strip's pixel sizes (`SPACING` in `web/src/table/layout.ts`) assume
  the default root font size of 16 px. Its button and note stretch to the
  strip, so their text fits up to a root size of about 20 px. Following a
  larger font exactly would mean passing the root font size to the layout.
- Where the header's trail has given way (a game room on a narrow screen),
  it is hidden only from the eye: its box wraps it out of sight, so Tab
  still reaches its "Lobby" link and a screen reader still finds the
  "Breadcrumb" navigation. CSS cannot tell when it has wrapped; a fix
  measures whether it fits. The brand's menu holds the same link.
- A short, wide window (700 × 340, like a phone held sideways) scrolls: at
  the smallest cards the cross table is 377 px high and the space for it
  about 280. Left, since phones are expected to be held upright, where the
  stacked table fits.
- The translations were written in sessions and have not been checked by
  a native speaker.
- To try: a slight rotation of each card of the cross.

### Proving the worktree scripts

`scripts/worktree` and `scripts/pr` have no automated tests; both are
checked by hand in a scratch clone with a bare repository as its origin and
a stand-in for `gh` on the path. Not yet exercised:

- `clean` removing a merged worktree that holds `testdata/rapid/` files.
- `clean --dry-run` listing the databases of a worktree whose pull request
  has merged.
- Against GitHub: deleting a branch GitHub left behind, and the conflict
  flow. To rehearse the conflict flow: open a throwaway pull request from a
  stream cut before another merged and changing the same line; confirm
  `scripts/worktree list` shows the conflict, merge `origin/main` in, then
  close it unmerged and confirm `clean` refuses it.
- Setup's copy of local agent settings.
- Whether the cloud proxy's route sets GitHub's own automatic merge, which
  `scripts/pr` reads to know a merge is set.

### The Claude Code setup

Each stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
| `gopls` in the cloud environment's setup script, so that the Go language server starts in cloud sessions | It is wanted there |
