# 75. Monitoring runs under Compose, with Grafana on the host's loopback

Status: accepted, on 2026-12-26; amended on 2026-12-27

## Context
Grafana shows an environment's logs, public environments' included. It has
had flaws that work before signing in, so it must not be reachable from the
internet, whatever its sign-in. The host has one user, who reaches it by SSH
with a key. The site runs on Swarm, which publishes a port on every address
of the host and cannot publish one on loopback alone.

## Decision
- Loki, Alloy, Prometheus and Grafana are the containers of one Docker
  Compose project for each environment. The site stays on Swarm.
- Grafana's port is published on the host's `127.0.0.1` alone, one port for
  each environment. From another machine it is reached through an SSH tunnel.
- Grafana always runs with the other three.
- Grafana has no sign-in, on local staging too: whoever reaches it is an
  Editor. Its settings, its data sources and the dashboards that ship are
  files, so nobody is an Admin.
- It answers only to the name `localhost`, so that a page of another site
  cannot reach it under a name of its own that resolves to 127.0.0.1. Its
  health and metrics pages answer to any name: they hold its version and
  figures about itself, no logs.

## Alternatives rejected
- **Serving Grafana to the internet through Caddy,** whatever its sign-in,
  a client certificate included: for its flaws, and a certificate also
  allows no visit from a new machine.
- **Caddy admitting Grafana's callers by address.** It fails open: Docker
  Desktop shows every caller as its gateway, and in production it depends
  on callers' real addresses arriving.
- **A forwarder container beside a Swarm Grafana,** always running or only
  while in use. One more container, which monitoring's networks would have
  to admit.
- **Swarm publishing the port behind a firewall.** It fails open, and
  Docker's own rules go around common firewalls.
- **A tunnel to the container's private address.** The address changes at
  each restart, and Docker Desktop does not route to it.
- **Grafana alone under Compose.** Monitoring would run in two ways, and
  Grafana would depend on Swarm's overlay networks, which may not be ready
  when Docker starts it after a reboot.
- **Signing in with Google.** A client, a stored secret and an allowed email
  for each environment, for little behind SSH.
- **A password.** One more secret, for as little.
- **Read-only root filesystems.** Compose does not write a config into a
  read-only container, and the host's Docker cannot mount a file from the
  deployer's own container. Copying the files to a volume first is more
  script for little gain: for Alloy, which holds the Docker socket, almost
  none.

## Consequences
- Any program on the host, or on the machine that holds the tunnel, can use
  Grafana. Host users who are not trusted, or a second user, reopen the
  question of a sign-in.
- The host needs Docker 28 or later: an earlier one lets machines on the same
  network reach a port published on loopback.
- Compose starts a container again when it exits, but does not replace one
  that hangs, as Swarm does.
- Swarm's strengths, several hosts and updates without downtime, are not
  there for monitoring. One host has no use for them.
- Grafana keeps a way out to the internet, by the network its port is
  published from. That matters only once Grafana is taken over.
