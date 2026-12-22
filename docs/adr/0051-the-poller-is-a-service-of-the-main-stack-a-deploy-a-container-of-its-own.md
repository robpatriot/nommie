# 51. The poller is a service of the main stack; a deploy is a container of its own

Status: accepted, on 2026-12-18; amended on 2026-12-21; amended on 2026-12-22

## Context
An environment that deploys itself needs something that stays up, looks at
the registry on a schedule and, for a new version, runs that version's
deployer. It must come back after the host restarts, and must not need an
upgrade procedure of its own. A deploy replaces the services of the main
stack, the poller's among them if it is one, and must go on to its end
whatever happens to whatever started it. A deploy by a person wants its
output, its exit code and Ctrl-C, and `values set` reads standard input.

## Decision
- The poller is the service `poller` of the main stack, `deploy/stack.yaml`:
  the deployed version's deployer image running `deploy/scripts/poll`, with the
  host's Docker socket. Every deploy, by a person or automatic, replaces it
  with the backends.
- It is switched by its replicas: `POLLER_REPLICAS`, which
  `deploy/scripts/deploy` sets to 1 when the environment's stored
  `SITE_DEPLOYS` is `poll` and to 0 otherwise, local staging included.
  `docker service ls` then shows `1/1` for a poller running, `0/0` for an
  environment that does not poll and `0/1` for a fault.
- A deploy runs in a plain container the poller creates and starts,
  `nommie-<environment>-automatic-deploy`, of the new version's deployer,
  with `up <environment>` and `DEPLOY_STARTED_BY=automatic`. Nothing
  else is asked of it: it is of another commit than the poller.
- The deploy's wait for the main stack passes over the poller, and a last
  step after the check of the site waits up to 60 seconds for it: the
  deployer is optional, and a poller that does not start must not keep the
  front end from being published.

## Alternatives rejected
- **A stack of its own for the poller, deployed as a deploy's last step.**
  A fourth stack for each environment, and two of them with something
  running.
- **A poller a person starts once and no deploy replaces.** It would need
  an upgrade of its own, as a deployer started once would.
- **The poller's file added to the stack only when polling is on.** A
  second mechanism beside the replicas, and "off" would not show in the
  list of services.
- **The deploy run inside the poller.** Swarm stops the old poller part-way
  through the deploy it started.
- **The deployer as a Swarm job.** It cannot be in a stack it deploys, since
  deploying a stack runs its jobs again; Swarm must never restart or update
  a deploy; a service cannot read standard input; and by hand a job is
  slower to start and harder to watch and stop.

## Consequences
- A deploy of a version older than the poller removes its service, since
  that version's stack file has none and the deploy prunes. Polling starts
  again with the next deploy by hand of a version that has it.
- While a deploy the poller started runs, Swarm starts the new version's
  poller, which finds the deploy's container running, or the lock taken,
  and starts nothing.
- A deploy whose site is up but whose poller does not start fails, after
  the site is on the new version.
- The poller holds the host's Docker socket and runs as root, like the
  deployer; it listens on no port.
