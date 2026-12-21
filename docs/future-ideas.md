# Future ideas

Ideas worth building one day, none of them agreed or planned. Nothing else
links here on purpose: read this file only when choosing what to do next.
An idea that is taken up moves into a plan and leaves this file.

## Stronger AI players

Reckoner, the strong player, samples its card play but not its bid or its
choice of trump, and the medium and weak levels are not built.
`docs/future-ideas-ai.md` holds where the players stand, how a change is
judged, the recommended order of work and every idea, tried or not.

## "Your turn" notifications by Web Push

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

## Names for AI seats

**The problem.** The page derives an AI seat's name from its seat number,
from four names in its message files (Ada, Bruno, Clara, Dario), as a
placeholder. Nothing stores or sends a name.

**Directions.**

- Persistent named characters whose approach is not stated, so that players
  learn what a character is like by playing against it, as they would a
  person. The host would pick a character, not a description, and the name
  would be the personality's.
- Otherwise, a pool of names, avoiding names already at the table.

**Constraints.** No name may hand opponents information about how the
player bids or plays. A character name does not hide the personality from
the host, who chose it.

**What changes.** The page's naming function and its four messages go, and
the naming rule in `docs/game-room.md` is rewritten. A name chosen for each
seat, rather than derived, needs a field on the seat's row and on the API's
`AiPlayer`.

## A field to set the display name

`SetDisplayName` is built (`docs/api.md`), but no page offers it: a person
keeps the name the identity provider gave at sign-up. The settings page
would be its home.

## Offsite backups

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

## Monitoring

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
- Each of these is an optional container, so a fault in one never stops a
  deploy: production must run without them.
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

## The deploy's status on the admin page

**The problem.** Whether an automatic deploy ran, failed or waits behind a
hold is seen only on the host: the deployer's `status` command, the
poller's log and the kept container of the last automatic deploy
(`docs/deployment.md`, "Polling").

**The idea.** Show the lines `status` prints on the admin page.

**What it must allow for.**

- The backend holds no Docker socket, and must not: the status has to be
  handed to it, by the poller or by something else that reads it.
- The page cannot show a failure that takes the site down.
- A poller that is not running cannot report itself. A page or a message
  fed by the poller must take its silence for the fault, or read the state
  from outside it, as `status` does.

## A poll interval to suit how often versions come

**The problem.** The poller asks the registry for its list of versions
every 60 seconds, in every environment: over half a million looks a year.
Once development settles, a version may come a few times a year, and
almost every look finds nothing. Each look is small, but it is requests to
the registry and to Docker for nothing, on a host that may be an external
party's.

**The idea.** Look far less often: an interval of hours, or one stored with
the environment's other values (`docs/deployment.md`, "The files"), beside
`SITE_DEPLOYS` and `SITE_ACCEPTS`, so that each environment chooses.
`POLL_INTERVAL` already sets it; nothing gives it today.

**What it must allow for.**

- The interval is also the longest wait between tagging a version and its
  deploy starting. An hour is fine for a release planned in advance; an
  urgent fix would be deployed by hand, which needs no poll.
- Every stored value must be written: `deploy/scripts/values` refuses a file
  that lacks one, and `scripts/check-environments` refuses a fallback. Every
  environment's values are then stored again before its next deploy. A
  fixed longer interval in `deploy/stack.yaml` avoids that.

## An entry point for GitHub to call the deployer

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

## Real snapshots for the front end's tests

**The problem.** The front end's tests build the game snapshots their fake
server sends by hand (`web/src/test/gameSnapshots.ts`). The generated types
keep their shape right, but nothing stops a test sending a state the real
server never produces.

**The idea.** The Go side writes real snapshots to files, from games played
through the engine, and the front end's tests read them, so that the tests
are checked against what the server really sends.

## An accessibility audit

The app keeps to a baseline (`docs/web-app.md`, "Accessibility"). A full
audit against accessibility standards, and testing with screen readers,
are not done.

## Encrypting the connection to Postgres

Today the backend and Postgres share one host's private container network,
and the connection between them is not encrypted. Anyone who can read that
network already has root on the host. If a backend ever runs on another
machine, the connection must use `sslmode=verify-full`. A managed database
supplies its certificates; a self-hosted one can use a single long-lived
self-signed certificate that the backend trusts directly.

## Renaming a game

A game's name cannot be changed after it is created.

## Handing a seat to someone else

A seat's player cannot pass it to another person.

## Showing how many people are watching

The count could be derived from the open streams, so nothing would need
storing.

## Playing again with the same players

A finished game cannot start again with the same players.

## Paginating the lobby lists

Not until the lists are long enough to need it.

## Stats and leaderboards

The bids and plays tables keep the data they would need.

## Installing to a phone home screen

## Private games

Out of scope for the first version. Who may view a game would be decided
again then: today every signed-in user may view every game.

## Removing idle unstarted games automatically

A game not yet started is deleted when its last human leaves. Otherwise the
host or an admin deletes it by hand. Add automatic removal only if idle
games prove to be a problem.

## Testing beyond Chromium

Only Chromium has been used to test the front end, and no real mobile
network has been used.
