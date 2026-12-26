# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

## The AI players

`docs/open-work-ai.md` holds where the players stand, how a change is
judged, the recommended order of work and every idea, tried or not, with
what the simulator would add for them.

## Monitoring

`docs/open-work-monitoring.md` holds where monitoring stands, the work
agreed for it and every idea, Grafana and Loki included.

## Agreed

Nothing is waiting.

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
  out: a deploy needs nothing installed on the host but Docker.
- CI must hold no credential that can change an environment.
- Each version is still started once, whether by a poll or a call.

### An accessibility audit

The app keeps to a baseline (`docs/web-app.md`, "Accessibility"). A full
audit against accessibility standards, and testing with screen readers,
are not done.

### Showing how many people are watching

The count could be derived from the open streams, so nothing would need
storing.

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stats and leaderboards

The bids and plays tables keep the data they would need.

### Private games

Who may view a game would be decided: today every signed-in 
user may view every game.

### Test speed

`docs/test-speed.md` says how to measure. Each point is a decision to raise
before any work, against fresh figures.

- **Compile the images' Go programs outside Docker, on the CI runner from
  its Go cache,** and copy them into the images. This comes first: both
  staging jobs wait for `staging-build`, where each run pulls the Go image
  and compiles from an empty cache. To settle in the design:
  - ADR 46 says that the images do not use the runner's cache, so it is
    amended;
  - the compiler is then chosen by the version in `go.mod`, not pinned by
    digest, which touches ADR 69 and `scripts/check-images`;
  - whether `scripts/build-images` compiles the same way everywhere, which
    keeps one way to build but needs Go on any machine that builds images;
  - whether `release-publishing` and `monitoring`, which build images and
    restore no Go cache, should restore one;
  - whether the repository's cache space holds the added packages.
- **The deploy tests in `staging-deploy`,** if fresh figures show that a
  merge waits on that job. Some run real deploys, which mostly wait for
  Swarm: look for deploys that repeat before dropping a check. Dropping the
  test that reloads Caddy with a changed Caddyfile would lose a check that
  no other test makes.
- **The dead-connection browser test** in `staging-browser`. Dropping it
  saves little, since the browser step is mostly waiting, and loses a check
  that no other test makes.
- **The deploy scripts' tests** in `backend-unit`, if fresh figures show that
  a merge waits on that job. Pinned to four cores they keep nearly all of
  them busy, so only less work shortens them, not more tests at once. Most
  of the work is starting processes; about half of a deploy's test is the
  stand-in for Docker. Two ways to shorten them: fewer cases that run a
  whole script, or splitting the package over two CI jobs, which adds a
  runner and makes no test faster.
- **What finding the versions a schema serves adds to a build**
  (`scripts/schema-record`, in `staging-build` and every local build). The
  walk stops early at an edited first migration; from the freeze of the
  first migration on, every build compiles each version's queries. CI has
  fewer cores and fetches each version's files as well: measure it there
  after the freeze, and compile versions at once if it sets the pace.

Set aside, and not reopened without asking:

- **Fewer requests in the API's whole-game test** (reading the game after a
  move as the next seat): the mover would not read its own move back in
  three moves out of four, and that a player sees the result of its own
  move at once is what the test is for.
- **The race detector off** for the whole-game API test, which runs a real
  server and is where the detector has most to find.
- **The stand-in for Docker as a compiled program:** starting even a Go
  program that does almost nothing costs nearly as much as a call of the
  bash one, for a rewrite of the whole stand-in.
- **More slots for parallel tests** (`-parallel 64`): runs exhausted the
  cap of 150 test databases.
- **One deploy shared by the two deploy tests:** would save little and
  turn two criteria into one test.
- **A cache of the Playwright browser:** it would save little, before the
  cost of restoring the cache.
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
- **Skipping the release test's restoring deploy on CI:** the
  test would differ between CI and a local run, for a saving that moves
  `publish` only if `release-test` ends after `staging` on CI.
- **Running the read-only monitoring tests at once:** they share one
  monitoring stack that other tests stop and start, so the suite would
  need restructuring for a small saving, too much for infrastructure
  that is not critical.
- **`publish` waiting on `monitoring`:** monitoring is not critical, and
  a fault in it, such as Docker Hub failing to serve an image, would hold
  up a release.
- **Caching base images between CI runs.** The saving is small, and a
  cache keyed on the project's own files keeps an upstream security update
  out of its builds until those files change.

### The Claude Code setup

Each stage is built when its trigger occurs, not before.

| Stage | Build it when |
|---|---|
| Permissions: commands allowed without asking, and commands forbidden | Approval prompts become a nuisance, or a week of real use has shown which commands recur |
| A Stop hook that runs the fast tests when a turn ends. Run it only when relevant files changed, scope it by area, and stop its loop with the flag Claude Code passes when a stop hook is already continuing. Not built because a turn can end with a task half done, when failing tests are expected; the reviewer and CI catch failures | Work is seen presented with failing tests |
| Cost tuning, MCP connections, skills, further subagents | A specific problem appears |
| `gopls` in the cloud environment's setup script, so that the Go language server starts in cloud sessions | It is wanted there |
