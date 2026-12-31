# 74. Loki has no sign-in, and its networks are its guard

Status: accepted, on 2026-12-26; amended on 2026-12-26; amended on
2026-12-27; amended on 2026-12-31

## Context
Loki signs nobody in by itself: whatever reaches it may read every log, add
lines, delete them and stop it. Alloy must write to it, Grafana must read
from it, and the deployer's `monitoring <environment> logs` reads from
it for a person.
Prometheus signs nobody in either: whatever reaches it may read every metric
and, since it accepts Alloy's, write any. It must reach Loki and Grafana to
ask for theirs, and Grafana must read from it. Alloy holds the host's Docker
socket, which amounts to root on the host. All four are containers of a
Compose project, on bridge networks, which any container started by hand on
the host can join.

## Decision
- Loki and Prometheus are on two networks of monitoring's own, one shared
  with Alloy alone and one with Grafana alone. Both are `internal`, so
  Loki, Prometheus and Alloy have no way out of Docker. Grafana shares no
  network with Alloy.
- Alloy listens on its own loopback alone. It sends its metrics to
  Prometheus, which accepts them (`--web.enable-remote-write-receiver`),
  where Prometheus asks the others for theirs. Prometheus's admin and
  lifecycle APIs stay off.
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
- **Prometheus asking Alloy for its metrics, like the others.** Alloy would
  have to open a port to a network, and the same port serves its own pages.
- **Leaving Alloy's metrics out.** It alone counts the log lines that were
  dropped.
- **A network for each pair that must talk.** Three more, and all of them
  would still end at Prometheus.

## Consequences
- Grafana lets in whoever reaches it, and its proxy to Loki refuses to add
  or delete logs. Whoever takes over Grafana itself can do both, and stop
  Loki, which Docker starts again. That is accepted while Grafana is not
  served to the internet, and is to be decided again if it ever is.
- Whatever is on either network can write false metrics. Grafana's proxy to
  Prometheus refuses to. Whoever takes over Grafana itself can, and whoever
  takes over Prometheus can reach Loki: accepted on the same terms.
- A stopped Alloy sends nothing, so its series end, where another
  container's `up` turns to 0. An alert on Alloy must look for its absence.
- Whoever holds the host's Docker reaches Loki and Prometheus, as they reach
  everything.
- On a Linux host a program on the host can reach the address of either on
  its bridge directly. That is accepted for a host with one user, who controls
  all that runs on it.
- `logs` works only on the host that runs Loki's container, which is the
  only host an environment has.
