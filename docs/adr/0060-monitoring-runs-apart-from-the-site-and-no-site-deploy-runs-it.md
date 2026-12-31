# 60. Monitoring runs apart from the site, and no site deploy runs it

Status: accepted, on 2026-12-19; amended on 2026-12-21; amended on
2026-12-26; amended on 2026-12-27; amended on
2026-12-31

## Context
Alloy gathers logs into Loki, Prometheus collects metrics, and Grafana shows
both. Production must be able to run without any of
it, and a fault in monitoring, such as a bad configuration or an image
that cannot be pulled, must never fail or delay a deploy of the site. A
Swarm stack cannot leave out a service it names.

## Decision
- Monitoring is a Docker Compose project of its own for each environment,
  `nommie-<environment>-monitoring` (`deploy/monitoring.yaml`), with
  networks and volumes of its own. It shares none with the site.
- The deployer's `monitoring <environment> up|down|logs` alone starts, updates
  and removes it. `scripts/lint` keeps the package it is in and those of a
  deploy from importing each other.
- A deploy of the site, the poller and `scripts/staging` never start it,
  wait for it or check it, and it takes no deploy lock.

## Alternatives rejected
- **Monitoring's services in the main stack, as the poller is.** A
  stack cannot leave a service out, so every site deploy would wait on
  them or step around them, and a bad monitoring configuration would
  arrive with a site release.

## Consequences
- Monitoring can be started or stopped while a deploy runs, and the site
  runs the same with it or without it.
- Monitoring is updated only when `up` runs again: a change merged to
  `main` changes nothing that runs until then.
- Its tests are a part of the end-to-end tests of their own, and its CI
  job is no required check.
