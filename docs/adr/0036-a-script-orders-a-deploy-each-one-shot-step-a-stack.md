# 36. One place holds the order of a deploy, and each one-shot step is a stack of its own

Status: accepted, on 2026-12-13; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-24; amended on 2026-12-31

## Context
The site runs on Docker Swarm. A deploy has two one-shot steps besides the
update of the long-running services: the migration must finish before any
new backend starts, and the front end's new files must be published only
after the backends that serve their calls are in place. A step that fails
must stop the deploy and leave the running site as it was.

Swarm gives no ordering of its own. A stack file ignores `depends_on`. A
`docker stack deploy` sends every service's update at once and runs every
job in the stack again, even when nothing in it changed. A backend that
starts while Postgres is being replaced finds no database and exits, and
Swarm takes that for a failed update and rolls the backends back. Waiting with
`--detach=false` reports a job that succeeds and never returns when one
fails.

## Decision
- The order of a deploy lives in one package of the deployer's program,
  `internal/deployer/deploy`: update Postgres alone and wait for it, migrate,
  update the main stack and wait for it, publish, then ask the site through
  its front door for a page and one call of the API.
- Postgres is a service of the main stack in a file of its own,
  `deploy/postgres.yaml`. Deploying that file without `--prune` updates it
  and leaves the stack's other services as they are. Each update of the
  main stack deploys both files. The step comes after the check of the
  schema, so that a refused deploy has changed nothing.
- Each one-shot step is a replicated job in a stack of its own, which joins
  what it needs of the main stack's by fixed names: the migration its data
  network, the publish step its volume. Deploying that stack is how the step
  is run again.
- The deploy reads the run's number from the job, then polls that run's
  task until it completes or fails, within a limit. A failure prints the
  task's log and stops the deploy.
- It deploys images already built; it builds nothing.

## Alternatives rejected
- **The jobs inside the main stack.** The migration would run beside the
  backends' update, not before it, and the publish step before the
  backends it needs.
- **Postgres updated with the other services.** A deploy that changed both
  Postgres and the backends failed or not by chance.
- **A backend that waits for its database when it starts.** It would hide a
  wrong setting at every start, for the sake of a rare update.
- **Migrating when a backend starts.** Every backend would race to
  migrate, and a backend would need the rights to change the schema.
- **Waiting on a job with `--detach=false`.** It hangs for ever on a
  failure.

## Consequences
- A deploy is one command whatever the environment, and staging and
  production run the same steps in the same order.
- A deploy that changes Postgres's definition interrupts the site for some
  seconds, before anything else is updated.
- A failed migration leaves the backends untouched; every service of the
  main stack rolls back a failed update, restoring it as it was before the
  deploy (record 64).
- The jobs' stacks must be removed before the main stack: a migration still
  attached to its network stops that from being removed.
- Anything that deploys, the poller included, runs the deployer rather than
  `docker stack deploy` alone.
