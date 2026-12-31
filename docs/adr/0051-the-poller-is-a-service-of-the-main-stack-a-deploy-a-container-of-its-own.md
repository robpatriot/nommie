# 51. The poller is a service of the main stack; a deploy is a container of its own

Status: accepted, on 2026-12-18; amended on 2026-12-21; amended on 2026-12-22; amended on
2026-12-28; amended on 2026-12-30; amended on 2026-12-31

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
  the deployed version's deployer image running the deployer's `poll`, with the
  host's Docker socket. Every deploy, by a person or automatic, replaces it
  with the backends.
- It is switched by its replicas: `POLLER_REPLICAS`, which
  `deploy/scripts/deploy` sets to 1 when the environment's stored
  `SITE_DEPLOYS` is `poll` and to 0 otherwise, local staging included.
  `docker service ls` then shows `1/1` for a poller running, `0/0` for an
  environment that does not poll and `0/1` for a fault.
- A deploy runs in a plain container the poller creates and starts,
  `nommie-<environment>-automatic-deploy`, of the new version's deployer,
  with `up <environment>` and `DEPLOY_STARTED_BY=automatic`.
- Before that, and before it records the version, the poller runs
  `check <environment>` in a container of the same image, which says whether
  the environment has the stored values and secrets that version needs. Only
  the version itself knows. Nothing but `check` and `up` is asked of it: it is
  of another commit than the poller. The command, its exit codes and its lines
  on standard output are therefore an interface between versions.
- If something is missing the poller holds the environment (record 50). An
  answer of 2 comes from a version from before the check, which is deployed
  without one, so that an old commit tagged again as a rollback still
  deploys. Any other answer may be a passing fault: nothing starts, and the
  next look asks again.
- The poller does not ask which commit a version was built from. A higher name
  for the commit that runs, a second tag on it, is deployed like any other,
  once: no backend, Caddy or poller is replaced when the stored values are
  unchanged, the migration and the publish job run again, and the environment
  shows the new name.
- Just before it creates the deploy's container, the poller reads the hold and
  the lock again (record 52).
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
- **Reading the new version's `public.env.example` and applying the running
  version's rules.** Those do not know a new variable's.
- **Recording the version and letting its deploy fail.** A version is never
  started twice, so storing what it lacked would not help.
- **The commit in a label of the image, to pass over a second name for the
  commit that runs.** It would be kept only to save that deploy, and versions
  built before the label would need a rule of their own.
- **A default for a missing value.** Record 49 has none.

## Consequences
- A deploy of a version older than the poller removes its service, since
  that version's stack file has none and the deploy prunes. Polling starts
  again with the next deploy by hand of a version that has it.
- While a deploy the poller started runs, Swarm starts the new version's
  poller, which finds the deploy's container running, or the lock taken,
  and starts nothing.
- A version whose `check` is itself at fault is never deployed by the poller;
  a newer version follows.
- A deploy whose site is up but whose poller does not start fails, after
  the site is on the new version.
- The poller holds the host's Docker socket and runs as root, like the
  deployer; it listens on no port.
