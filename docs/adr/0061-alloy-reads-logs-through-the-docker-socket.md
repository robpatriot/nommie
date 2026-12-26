# 61. Alloy reads logs through the Docker socket

Status: accepted, on 2026-12-19

## Context
Alloy must read the logs of every container of an environment, Swarm tasks
and the plain container of an automatic deploy alike, on a Linux host and
on Docker Desktop, where public staging runs. Docker holds those logs
itself, and offers them through its API and in its own folder on the host.

## Decision
- Alloy discovers containers and reads their logs through the host's Docker
  socket, mounted directly into its container, and runs as root, which the
  socket needs.
- The socket amounts to root on the host. That is accepted, as for the
  poller and the deployer; the mount carries a comment that says so.
- The socket is not mounted read-only: that flag does not limit what can be
  asked of the Docker API, so it would only mislead.

## Alternatives rejected
- **A bind mount of `/var/lib/docker/containers`.** On Docker Desktop the
  folder is empty, because a bind mount takes the path from WSL and not
  from Docker's VM, so public staging would get nothing. The mount takes in
  the mounts beneath it, which would expose every container's secrets and
  configs, and the path depends on how the host's Docker is set up.
- **A filtering proxy in front of the socket, for now.** It is described in
  `docs/open-work-monitoring.md`, with the trap of a filter that matches by
  prefix.

## Consequences
- Whoever controls Alloy controls the host. Alloy listens on loopback
  alone, publishes no port and shares a network with Loki alone.
- The socket shows every container on the host, so each environment's
  Alloy keeps its own environment's containers by their stack's name and
  drops the rest.
