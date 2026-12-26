# 72. Each service shares a network only with those it works with

Status: accepted, on 2026-12-24; amended on 2026-12-25; amended on 2026-12-26

## Context
The site's services need few of each other: Caddy calls the backends, the
backends and the migration use Postgres, and the poller and the publish step
use none of them. The backends count callers by address and take it from a
header that Caddy writes, so they must know whom to believe. Swarm chooses
each network's address range when the network is made, and two environments
may share one host. A connection made to a service's name reaches the
service from an address of the network's own, not from the caller's
container. A deploy tells whether a site is up by the network
`<stack>_default`.

Grafana, in monitoring's stack, is reached through the site's Caddy, yet
either stack must start, stop and be removed without the other, and a
network in use cannot be removed. Grafana will face the internet.

## Decision
- The main stack has three networks. `<stack>_default`, the data network,
  holds Postgres, the backends and the migration; `<stack>_edge`, Caddy and
  the backends, and on local staging the fake provider; `<stack>_poller`, the
  poller. The publish step is on a network of its own stack, marked
  `internal`. Every service names its networks, and
  `scripts/check-environments` holds the list.
- The data network is `internal` too, so Postgres and the migration, which
  are on no other, have no way out of Docker. The backends, which call the
  identity provider, go out by the edge network.
- The data network has the name `<stack>_default`, which does not say what it
  is for.
- The backends' `TRUSTED_PROXIES` is the edge network's range.
  `deploy/scripts/deploy` makes that network when it is missing, reads its
  range at every deploy and gives it to the stack, which names the network as
  external. The network carries the stack's label, so `docker stack rm`
  removes it.
- The network Caddy shares with Grafana, `nommie-<environment>-grafana`,
  belongs to neither stack: both name it as external, and whichever starts
  first makes it. Only those two join it, and on local staging the fake
  provider, which Grafana signs in through. Grafana reaches Loki on a network
  of theirs alone.
- No network of the site is attachable. A job of another stack joins one
  without it.

## Alternatives rejected
- **A name of its own for the data network.** A deploy of a version that
  knows only `<stack>_default` would take a running site for one that is
  down and start it again with no backend.
- **A fixed range for the edge network.** Two environments on one host
  cannot both have it, and it could collide with the host's own networks. A
  stored value for each environment would be one more to get right.
- **Trusting Caddy's address alone.** Connections do not arrive from it.
- **The backends working the range out from their own interfaces.** They
  would have to guess which one is Caddy's.
- **The stack making the edge network.** Its range is known only afterwards,
  so a first deploy would replace the backends twice.
- **The site's stack owning the network shared with Grafana.** The site
  could not be taken down while monitoring was up, and monitoring could not
  start before the site.
- **Grafana on the site's data network, or on monitoring's default one.** It
  would be one hop from Postgres, or from Alloy and the Docker socket.
- **No network for the publish step.** Swarm refuses a service without one.

## Consequences
- A new service must be given its networks, and `scripts/check-environments`
  its line, before it passes.
- A network made again outside a deploy may have another range. The backends
  then count every caller as one, and log an error that names the setting,
  until the next deploy.
- Docker does not change whether an existing network is attachable or
  internal: that takes a take-down.
- Anything given to Postgres or the migration that must call out of Docker
  needs a second network.
- Each environment uses four address ranges of Swarm's pool, and Grafana's.
