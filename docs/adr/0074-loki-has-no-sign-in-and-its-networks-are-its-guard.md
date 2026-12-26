# 74. Loki has no sign-in, and its networks are its guard

Status: accepted, on 2026-12-26; amended on 2026-12-26

## Context
Loki signs nobody in by itself: whatever reaches it may read every log, add
lines, delete them and stop it. Alloy must write to it, Grafana must read
from it, and `deploy/scripts/monitoring logs` reads from it for a person.
They are containers of a Compose project, on bridge networks, which any
container started by hand on the host can join.

## Decision
- Loki is on two networks of monitoring's own, one shared with Alloy alone
  and one with Grafana alone. Both are `internal`, so Loki and Alloy have no
  way out of Docker. Grafana shares no network with Alloy, which holds the
  Docker socket.
- `logs` runs logcli in the network namespace of Loki's container.
- `scripts/check-environments` fails on any other network, and on one of
  these that is not internal.

## Alternatives rejected
- **A proxy between Grafana and Loki that lets reads alone through.** One
  more container to run and update, for a small risk.
- **Turning Loki's deletion API off (`deletion_mode: disabled`).** Loki then
  refuses its own check for deletions as it runs queries, and logs an error
  and a warning each time. Dropping those lines in Alloy would hide a
  conflict of settings.

## Consequences
- Grafana lets in whoever reaches it, and its proxy to Loki refuses to add
  or delete logs. Whoever takes over Grafana itself can do both, and stop
  Loki, which Docker starts again. That is accepted while Grafana is not
  served to the internet, and is to be decided again if it ever is.
- Whoever holds the host's Docker reaches Loki, as they reach everything.
- On a Linux host a program on the host can reach Loki's address on its
  bridge directly. That is accepted for a host with one user, who controls
  all that runs on it.
- `logs` works only on the host that runs Loki's container, which is the
  only host an environment has.
