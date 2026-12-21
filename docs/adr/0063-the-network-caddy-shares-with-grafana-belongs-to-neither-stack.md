# 63. The network Caddy shares with Grafana belongs to neither stack

Status: accepted, on 2026-12-19; amended on 2026-12-21

## Context
Grafana, in monitoring's stack, is reached through the site's Caddy, so
the two stacks must share a network. Each stack must still be started,
stopped and removed without the other: monitoring is optional, the site's
end-to-end runs take it down and reset it while monitoring may run, and
monitoring may start where no site was ever deployed. A network in use by
a container cannot be removed, so whichever stack owns the network cannot
be removed while the other is on it. Grafana is the piece of monitoring
that will face the internet.

## Decision
- The shared network is `nommie-<environment>-grafana`, an overlay network
  of the swarm, named as external by both stacks. `deploy/scripts/deploy` and
  `deploy/scripts/monitoring up` each make it when it is missing, and neither
  takes a failure to make it as a fault when it then exists.
- Only Caddy and Grafana join it, and on local staging the fake identity
  provider, which Grafana signs in through.
- Grafana reaches Loki on a network of monitoring's own,
  `nommie-<environment>-monitoring_loki`, which holds Grafana and Loki
  alone. Grafana shares no network with Alloy, which holds the host's
  Docker socket, nor with Postgres and the backends.
- `scripts/staging reset` removes the shared network unless monitoring's
  stack exists. On a public environment nothing removes it.

## Alternatives rejected
- **The site's stack owning the network.** `scripts/staging down` and
  `reset`, and so every end-to-end run, could not finish while monitoring
  was up, and monitoring could not start before the site.
- **Grafana on the site's default network.** The piece facing the internet
  would be one hop from Postgres.
- **Grafana on monitoring's default network.** It would be one hop from
  Alloy, and so from the Docker socket.

## Consequences
- A site deploy gains one step that exists for Grafana's sake. It makes a
  network and nothing more: a deploy still never starts, waits for or
  checks monitoring.
- The network outlives both stacks.
