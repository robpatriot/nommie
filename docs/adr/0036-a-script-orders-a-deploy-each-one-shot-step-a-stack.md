# 36. A script holds the order of a deploy, and each one-shot step is a stack of its own

Status: accepted, on 2026-12-13; amended on 2026-12-20; amended on 2026-12-21

## Context
The site runs on Docker Swarm. A deploy has two one-shot steps besides the
update of the long-running services: the migration must finish before any
new backend starts, and the front end's new files must be published only
after the backends that serve their calls are in place. A step that fails
must stop the deploy and leave the running site as it was.

Swarm gives no ordering of its own. A stack file ignores `depends_on`. A
`docker stack deploy` sends every service's update at once and runs every
job in the stack again, even when nothing in it changed. Waiting with
`--detach=false` reports a job that succeeds and never returns when one
fails.

## Decision
- The order of a deploy lives in one script, `deploy/scripts/deploy`: migrate,
  update the main stack and wait for it, publish, then ask the site through
  its front door for a page and one call of the API.
- Each one-shot step is a replicated job in a stack of its own, which joins
  the main stack's network and volume by fixed names. Deploying that stack
  is how the step is run again.
- The script reads the run's number from the job, then polls that run's
  task until it completes or fails, within a limit. A failure prints the
  task's log and stops the deploy.
- The script deploys images already built; it builds nothing.

## Alternatives rejected
- **The jobs inside the main stack.** The migration would run beside the
  backends' update, not before it, and the publish step before the
  backends it needs.
- **Migrating when a backend starts.** Every backend would race to
  migrate, and a backend would need the rights to change the schema.
- **Waiting on a job with `--detach=false`.** It hangs for ever on a
  failure.

## Consequences
- A deploy is one command whatever the environment, and staging and
  production run the same steps in the same order.
- A failed migration leaves the backends untouched; every service of the
  main stack rolls back a failed update, restoring it as it was before the
  deploy (record 64).
- The jobs' stacks must be removed before the main stack: one still
  attached to the network stops it from being removed.
- Anything that deploys, a later automatic deployer included, runs this
  script rather than `docker stack deploy` alone.
