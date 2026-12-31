# The poller, in the deployer's program

Step 3 of "The deployer as one Go program" in `docs/open-work.md`. That
section holds the end state and what must not change; both bind this unit.

## Goal

`deploy/scripts/poll` becomes the command `poll` of the program
`cmd/deployer`, and the script is deleted. An environment that polls deploys,
holds and logs as it did, but for the changes listed under Decisions. Its
decisions become functions that are tested without a process.

## Acceptance criteria

`<env>` is an environment's name. A *look* is one pass of the poller. "Starts
nothing" means that no deploy's container is created or started and the record
of the last automatic deploy is as it was. Every look that starts nothing says
why. "The *running version*" is the label `nommie.version` of the backend
service, the "*running commit*" the tag of its image without a digest, and the
"*recorded version*" the one in the config `nommie-<env>_automatic-deploy`.

**The command**

1. The deployer's `poll <env> [--once]` looks, waits `POLL_INTERVAL` seconds (60
   when unset or empty) and looks again, until it is stopped. With `--once` it looks
   once and ends with 0, whatever it found.
2. It ends with 2, having asked neither Docker nor the registry, for: a wrong
   number of arguments; a second one other than `--once`; an invalid name;
   `local`; `ACCEPTS` other than `candidates` or `releases`; or
   `POLL_INTERVAL`, `CHECK_TIMEOUT` or `LIST_TAGS_PAGE` set to anything but a
   whole number above 0 of at most nine digits.
3. `TERM` ends it with 143 and `INT` with 130, as process 1 of its container
   too. During the wait, a pull, a question to Docker or the registry, or a
   version's check, it ends at once, but for releasing a lock and removing a
   check's container. A change to Docker that has begun, and the write to the
   admin page, run to their own end first.
4. What a look finds is logged as a line `<HH:MM:SS> poll: <message>` on
   standard error. A message equal to the last one is not repeated, except that
   a new hold is always logged. The failure of criterion 18 is logged in the
   same form each time, and does not count as the last message. Usage errors,
   and a lock that could not be released, keep the form the program's other
   commands give them. No line that a look
   logs holds a stored value. A usage error quotes the setting it refuses, as
   the program's others do: `ACCEPTS` and the numbers are not secret.

**When a look starts nothing**

5. There is no backend service.
6. The environment is held (`nommie.started-by` is not `automatic`). The
   message gives `nommie.held-for` when it is there, and otherwise says that a
   person deployed. The registry is not asked.
7. The last automatic deploy's container is running, restarting, paused or
   being removed; or the environment's lock is taken.
8. The registry's list cannot be read (the message says `denied` or `unknown`),
   or holds no version that `ACCEPTS` takes.
9. The highest accepted version is the recorded version.
10. Docker cannot be asked at any step. "Not there" is never taken from a
    lookup that failed.

**Which version**

11. The versions considered are the accepted ones above both the running
    version and the recorded version, from the highest down. A name that is not
    a version sets no floor. With no floor at all, the highest alone is
    considered. With none to consider, nothing is started.
12. For each in turn the deployer's image is pulled. If that fails, nothing is
    started and no lower version is tried. An image pulled by an earlier look
    of the same process is not pulled again, unless its labels could not be read, a
    check of it gave no answer or a container could not be created from it: the
    next look then pulls it again, whatever the reason was. When the labels of
    an image just pulled cannot be read, nothing is started and no lower
    version is tried.
13. A considered version built from the running commit is treated like any
    other: it is deployed, once, and the backend's `nommie.version` then gives
    its name.
14. A version is passed over, and the next lower one considered, when its image
    carries no whole schema record or `schema.Serves` refuses it. Each is
    named with its reason in the message of that look, and is considered again
    at the next.
15. The backend counts as running for that rule unless its service wants 0
    replicas. When it counts and its image carries no commit time, or when the
    schema record cannot be read, nothing is started.

**What the version needs**

16. The chosen version's own deployer is run as
    `docker run --rm --pull never --name nommie-<env>-check
    -v /var/run/docker.sock:/var/run/docker.sock <image> check <env>`, before
    anything is created or recorded. It is given `CHECK_TIMEOUT` seconds, 30
    when unset.
    - 0: the deploy goes on.
    - 2: the version is from before the check. The deploy goes on, and the log
      says that it had no check.
    - 3 with at least one line that is not blank: a hold (17).
    - Anything else, no answer in time, or 3 with no line: nothing
      is started or held, and the next look asks again.
17. A hold: the poller takes the environment's lock, recording
    `the poller, to hold <env> for <version>`. Under it, in this order, it reads
    the backend service, and stops if a person has held the environment
    meanwhile; asks the check again, and stops unless the answer is again 3 with
    a line; and reads the service once more, and stops unless its last update is
    none, `completed` or `rollback_completed`. It then
    sets `nommie.started-by=manual` and
    `nommie.held-for=<version> needs: <faults joined by "; ">`, the faults of
    the second answer, in one update that replaces no task. Otherwise it says
    why not.
18. After a hold the lock is released, and then the version and the faults go to the
    admin page (`StoreHold`). A failure there is logged and changes nothing
    else. Nothing is recorded, and no lower version is tried.
19. The lock is released however a hold ends, a signal while it is being taken
    or during the second check included. Another's lock is never removed.
20. A check that gives no answer leaves no container behind.

**The deploy**

21. Just before a deploy is started, after the check, the poller reads the hold and the lock
    again, and starts nothing if a person has held the environment or the lock
    is taken.
22. Then, in this order: the ended container of the last automatic deploy is
    removed; the new one is created; the version is recorded; the container is
    started. It is `nommie-<env>-automatic-deploy`, of the version's deployer
    image, with the label `nommie.automatic-deploy=<version>`,
    `--log-opt max-size=10m`, `-e DEPLOY_STARTED_BY=automatic`, the socket,
    `--pull never` and the command `up <env>`. It is not removed when it ends.
23. The record is one line, `<UTC time> <version>`, the time as
    `2027-03-01T10:20:30Z`. A version recorded is never started again.
24. When the old container cannot be removed or the new one not created, the
    version is not recorded and the next look tries again.
25. When the record cannot be written, the new container is removed, nothing is
    started, and the record before is kept or put back, in place of one of the
    new version that was written although Docker reported a failure. The next
    look tries again. When the record cannot be put right, the log says so and
    names the version recorded before, if any; the next look goes by the record
    it finds.
26. When starting fails with the container still `created`, the record before is
    put back, or the new one removed when there was none; then the container is
    removed, and the next look tries again. If the record cannot be put right,
    or the container is in any other state or one that cannot be read, the
    container is kept and the log says that the version is not tried again.
27. A signal once the recording has begun ends the poller only after the start,
    or the undoing of 25 and 26, is done.

**The stack**

28. The service `poller` works with a read-only root filesystem and no `/tmp`.

**The stored value**

29. A `SITE_POLL_INTERVAL` of more than nine digits is refused by `values set`,
    and is a fault for `check` and a deploy.

## Decisions

- **The command keeps its name, arguments and environment variables.** The
  stack's `command` stays `["poll", <env>]`, and the entry point
  `deploy/scripts/deployer`, a script until step 4, passes it on with `exec`,
  so that the program is process 1 and gets Swarm's signal.
- **The poller does not ask which commit a version was built from. ADR, amends
  record 51.** The script ran `cat` in the version's image for it, and started
  nothing when the commit was the one running. That mattered only when a
  higher name was given to the running commit: a commit tagged twice, or one
  deployed under no version name and tagged later. Such a version is now
  deployed. With unchanged stored values no backend, Caddy or poller is
  replaced, since the images are the same; the migration and the publish job
  run again, and the environment then shows the new name. The version is
  recorded, so this happens once.
  - Reading the commit from a new image label is rejected: it would be kept
    only to save that deploy, and versions built before the label would need a
    rule of their own.
  - `/deploy/built-from` and `cat` stay in the image until step 5: the
    deployer's scripts and pollers already deployed read the file.
- **An answer of 2 from a version's check still means "deploy it without one",**
  as record 51 says, so that an old commit tagged again as a rollback deploys.
- **What an operator sees change,** besides the first of those two:
  - Criterion 21 is new. **ADR, amends records 51 and 52.** A look can last
    over a minute, with a pull and a check. A person's deploy that began
    meanwhile was not seen. The version was then recorded and its deploy
    refused by the lock, which used the version up; or, if the person's deploy
    had already ended, the poller replaced the version they chose. What is left
    is the moment between that reading and the start. Holding the lock over the
    start is rejected: the deploy started takes the same lock and could be refused by it.
  - Criteria 25 and 26: the record before is put back. **ADR, amends record
    52,** which says that the new one is removed. The script lost the record
    before, and with it the memory of a version that had failed.
  - Criterion 12: an image is pulled again after any failure to run it. The
    script first asked whether it had gone from the host. A pull of an image
    that is there only compares it with the registry, which every look needs
    anyway.
  - The line that a deploy starts no longer gives the commit: `starting a deploy
    of <version>: docker logs <container>`.
  - The labels of an image just pulled that cannot be read start nothing. The
    script took that for "carries no record", passed the version over, and
    remembered it.
  - A check killed for its memory, exit 137, is no longer reported as one
    that ran out of time.
  - A bad `LIST_TAGS_PAGE` ends the poller with 2. It was logged at every look.
- **`SITE_POLL_INTERVAL` has at most nine digits,** about 31 years. The program
  reads its numbers so (`call.number`), and a longer one that `values set`
  took would leave a poller that ends at once each time Swarm starts it. The rule is
  in `internal/deployer/values`, so `values set`, `check` and a deploy all
  refuse it. Both texts of the fault, which
  `internal/deployer/values/values_test.go` compares whole, say `is a whole
  number of seconds above 0, of at most nine digits` in place of `is a whole
  number of seconds above 0`. `SITE_BACKENDS` keeps its rule.
- **The registry's reason is not logged, only `denied` or `unknown`.** The text
  of a network error can hold a port that differs each time, so every look would log a
  new line.
- **The poller reads the service once a look, and again where criteria 17 and
  21 say.** The script asked five times, and the answers could be of different
  moments.
- **Docker and the registry get no new time limits.** One that hangs stalls the poller as
  it does today. The write to the admin page keeps its limit of 10 seconds. Swarm
  may kill the poller during it: the lock is released by then, and the page is a
  copy of the labels.
- **Record 76: ADR, amends.** The poller has moved; `deploy` and `down` are to
  follow. Record 51 also names the script.
- **Record 68: ADR, amends.** "One script holds the rule for the deploy and the
  poller" names the package `internal/deployer/schema` instead.

## Affected

### Binding

- **Deleted:** `deploy/scripts/poll`. From `deploy/scripts/environment-state`:
  `started_by`, `held_for`, `version_label`, `running_tag`, `record`,
  `deploy_container_state`, and the variables `poller`, `lock_config`,
  `record_config` and `deploy_container`, which nothing else uses. From the
  program's commands for scripts: `tags` and `store-hold`, which the poller
  alone asked. `image-record`, `schema-record`, `serves`, `version` and `lock`
  stay: other scripts ask them.
- **Unchanged:** the names of configs, containers and labels; the form of the
  lock and of the record; how `check` is run, and what it answers; the
  behaviour of `deploy`, `down`, `monitoring` and `publish`.
- **`deploy/stack.yaml`:** the poller loses its `tmpfs` at `/tmp`, since the
  program writes no file. Everything else of the service stays.
- **`deploy/Dockerfile.deployer`** does not change.
- **Only `internal/deployer/docker` starts a process,** and the program imports
  the standard library alone, as `.golangci.yml` checks.
- **Do not edit `internal/storage/migrations/0001_initial.sql`,** whatever its
  comments name: `docs/open-work.md`, "Comments count in the check of the first
  migration", says why.

### Suggested shape

A new package, `internal/deployer/poller`. Its comment carries over the reasons
and traps at the head of `deploy/scripts/poll`.

- **Pure functions:**
  - `considered(accepted []version.Version, running, recorded string) []version.Version`
    is criterion 11. `accepted` is what `version.Descending` gives.
  - `judge(env string, build Build, running *schema.Backend, stored *schema.Record) Verdict`
    is criterion 14 for one version: may be deployed, or passed over and why.
    The loop over versions stays in the look, so that no image is pulled below
    the one chosen.
  - `needs(output string) string` joins the faults, and `settled(state string) bool`
    is the rule on the backend's update.
- **`Poller`** holds the environment's name, what it accepts, the interval, the
  time for a check, what earlier looks learnt of each image, and the last
  message. `Run(ctx, once)` loops, waiting on a timer and `ctx.Done()`, and
  returns `context.Cause(ctx)` when stopped, which `run` in
  `internal/deployer/deployer.go` turns into the exit code.
- **What acts on Docker and the registry is an interface declared in `poller`,** where it is
  used, as is the Go custom: a consumer names the methods it needs, and a type
  that has them satisfies it without saying so. `*environment.Environment`
  is the real one and a test gives a fake. The list of tags is a function
  field.
- **`environment` gains** what the real one lacks: the backend as `(service,
  found, err)`; whether the lock is taken; the hold's two labels; writing and
  removing the record; and creating, starting and removing the deploy's
  container, with the check. `StoreValues` already replaces a config and puts the old one back:
  make that one helper which both use, with the wording of the values left to
  `StoreValues`. They differ in one thing: `putBack` leaves a config it finds
  under the name, while for the record one of the new version is replaced
  (criterion 25).
- **`environment.ImageRecord` gives false** both for labels that cannot be read
  and for a record that is not whole. The poller needs them apart (criteria 12
  and 14), so it reads the labels with an error of their own.
- **`docker` gains** `Pull`, `Run` (for the check), `Create`, `Start` and
  `Remove`. `Service` gains the state of the last update, from `UpdateStatus`
  in the same JSON. `SetServiceLabel` becomes a method that sets several labels
  and removes several.
  - `Pull` and `Run` use the command's context, as questions do, so a signal or
    the time limit kills them. The rest are changes and run to their end.
  - `Run` ended by its context leaves its container running: killing the client
    does not stop it. A look therefore ends by removing `nommie-<env>-check` by
    force, given 3 seconds, if a check gave no answer. Do this after the lock is
    released: Swarm kills the poller after 10 seconds, and a lock left behind
    never expires. A name left by a poller killed outright makes the next check fail with 125, and is
    removed the same way.
  - A `*docker.Error` gives the check's exit code and standard error, and `run`
    returns standard output beside it.
- **Signals.** `docker.Client.change` does not begin once its context has ended.
  So from recording on, first look whether the context has ended, then pass
  `context.WithoutCancel(ctx)` to the record, the start and what undoes them.
  Releasing the lock already does so.
- **`poll` in `internal/deployer/commands.go`** reads the settings and the file
  `registry`, builds the image names and calls `Run`. `status` reads that file
  too: share it.
- The program runs for weeks as process 1 and does not collect orphans. None of
  the `docker` commands it runs leaves a child behind.

### Files that change besides

- `deploy/scripts/deployer`: `poll` goes to `./deployer`; its header.
- Every comment that names the script. `git grep 'scripts/poll'` finds them,
  `internal/storage/admin.go` among them. The head of
  `deploy/scripts/environment-state` and the package comment of
  `internal/deployer/deployer.go` list who asks what, and change too. The
  comment there on a panic's exit code stays true and stays. `deploy/public.env.example` gives the limit on `SITE_POLL_INTERVAL`.
- `docs/architecture.md` (the rows of `cmd/deployer` and `deployer`),
  `docs/deployment.md` (where polling is described, and what happens when the
  poller reaches its memory limit), and the records.
- `docs/open-work.md`: step 3 goes. Step 4 says that it begins once a real
  environment has been deployed to twice with the program's poller in the
  versions deployed: the first deploy is made by the script's poller, and only the
  second by the program's. What must not change, and step 5's condition on
  `cat`, stay.

### The tests, and what goes

First the tests of `internal/deployscripts` run the program and pass, `stage.runWith`
mapping `poll` to it as it maps the commands that moved before, and `startPoll`
in `poll_test.go`, which starts the script itself, starting the program. Only
these change besides at that point: `deployerpoll_test.go` expects the entry
point to call the program, so its stand-in for the script goes and the output is
`deployer poll staging`; the line that a deploy starts is expected without the
commit; the stand-in for `docker` learns the update's state in a
service's JSON and what else the program asks, and loses `DOCKER_BUILT_FROM`
with its answer to `cat`; the cases in which a version is built from the
running commit expect its deploy (criterion 13); and
`TestPollLoopDoesNotPullAgainWhileNothingChanges` expects no `run`, since the
commit is no longer read by one. Then the unit tests are written and
the rest is deleted. Unit tests of `poller` use the fake and
`testing/synctest`, whose clock moves by itself, so none waits.

| Tests today | What stays, and where | What goes |
|---|---|---|
| `poll_test.go` | `poller`: one case for each of criteria 5 to 9; a version started once and a higher one after it; the loop, a repeated message. Through the program: a whole start (`TestPollStartsTheHighestVersion`, one case), the container that cannot be created, the record that cannot be written, `TERM` during the wait | The same looks again as processes; two numbers of backends; both words of `ACCEPTS` in each; the loop in real time |
| `pollhold_test.go` | `poller`: each answer of the check, first and second; the backend's six update states; held meanwhile; a lower version not tried. Through the program: a whole hold with its labels and columns, another taking the lock, a check that does not end, a signal during the second check and while taking the lock, and that no stored value reaches the hold | The same answers again as processes; the loop in real time; a bad `CHECK_TIMEOUT`, which joins the table of wrong arguments |
| `pollschema_test.go` | `poller`: a table for `considered` and one for `judge`, stepping through versions over several looks, never going back to the recorded or the running name, a rollback version, what cannot be judged, and the property that the highest allowed is deployed | `TestPollSchemaTheRule`, which `internal/deployer/schema` tests; candidates and releases, which `version` tests; the four loops in real time |
| `pollnotes_test.go` | Through the program: the start that fails in both ways, the signal held until the start is done, Docker not answering at each of the five questions, and `TestStatusWhenDockerCannotBeAsked`, which is about `status` | The removal that fails too, to `poller`; the loop that does not pull again, to `poller`; a bad interval, to the table; `TestListTags…`, whose command is gone and whose rules `internal/deployer/registry` tests |
| `pollrecovery_test.go` | `poller`: an image pulled again, a second hold logged. Through the program: the check's container removed | The loops in real time |
| `deployerpoll_test.go` | All, changed as said above | The stand-in for the script |
| `pollinterval_test.go`, `pollervalues_test.go` | All: they are about stored values and `deploy`, whose step is 4. `values` gains one case of ten digits | Nothing |
| `programusage_test.go` | Gains `poll`, with the settings of criterion 2 | `tags`, `store-hold` |
| `internal/stagingcheck` | `TestPollerLooksWithinItsLimits`, without `/tmp`; the poller's mounts are the socket alone; `wantPollerFilesIn` no longer looks for the script | Nothing |

New, since nothing tests it today:

- Criterion 21, in `poller`: a hold, and a lock, that appear during the check.
- Criteria 25 and 26, through the program: the record before is there after a
  failed write, and after a start that failed with nothing run.
- Criterion 12, in `poller`: labels that cannot be read start nothing, and the
  next look pulls the image again.
- Criterion 13, in `poller`: a higher name for the running commit is deployed,
  and the look after that deploy starts nothing.

Before a test that goes because another covers it is deleted, the fault is
planted and the other seen to catch it. Helpers that the remaining tests share,
such as `newPollStage`, `waitFor` and `plEnv`, stay. The pull request's
description lists the protection given up.

## Open questions

None.

## Tasks

- [ ] `docker` and `environment` gain what the poller asks; the shared
      replacing of a config.
- [ ] The package `poller`, the command `poll`, the limit on
      `SITE_POLL_INTERVAL`.
- [ ] The entry point, the stack's `/tmp`.
- [ ] The tests of `internal/deployscripts` run the program, and pass before
      any is deleted. Then the script, the functions and the two commands go.
- [ ] Unit tests and the new tests, by the `test-engineer`; faults planted;
      then the tests listed as going.
- [ ] `internal/stagingcheck`.
- [ ] Comments, documents, `docs/open-work.md`, and records 51, 52, 68 and 76.
- [ ] `scripts/lint`, `scripts/test`, the review, `scripts/vuln` and
      `scripts/generate --check`; then `scripts/test e2e` once, since `deploy/`
      changes, and `scripts/test e2e --release` and `--publishing`, which CI
      runs only on `main`.

## Notes
