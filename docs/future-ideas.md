# Future ideas

Ideas worth building one day, none of them agreed or planned. Nothing else
links here on purpose: read this file only when choosing what to do next.
An idea that is taken up moves into a plan and leaves this file.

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
- Otherwise, a pool of names, avoiding names already at the table. v2 drew
  at random from a pool of 16.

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

## Monitoring

Logs are the only observability: structured, one line per request,
carrying the trace id, and kept by the container runtime.

- **External monitoring.** An uptime check, and a receiver for the backup
  job's heartbeat. The job already calls a heartbeat address after each
  success when one is set. Until a receiver exists, a backup job that stops
  goes unnoticed, and that is the main risk to stored games. The uptime
  check would fetch the public version endpoint, since `/healthz` and
  `/readyz` are private behind Caddy.
- **Error reporting to a service** such as Sentry.
- **Metrics and dashboards,** part of learning how the system scales. The
  first load test is the natural point. In order, each working before the
  next: logs gathered by Alloy into Loki; Prometheus with its default
  scrapes and the Postgres exporter; tracing, carrying the trace id into
  spans. Keep about six months of each. The first alerts: the backend's
  response time, and open streams growing faster than signed-in users,
  which points to streams that are not being closed.
- Each of these is an optional container, so a fault in one never stops a
  deploy: production must run without them.
