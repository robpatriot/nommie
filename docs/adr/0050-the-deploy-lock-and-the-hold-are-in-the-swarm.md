# 50. The deploy lock and the hold are in the swarm

Status: accepted, on 2026-12-17

## Context
One deploy at a time may change an environment. The lock was a file in
`/tmp` taken with `flock`, which a deploy in the deployer's container, or
from another machine, does not see. A later unit will deploy without a
person, and must not undo a version a person chose to run.

## Decision
- The lock is the swarm's config `nommie-<environment>_deploy-lock`,
  created by `deploy/deploy` itself after its arguments are checked and
  removed, by its id, when the deploy ends however it ends short of being
  killed outright. The swarm refuses a second config of a name, so
  creating it is the test and the taking at once. It records when it was
  taken and by what. It is the only lock, for local staging too:
  `scripts/staging down` and `reset`, `deploy/resume` and
  `deploy/values set` take it as well.
- A lock never expires. A person clears one left by a killed deploy with
  `deploy/lock clear <environment>`, or the deployer's `unlock`.
- Every deploy records who started it as the backend service's label
  `nommie.started-by`: `manual` unless `DEPLOY_STARTED_BY=automatic`. The
  label comes through a variable in `deploy/stack.yaml`, since a stack
  deploy overwrites labels set any other way, and defaults to `manual`, so
  a way of deploying that says nothing holds. `deploy/resume` sets it to
  `automatic`. A service's label is not part of its tasks, so changing it
  restarts nothing.

## Alternatives rejected
- **A file lock, beside the config.** Two locks for one question, and a
  container sees neither the other's file nor the host's.
- **A lock that expires after a time.** No age shows that a deploy is over:
  one that has stalled would be overrun.
- **The hold as a label set by `docker service update` alone.** The next
  stack deploy would remove it.

## Consequences
- A lock outlives a deploy killed outright, or a host that lost power, and
  a person must clear it; the refusal says how.
- `scripts/staging up` takes the lock only when its build is done, so a
  second `up` is refused later than before.
- Nothing acts on the hold yet: it is there for the deploys a later unit
  makes without a person.
