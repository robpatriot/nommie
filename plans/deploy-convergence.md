# The deploy script waits for convergence itself

## Goal

`deploy/deploy` updates the main stack with
`docker stack deploy --detach=false`, which checks the services one after
another and waits five seconds on each one that did not change: about 20
seconds of every deploy, even when nothing changed. It also has no time
limit, and it never returns when a service's tasks keep crashing with no
update under way.

The script is to send the update detached and wait by itself, for all
services at once and within a limit. Every deploy gets faster, production's
included, and CI's end-to-end job, which deploys several times, with it. A
deploy that does not work must still fail.

## Acceptance criteria

"Converged" is defined under "Binding".

Shown by the tests of `internal/stagingcheck`
(`scripts/test e2e --deploy`):

1. A deploy with nothing changed succeeds and leaves two healthy backends,
   and a session made before it still works. The existing
   `TestDeployAgainWithNothingChanged` covers this; it is not changed.
2. After a failed migration the backends are untouched, and the next
   ordinary deploy succeeds. The existing
   `TestDeployWithFailingMigrationLeavesBackends` covers this; it is not
   changed.
3. **New test.** A deploy in which a service's new task starts and then
   exits fails. The service is Caddy, given a `Caddyfile` it cannot parse:
   - the deploy exits non-zero in under sixty seconds, so it did not fail
     by reaching the time limit;
   - its output names the service `nommie-local_caddy` and the update
     state `paused`;
   - the publish job did not run again: its run number is unchanged;
   - the backends' task ids are unchanged;
   - an ordinary deploy afterwards succeeds and leaves two healthy
     backends and one Caddy task running (`1/1`).

Shown by a named check, made by hand on local staging and recorded in the
plan's notes with its time (the method is under "Checks by hand"):

4. A deploy with nothing changed takes under 10 seconds.
5. A backend that becomes healthy and exits four seconds later makes the
   deploy fail, with the state `paused`.
6. The same broken backend deployed again, with nothing else changed,
   fails again, at the time limit, and the output names the service that
   did not converge. It must not succeed.
7. `scripts/test e2e` passes locally.

The time of CI's `scripts/test e2e` step is reported after the merge, not a
criterion: it was 236 to 292 seconds in 12 runs, and about 30 to 40 seconds
less is expected, the new test included. A run that is not faster blocks
nothing.

## Decisions

1. **The script polls Swarm instead of using the command's own wait.**
   Measured on the development machine with two backends:

   | Deploy | Command's wait | Polling |
   |---|---|---|
   | First | 37 s | 21 s |
   | Nothing changed | 26 s | 5 to 6 s |
   | Every image changed | not measured here | 16 to 17 s |
   | Broken backend, first time | not measured here | fails in 9 s |
   | The same broken backend again | never returns | fails at 120 s |

   Rejected: keeping `--detach=false` under `timeout`. It bounds the hang
   and saves none of the time.

2. **Both the tasks and the update's status are read, the tasks first.**
   Neither is enough alone:
   - The status is empty just after a deploy, which means either "nothing
     to update" or "not started yet".
   - The count in `docker service ls` includes tasks of the old spec, so it
     shows `2/2` before anything was replaced.
   - Counting only tasks of the current spec removes the first doubt: after
     a change the count is short until Swarm has made new tasks, and by
     then it has set the status. That holds only if the tasks are read
     before the status. In the other order, an update that starts between
     the two reads could be missed.

3. **The filter `_up-to-date=true` selects the tasks of the current
   spec.** It is undocumented, but it is what the Docker command's own wait
   uses. A daemon that refuses it answers with an error, and the deploy
   then fails; it cannot pass by mistake (tried with a false filter name).
   Rejected: comparing the image of each task with the service's. It misses
   a change of environment, config or command.

4. **A task counts only once it has been running for five seconds, in
   every service and every deploy.** Swarm watches a task for five seconds
   after an update, but only during an update. Where a deploy starts none,
   nothing else watches: on a first deploy, whose services were created
   before the migration, and when the same broken images are deployed
   again. Tried without the window, a backend that crashes every few
   seconds was reported as deployed the second time.
   - Five seconds is Swarm's own monitoring period and what the command
     waited. It costs about three seconds, on a first deploy only: an
     unchanged task has long been running, and an updated one has been
     watched by Swarm for as long.
   - Rejected: two or three seconds, which saves one or two seconds on a
     first deploy and misses a crash at four.
   - Rejected: relying on the final question to the site. One working
     backend answers it, or a crashing one in its good seconds.
   - Rejected: a window on a first deploy only. It misses the repeated
     deploy and needs a condition.

5. **One limit, the existing `STEP_TIMEOUT` of 120 seconds, covers the
   whole step, not each service.** The step had none. Swarm goes on with
   the update after the script has given up, as it did when the command
   was interrupted. The slowest failure known, a health check that never
   passes, took 88 seconds to pause, so it normally reports its own reason.

6. **`wait_healthy` stays as it is, beside the new function.** It asks
   another question: whether Postgres is up now, on whatever spec, before
   the migration. One helper for both would add the five-second window to
   that step of a first deploy for no gain.

7. **The deploy tests gain one case, with a broken `Caddyfile`.** The
   failure of an update was Docker's code and becomes this script's, so it
   needs a test. It costs about 25 seconds of the run (the failure 9, the
   deploy that restores 15).
   - Rejected: a crashing backend image. It exercises the same path, and
     the test would have to build an image and tag three.
   - Rejected: a test of the repeated broken deploy. It must wait out the
     limit of 120 seconds. Criterion 6 is a check by hand instead.

None of these needs an ADR: each is cheap to change, and a comment at the
code gives its reason. `docs/adr/0036-*` stays true and is not edited.

## Affected

### Binding

- `deploy/deploy`, step 4. The stack is sent with `--detach=true`, then the
  script waits until every service of the main stack has **converged**:
  - the number of its tasks that belong to the current spec, are meant to
    run, are in the state `running` and have been for at least five
    seconds equals the service's replicas; and
  - its update status is empty or `completed`.
- The state `updating` means wait. Any other state (`paused`, or any
  `rollback_*`) fails the deploy at once, whichever service has it, and the
  output gives the service, the state and Swarm's message.
- At the limit the deploy fails, and the output names each service that has
  not converged.
- An empty list of services, or a Docker command that fails, fails the
  deploy at once. The one exception is the inspection of the listed tasks,
  since a task can disappear after it was listed: a task that could not be
  inspected, for whatever reason, is not counted, and the next round looks
  again. The limit bounds it.
- Unchanged: the command line and environment variables of the script, the
  order of its steps, its exit codes, `run_job`, `wait_healthy`,
  `check_site`, the stack files and `scripts/staging`. The limits are not
  made settable from the environment.
- Comments in the script say why the status alone is not read, why the
  tasks are read first, what the filter is, and why the window exists. Its
  opening comment and the one on `STEP_TIMEOUT` stay true.
- `internal/stagingcheck`: the new test restores an ordinary deploy in a
  cleanup if it fails midway, as
  `TestDeployWithFailingMigrationLeavesBackends` does, and never edits a
  file of the checkout.

### Suggested shape

Unlike most plans' suggestions, the functions below were run, in a copy of
the script against a separate stack, through decision 1's cases, a broken
`Caddyfile` and an image that does not exist. They were not linted.

Beside `wait_healthy`:

```bash
# How long a task must have been running to count as settled.
STABLE_FOR=5

# settled_tasks SERVICE prints how many tasks of the service's current spec
# have been running for STABLE_FOR seconds.
settled_tasks() {
  local ids tasks state since now count=0
  ids=$(docker service ps -q --no-trunc --filter _up-to-date=true \
    --filter desired-state=running "$1") || return 1
  if [ -n "$ids" ]; then
    # shellcheck disable=SC2086 # one argument for each id
    tasks=$(docker inspect --type task \
      --format '{{.Status.State}} {{json .Status.Timestamp}}' $ids 2>/dev/null) || true
    now=$(date +%s)
    while read -r state since; do
      [ "$state" = running ] || continue
      since=$(date -d "${since//\"/}" +%s) || return 1
      ((now - since < STABLE_FOR)) || count=$((count + 1))
    done <<<"$tasks"
  fi
  echo "$count"
}

wait_converged() {
  local deadline=$((SECONDS + STEP_TIMEOUT)) services service wanted settled status waiting
  services=$(docker stack services "$STACK" --format '{{.Name}}')
  [ -n "$services" ] || { log "$STACK has no services"; return 1; }
  while :; do
    waiting=
    for service in $services; do
      wanted=$(docker service inspect "$service" --format '{{.Spec.Mode.Replicated.Replicas}}')
      settled=$(settled_tasks "$service")
      status=$(docker service inspect "$service" \
        --format '{{with .UpdateStatus}}{{.State}} {{.Message}}{{end}}')
      case ${status%% *} in
        '' | completed) ((settled == wanted)) || waiting+=" $service ($settled/$wanted)" ;;
        updating) waiting+=" $service ($settled/$wanted, updating)" ;;
        *)
          log "$service: update ${status%% *}: ${status#* }"
          return 1
          ;;
      esac
    done
    [ -n "$waiting" ] || return 0
    ((SECONDS < deadline)) || { log "not converged within ${STEP_TIMEOUT}s:$waiting"; return 1; }
    sleep 1
  done
}
```

and in place of the present step 4:

```bash
stack_deploy --detach=true "${main_stack[@]}" "$STACK"
wait_converged
```

Traps in it:

- `wait_converged` is called plainly, not in an `if` or before `||`: bash
  turns `set -e` off inside those, and a failing Docker command would then
  be passed over.
- `set -e` does not hold inside `$(…)` either, hence each `|| return 1` in
  `settled_tasks`.
- The timestamp is read with `json`: the plain form ends in `+0000 UTC`,
  which is Go's and not a standard one. `date -d` is GNU's, as on every
  machine that deploys.

The test, in `internal/stagingcheck/deploy_test.go`, beside the other two
deploys: copy the files of
`deploy/` to `t.TempDir()`, keeping the script executable, append a line
such as `not a directive {` to the copy's `Caddyfile`, and run the copy's
`deploy local`. The script finds its files beside itself. The helper
`deploy` in `helpers_test.go` runs the checkout's script; give it a sibling
that takes the folder, with the shared part in one place.

### Checks by hand

Local staging is one for the machine: make sure no other checkout is using
it. Start it with `BACKEND_REPLICAS=2 scripts/staging up`, then:

- **Criterion 4:** `time BACKEND_REPLICAS=2 IMAGE_TAG=<tag> deploy/deploy
  local`, the tag read from `docker service inspect nommie-local_backend`.
- **Criteria 5 and 6:** in a scratch folder outside the checkout, build
  `nommie-backend:crash` from

  ```dockerfile
  FROM nommie-backend:<tag> AS b
  FROM nommie-frontend:<tag>
  COPY --from=b /usr/local/bin/ /usr/local/bin/
  ENTRYPOINT ["sh", "-c", "/usr/local/bin/server & sleep 4; exit 1"]
  ```

  and tag `nommie-frontend:<tag>` and `nommie-fakeidp:<tag>` as `crash`
  too. Deploy `IMAGE_TAG=crash` twice with two backends: the first fails in
  about 10 seconds, the second after about 125. Then deploy `<tag>` again,
  which must succeed, and remove the three `crash` tags.

### Documents

- `docs/staging.md`, "A deploy": step 4 says what the script waits for (the
  five seconds included) and that a paused update fails it, and the
  sentence on the limit of 120 seconds covers this step too.
- `docs/setup/deployment-stream.md`, "Smaller points", "A failed update":
  it describes `--detach=false`. State what the deploy script now does.
- `docs/setup/test-speed-e2e-findings.md`: remove the section "Unit 1" and
  correct what counts or refers to it (the opening, "Where the time goes",
  "Not to pursue"). The units left keep their numbers.
- `docs/setup/test-speed.md`: add the unit to "Done" with the times
  measured, and take it out of "Next".
- `docs/setup/handover-to-claude-code.md`: the "Test speed" status line.
  In its "Next", the unit on faster image builds and Playwright install
  takes this unit's place; the other choice there, the test AI player on
  the integration tier, stays.

## Open questions

None.

## Tasks

- [ ] Change `deploy/deploy`: the functions, step 4 and the comments.
- [ ] Give the `test-engineer` criterion 3. Name `deploy_test.go` and
      `helpers_test.go` as files it may change, and tell it that this test,
      like the others of the package, runs programs and uses the network,
      and that it writes to `t.TempDir()`: its definition forbids all
      three, and this test is an agreed exception.
- [ ] Run `scripts/test e2e --deploy`.
- [ ] Plant faults and confirm that the new test catches the first two:
      a state of `paused` treated as `updating` (the deploy then runs to the
      limit); no wait at all after the detached deploy (the publish job then
      runs). Removing the five-second window is caught only by criterion 6.
- [ ] Make the checks by hand (criteria 4 to 6) and record them in Notes.
- [ ] Run `scripts/lint`, `scripts/generate --check`, `scripts/vuln` and
      the whole of `scripts/test e2e`.
- [ ] Update the documents.
- [ ] Request the `code-reviewer` and fix what it finds.
- [ ] Present the work, uncommitted.
- [ ] After approval and `scripts/pr`: report the time of
      the CI run's `scripts/test e2e` step beside the times before.

## Notes
