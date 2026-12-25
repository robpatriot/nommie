# 50. The deploy lock and the hold are in the swarm

Status: accepted, on 2026-12-17; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-23

## Context
One deploy at a time may change an environment. The lock was a file in
`/tmp` taken with `flock`, which a deploy in the deployer's container, or
from another machine, does not see. A later unit will deploy without a
person, and must not undo a version a person chose to run.

## Decision
- The lock is the swarm's config `nommie-<environment>_deploy-lock`,
  created by `deploy/scripts/deploy` itself after its arguments are checked and
  removed, by its id, when the deploy ends however it ends short of being
  killed outright. The swarm refuses a second config of a name, so
  creating it is the test and the taking at once. It records when it was
  taken and by what. It is the only deploy lock, for local staging too:
  `scripts/staging down` and `reset`, `deploy/scripts/resume` and
  `deploy/scripts/values set` take it as well.
- Local staging also has a run lock, which answers another question: which
  one user, an end-to-end run or a `scripts/staging` command, has the
  staging, across the many deploys a run makes. It is a `flock` on one file
  for the machine, `~/.local/state/nommie/local-staging-run.lock`
  (`scripts/staging-run-lock`), taken without waiting by `scripts/test e2e`
  before its reset until it ends, and by `scripts/staging up`, `down` and
  `reset` for the whole command; the run's own `scripts/staging` is told by
  `STAGING_RUN_LOCK_HELD=1` that it holds it already. The deploy lock cannot
  serve: the end-to-end tests take it and check its behaviour. Only scripts
  on the host ask, and the lock must be gone when its holder is, however it
  ends.
- A lock never expires. A person clears one left by a killed deploy with
  `deploy/scripts/lock clear <environment>`, or the deployer's `unlock`.
- Every deploy records who started it as the backend service's label
  `nommie.started-by`: `manual` unless `DEPLOY_STARTED_BY=automatic`. The
  label comes through a variable in `deploy/stack.yaml`, since a stack
  deploy overwrites labels set any other way, and defaults to `manual`, so
  a way of deploying that says nothing holds. `deploy/scripts/resume` sets it
  to `automatic`. A service's label is not part of its tasks, so changing it
  restarts nothing.
- A deploy by a person whose update of the main stack fails holds the
  environment too: a rollback restores the whole previous definition, the
  label of the deploy before included. When a person's deploy fails, a
  person is at hand and in charge, and the poller must not act on its own
  straight after, for instance by deploying the release the person was
  moving away from. The deploy sets the label to `manual` again only when
  the backend service has settled, rolled back or not updated at all:
  setting a label is an update of the service to Swarm, which would resume
  a paused update or rollback, turn a rollback under way into an update,
  and make the spec of an update under way the one a later rollback
  restores. A paused backend still has this deploy's spec, whose label is
  `manual`. One whose update or rollback has not ended, or whose rollback
  stopped paused, is left alone, and the deploy says that the environment
  may not be held: an update that fails later is rolled back to the label
  before. An automatic deploy that fails leaves the
  label as Swarm left it: its rollback restores `automatic`, and the poller
  has recorded the version and does not try it again.

## Alternatives rejected
- **A file for the deploy lock, beside the config.** Two locks for one
  question, and a container sees neither the other's file nor the host's.
- **A second swarm config for the run lock.** Like the deploy lock, it would
  outlive a run killed outright and need clearing by hand.
- **The run lock in `deploy/scripts/deploy` too.** The same script runs in
  the deployer's container, which does not see the host's file: it would
  guard on the host and silently not in a container.
- **A lock that expires after a time.** No age shows that a deploy is over:
  one that has stalled would be overrun.
- **The hold as a label set by `docker service update` alone.** The next
  stack deploy would remove it.
- **Leaving the label as a rollback restores it.** A person's failed deploy
  would hand the environment back to the poller.
- **Setting the label after every failure.** On a backend not settled, it
  would disturb Swarm's update or rollback, as above.

## Consequences
- A lock outlives a deploy killed outright, or a host that lost power, and
  a person must clear it; the refusal says how.
- `scripts/staging up` takes the deploy lock only when its build is done;
  the run lock refuses a second `up` at its start.
- A deploy made with `deploy/scripts/deploy local` or the deployer during an
  end-to-end run is stopped only by the deploy lock, between the run's own
  deploys.
- The poller deploys nothing while the environment is held.
- A person's deploy whose backend rollback did not end may leave the
  environment unheld; the deploy says so, and `deploy/scripts/status` shows it.
