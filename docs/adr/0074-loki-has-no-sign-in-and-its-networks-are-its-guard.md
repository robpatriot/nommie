# 74. Loki has no sign-in, and its networks are its guard

Status: accepted, on 2026-12-26

## Context
Loki signs nobody in by itself: whatever reaches it may read every log, add
lines, delete them and stop it. Alloy must write to it, Grafana must read
from it, and `deploy/scripts/monitoring logs` reads from it for a person.
Any container started on the host can join a network that is attachable.

## Decision
- Loki is on two networks of monitoring's own, one shared with Alloy alone
  and one with Grafana alone. Neither is attachable, and both are
  `internal`, so Loki and Alloy have no way out of Docker.
- `logs` runs logcli in the network namespace of Loki's container.
- `scripts/check-environments` fails on any other network, and on one of
  these that is attachable or not internal.

## Alternatives rejected
- **A proxy between Grafana and Loki that lets reads alone through.** One
  more container to run and update, for a small risk.
- **Turning Loki's deletion API off (`deletion_mode: disabled`).** Loki then
  refuses its own check for deletions as it runs queries, and logs an error
  and a warning each time. Dropping those lines in Alloy would hide a
  conflict of settings.
- **An attachable network for `logs`.** Any container on the host could then
  ask anything of Loki.

## Consequences
- Whoever takes over Grafana can read, add and delete logs, and stop Loki,
  which Swarm starts again. That is accepted while Grafana is not served to
  the internet, and is to be decided again if it ever is.
- Whoever holds the host's Docker reaches Loki, as they reach everything.
- `logs` works only on the host that runs Loki's container, which is the
  only host an environment has.
- Docker does not change an existing network: a change to either takes
  monitoring down first.
