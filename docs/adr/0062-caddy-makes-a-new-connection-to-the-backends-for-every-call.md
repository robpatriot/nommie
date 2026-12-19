# 62. Caddy makes a new connection to the backends for every call

Status: accepted, on 2026-12-19

## Context
Caddy passes `/api` to the backends by the service's name, one virtual
address. Swarm chooses a backend when a connection is made: only one whose
health check has passed, and it takes a backend off the address before
signalling it to stop. During a deploy, old and new backends serve side by
side and the old ones stop one at a time.

By default Caddy keeps its connections to a backend open and reuses them. A
kept connection bypasses Swarm's choice. When an old backend closes its idle
connections as it stops, a call Caddy writes onto one at that instant is
lost, and Caddy answers 502: the HTTP client Caddy is built on resends by
itself only calls that are safe to repeat, and every call of the API is a
POST. The instant is too short to catch by sampling, so no test could show
the fault absent while connections are kept.

## Decision
- Caddy keeps no connection to the backends (`keepalive off` in the
  `reverse_proxy` of `deploy/Caddyfile`). Every call makes a new connection,
  and Swarm chooses a backend for each.
- The proxy stays unbuffered, so that a server stream's messages pass at
  once.
- The staging check shows the rule: signed-out calls made one after another
  reach both running backends, which they do only when Swarm chooses for
  every call.

## Alternatives rejected
- **Caddy retrying a failed call.** A call that is not safe to repeat, such
  as creating a game, could be applied twice.
- **Keeping connections and only watching for the fault.** It is too rare to
  catch by sampling, so it could never be shown absent.

## Consequences
- A call cannot reach a backend that is stopping, and calls made in turn
  spread over the backends.
- Each call pays for one new connection, on the host's own network. Streams
  are unaffected: each already has a connection of its own.
- A deploy replaces Caddy only when its image or its Caddyfile changed, so
  the first deploy of this rule to an environment restarts Caddy once and
  drops every connection for a few seconds.
