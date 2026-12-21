# 60. Monitoring is a stack of its own, which no site deploy runs

Status: accepted, on 2026-12-19; amended on 2026-12-21

## Context
Logs are to be gathered into Loki by Alloy, and later metrics and
dashboards will join them. Production must be able to run without any of
it, and a fault in monitoring, such as a bad configuration or an image
that cannot be pulled, must never fail or delay a deploy of the site. A
Swarm stack cannot leave out a service it names.

## Decision
- Monitoring is a stack of its own for each environment,
  `nommie-<environment>-monitoring` (`deploy/monitoring.yaml`), with a
  network and volumes of its own.
- `deploy/scripts/monitoring <environment> up|down|logs` alone deploys, updates
  and removes it. The deployer's image runs the same command.
- `deploy/scripts/deploy`, the poller and `scripts/staging` never start it,
  wait for it or check it, and it takes no deploy lock.

## Alternatives rejected
- **Loki and Alloy as services of the main stack, as the poller is.** A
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
