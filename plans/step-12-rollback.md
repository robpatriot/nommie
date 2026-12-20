# Step 12: a failed update rolls back by itself

## Goal

When Swarm fails to update a service of the main stack during a deploy,
it restores the service's previous definition by itself, instead of
pausing. Today a paused update leaves the old tasks serving, but the
service names the broken image: any task that crashes or restarts
afterwards comes back on the broken version. On an environment with one
backend, one crash then takes the site down. Caddy is worse off: it is
stopped before its replacement starts, so a failed Caddy update leaves the
site down until the next deploy.

The deploy script waits for the rollback to finish, fails naming what was
rolled back, and keeps the hold of a deploy started by a person.

## Acceptance criteria

1. In the main stack rendered for local staging (`stack.yaml` with
   `stack.local.yaml`) and for a public environment (`stack.yaml` with
   `stack.public.yaml`), every service has
   `deploy.update_config.failure_action: rollback`. Today those services are
   `postgres`, `backend`, `caddy`, `poller` and, on local staging alone,
   `fakeidp`.
2. In both rendered main stacks, the `backend` service has
   `deploy.rollback_config` with `parallelism: 1` and `order: start-first`,
   so that a rollback starts a backend before it stops one.
3. `scripts/check-environments` fails, naming the service, when a service of
   either rendered main stack lacks `failure_action: rollback`, and naming
   `backend` when its rollback order is not `start-first`. With the stack
   files as committed it passes.
4. When Swarm rolls back the update of any service of the main stack but
   the poller during a deploy, `deploy/deploy`:
   - does not end while any of those services is still rolling back, for
     up to 120 seconds after it first sees a rollback;
   - then exits non-zero, its output naming each service rolled back and
     containing the words `rolled back`. If the 120 seconds run out with a
     service still rolling back, the output names that service as still
     rolling back, as a timeout;
   - runs no later step: in the ordinary order the publish job does not run
     again, and the site check does not run;
   - releases the lock.
5. When an update or a rollback stops paused (Swarm's `paused` or
   `rollback_paused`), the deploy fails at once naming the service and the
   state, as it does today for `paused`.
6. A deploy started by a person (`DEPLOY_STARTED_BY` unset or `manual`)
   whose update of the main stack fails in any way (a rollback, finished
   or not, a pause, or the wait's timeout) ends with the backend service's
   label `nommie.started-by` set to `manual`, even where a rollback
   restored `automatic`. Its output says that the environment is held and that
   `deploy/resume <environment>` lifts the hold. Setting the label replaces
   no task.
7. An automatic deploy (`DEPLOY_STARTED_BY=automatic`) whose update fails
   leaves the label as Swarm left it: the script does not set it.
8. A deploy in the rollback order (target older than the running backends,
   so the publish job runs before the main stack) in which the `backend`
   service was rolled back, or was still rolling back when the wait ended,
   says in its output that the front end of the target tag is
   published while the backends run the image they ran before, named.
9. The poller stays outside the wait of criterion 4, as today, since it is
   optional and is waited for after the site check. That later wait (step
   7, where the environment polls) also fails, naming the poller and the
   state, when the poller's update was rolled back or stopped paused,
   instead of passing because the restored poller runs. Its message says
   that the site runs the new version, as the existing failure of that
   step does.
10. On local staging, a deploy with a Caddyfile that Caddy refuses
   (`TestDeployWithBrokenCaddyfileFails` in
   `internal/stagingcheck/deploy_test.go`, adapted):
   - exits non-zero in under 60 seconds;
   - its output names `nommie-local_caddy` and contains `rolled back`;
   - afterwards, with no further deploy, Caddy runs `1/1` on the
     definition it had before the deploy, and the site's page answers
     through Caddy;
   - the publish job did not run again, the backends' task ids are
     unchanged, and the lock is gone.

## Decisions

1. **Every service of the main stack rolls back a failed update** (ADR,
   new record). Swarm's `failure_action: rollback` on each service's
   `update_config`. Reason: a paused update was found on local staging to
   leave the service naming the new image while the old tasks serve; a
   backend killed in that state came back on the broken image and kept
   failing. With rollback set, Swarm restored the previous definition by
   itself in about eight seconds, both old backends serving throughout.
   Caddy publishes its ports in host mode, so its update must stop the old
   task before it starts the new one; a failed Caddy update with pause
   leaves no Caddy at all. Rejected: pause, as now (the trap above, and a
   person needed for every failure); rollback for the backends alone (one
   exception to explain, and Caddy is the service that gains the most).
   The backends' rollback uses `order: start-first`, like their update;
   the other services keep Swarm's default order, stop-first, which Caddy
   needs for its ports. A rollback that itself fails pauses (Swarm's
   default), and the deploy reports it.
2. **A failed deploy by a person still holds the environment** (ADR,
   amends record 50). A rollback restores the whole previous definition,
   labels included, so it would restore the label `nommie.started-by` of
   the deploy before. After a rollback, a deploy by a person sets the label
   to `manual` again, as `deploy/resume` sets it to `automatic`: a label
   change replaces no task. The script sets it after any failure of the
   main stack's update, not only a finished rollback: one rule, and
   harmless where the label is `manual` already. Reason: when a person's deploy fails, a person
   is at hand and in charge; the poller must not act on its own straight
   after, for instance by deploying the release the person was moving away
   from. A paused update kept the label `manual`, so this keeps today's
   behaviour. An automatic deploy needs nothing: its rollback restores
   `automatic`, and the poller has recorded the version and does not try
   it again. Rejected: leaving the label as the rollback restores it.
3. **The deploy waits for a rollback to finish before it fails**, holding
   the lock meanwhile. Reason: failing at the first sight of a rollback
   frees the lock while Swarm is still restoring the service, and a second
   deploy could start on a half-restored service. The wait costs about ten
   seconds. Rejected: failing at once, as the script does for a pause.
4. **A failed rollback-order deploy may leave the older front end
   published** in front of the newer backends, and says so. A newer backend
   serves an older page unless it raised its compatibility number since
   that page, in which case the page asks to reload and gets itself again
   until the next deploy. Reason: that needs a rollback deploy to fail and
   a compatibility change between the two versions; the failure is loud,
   and a deploy by a person holds. Rejected: publishing the newer front end
   again after the failure, which needs that commit's images on the host
   and a second publish path in the script.
5. **No new end-to-end test.** The rollback is Swarm's behaviour, set by
   one setting per service; the script's own part is small. So: the
   setting is checked on the rendered stacks by `scripts/check-environments`
   (run by `scripts/lint`); the script's behaviour (criteria 4 to 9) is
   tested with the fake Docker in `internal/deployscripts`; and the
   existing broken-Caddyfile test, adapted, shows one real rollback on
   Swarm. It drops its repairing deploy, since Caddy repairs itself, so the
   `staging` job gets shorter. Rejected: an end-to-end test of a backend
   that fails to start (about 20 seconds more in `staging` on every pull
   request, for a rare case whose mechanism the Caddy test already shows).

## Affected

### Binding

- `deploy/stack.yaml`: `deploy.update_config.failure_action: rollback` on
  `postgres`, `backend`, `caddy` and `poller`; on `backend`, also
  `deploy.rollback_config` with `parallelism: 1` and `order: start-first`.
  The backend's existing `update_config` (`parallelism: 1`,
  `order: start-first`, `monitor: 5s`) is unchanged.
- `deploy/stack.local.yaml`: the same `failure_action` on `fakeidp`.
- `deploy/deploy`: the wait after the main stack's deploy (today
  `wait_converged`) treats Swarm's update states as follows: `updating` and
  `rollback_started` keep it waiting; `paused` and `rollback_paused` fail at
  once naming the service and state; `rollback_completed` on a service
  marks it rolled back, and once no service is updating or rolling back,
  the deploy fails as criterion 4 says. On every failure of the wait, the
  label of criterion 6 and the message of criterion 8 follow where they
  apply. The poller stays skipped in this wait; the poller's wait at the
  end checks its update state as criterion 9 says. The header comment and the
  comment on `update_main` say what a failed update leaves. Nothing else in
  the script's steps or order changes.
- `scripts/check-environments`: the checks of criterion 3, on both
  rendered main stacks, added to its header's list. Nothing it checks today
  changes.
- `internal/stagingcheck/deploy_test.go`:
  `TestDeployWithBrokenCaddyfileFails` changes to criterion 10.
- The test of criterion 3's failing case sits beside the existing test of
  the script, in `internal/stagingcheck/checkenvironments_test.go`, under
  the same `staging` build tag: `docker stack config` needs the Docker
  CLI.
- Unchanged: `deploy/resume`, `deploy/poll`, `deploy/status`, the job
  stacks, the monitoring stack, and the order of a deploy's steps.

### Suggested shape

- In `wait_converged`, keep the read of settled tasks before the update
  status. Collect rolled-back services in a list across rounds rather than
  returning at the first; when a service is in `rollback_started`, extend
  the deadline to 120 seconds after the first such sighting if that is
  later. When the loop ends with the list non-empty, return a distinct
  status (for instance 2) so that `update_main` can tell a rollback from a
  timeout, then let the caller log, set the label and exit 1. Keep the
  plain-call rule the comment on `update_main` states: under `set -e`, a
  call inside `if` or before `||` turns error checking off inside it, so
  capture the status with `wait_converged || status=$?` only if the
  function's own commands are then checked explicitly, or restructure so
  that the rolled-back list is a global read after a plain call that
  returns 0.
- Setting the label: `docker service update --detach --quiet --label-add
  nommie.started-by=manual "${STACK}_backend"`, as `deploy/resume` does with
  `automatic`.
- The rollback-order message can use `$running`, which the script already
  reads before the deploy.
- `scripts/check-environments`: the flattened lines already give paths
  such as `services.caddy.deploy.update_config.failure_action = rollback`.
  List the services from the rendered stack (`services.<name>.` prefixes)
  and require that line for each, on both sides.
- Unit tests: the fake Docker (`internal/deployscripts/fakedocker_test.go`)
  needs a way to make `docker service inspect` report an update state that
  moves from `rollback_started` to `rollback_completed` for a named
  service, and to record `service update --label-add` calls. The tests sit
  beside the existing ones in `internal/deployscripts/deploysteps_test.go`.
- A test of criterion 3's failing case can run a copy of `scripts/` and
  `deploy/` in a temporary folder (the script finds `deploy/` beside its
  own folder), with one service's `failure_action` removed from the copy.
- `TestDeployWithBrokenCaddyfileFails`: the deploy's output replaces the
  `paused` check; the restoring deploy at the end goes; the cleanup keeps a
  restoring deploy for when an assertion fails before Caddy is back. "The
  definition it had before" can be checked by Caddy's config name or the
  `CADDYFILE_HASH` in its spec, read before and after.

## Open questions

None.

## Tasks

- [ ] `deploy/stack.yaml` and `deploy/stack.local.yaml`: the settings of
      criteria 1 and 2, with a comment on why every service rolls back and
      why the backends' rollback starts first.
- [ ] `scripts/check-environments`: criterion 3, and a test of its failing
      case.
- [ ] `deploy/deploy`: criteria 4 to 9, and its comments.
- [ ] Fake Docker support and unit tests for criteria 4 to 9 in
      `internal/deployscripts`.
- [ ] `TestDeployWithBrokenCaddyfileFails`: criterion 10.
- [ ] `docs/staging.md`: "A deploy" step 4 (an update that Swarm rolls
      back, waited for; a pause fails at once), "The hold" (a failed deploy
      by a person still holds), step 7 (a poller whose update rolled back
      fails it), and "Rolling back" (a deploy to an older
      commit whose backends fail leaves the older front end published).
- [ ] ADR: a new record for decision 1, its number chosen after the last
      merge of `origin/main` (0064 at the time of writing); amend record
      50 for decision 2, rewriting it to describe what is built now.
- [ ] `docs/setup/deployment-stream.md`: remove the "Step 12" section. The
      intro says that steps 9 to 12 are finished, built on staging because
      the production host cannot be reached for now, and that improvements
      to the deployment process come next, starting from the "Ideas"
      section, whose first session decides what to take up. The list of
      records to read gains the new one. "Step 13" still confirms steps 10
      to 12 on production.
- [ ] `docs/setup/handover-to-claude-code.md`: the deployment status line
      (steps 9 to 12 finished; next, improvements to the deployment
      process, starting from "Ideas" in `deployment-stream.md`), and the
      order of work (step 12 removed; improvements to the deployment
      process first, then step 13).
- [ ] `scripts/test e2e --deploy` passes on local staging;
      `scripts/test backend` passes; `scripts/lint` passes.

## Notes
