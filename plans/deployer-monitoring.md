# Monitoring in the deployer's program, and an image with no shell

## Goal

The deployer is one Go program, `cmd/deployer` over `internal/deployer`, but
for two bash scripts. The program replaces itself with
`deploy/scripts/monitoring` (`syscall.Exec` in `internal/deployer/up.go`), and
the rule that finds an outside image in `deploy/Dockerfile.upstream` is
written twice: in `deploy/scripts/upstream` and in `stack.Upstream`, with a
test comparing the two.

This unit moves both scripts into the program and deletes them. Nothing in the
deployer's image then needs a shell, so the image loses its shell and every
script. This is the last step of "The deployer as one Go program" in
`docs/open-work.md`, and that section goes with it.

## Acceptance criteria

`deployer` stands for the program, however it is started.

### monitoring

1. `deployer monitoring <environment> up` runs Compose for the project
   `nommie-<environment>-monitoring` with the file `monitoring.yaml`, detached,
   waiting at most 180 seconds for every container to be healthy, and removing
   containers of services the file does not hold. It exits 0 when Compose does.
2. `up` gives Compose `GRAFANA_PORT` 3000 for `local`, 3001 for `staging`,
   3002 for `production` and 3003 for any other name, `staging2` included.
3. `up` gives Compose the images that `Dockerfile.upstream` names `loki`,
   `alloy`, `prometheus` and `grafana`, the contents of each configuration
   file, and one hash for each of the four services.
4. A change to a configuration file changes the hash of the service that reads
   it and of no other. Grafana reads four files, and a change to any of them
   changes its hash. `up` run again with nothing changed replaces no container.
5. When Compose fails, `up` prints on standard error, for each container of
   the project that is not running and healthy, its service, its state and the
   last 30 lines of its log. It leaves the containers and exits 1. If the
   containers cannot be listed, or one's log cannot be read, it says so and
   still exits 1.
6. `down` removes the project's containers and networks and keeps its volumes.
   It works in a folder that holds no Compose file, and for a project that was
   started from another version's file.
7. `logs backend` asks Loki for `{service="backend"}`. A first argument that
   begins with `{` is passed as written. Every later argument reaches
   `logcli query` unchanged and in order, those that begin with `-` included,
   `--help` too.
8. `logs` prints the lines on standard output and nothing else there. With
   monitoring not running it prints nothing on standard output, says on
   standard error that monitoring is not running, and exits 1.
9. These exit 2, and Docker is not called: no environment, no command, an
   environment's name that is not of the form every command asks for, an
   unknown command, a further word or any flag (`--volumes` included) with
   `up` or `down`, `logs` with no query, `logs` with a query that is empty or
   begins with `-`, and any flag before the word `monitoring`. The flags `-h`
   and `--help` are the exception: anywhere but after `logs` they print the
   program's help and exit 0, as with every other command.
10. A failure of Compose or of logcli exits 1, whatever code they gave.
11. TERM or INT ends `up`, `down` and `logs`, and the exit code is 143 or 130.
    The container that `logs` started is gone afterwards. After an `up` or a
    `down` that was stopped, running the command again finishes its work.
12. `monitoring` takes no deploy lock, and creates, changes and removes nothing
    of Swarm's.

### upstream

13. `deployer upstream <name>` reads a list in the form of
    `Dockerfile.upstream` on standard input and prints the image that the list
    gives the name, with its tag and digest, and a line end. It works from any
    folder and calls no Docker.
14. A name the list does not hold exits 1 with nothing on standard output and
    the name on standard error. No name, two names or an empty one exits 2.
15. `--help` describes `monitoring`, `logs`'s arguments included, and does not
    name `upstream`, like the other commands that only scripts ask.

### The image

16. The deployer's image holds no shell (`sh`, `bash`, `busybox`), no `cat`
    and nothing under `/deploy/scripts`.
17. It holds `/deploy/deployer`, `/deploy/built-from` with the tag it was built
    with, the `docker` command, Compose, the certificates the registry is asked
    with, and every file a deploy or monitoring reads.
18. Building it with no `COMMIT` fails.
19. Every command works in it, with the host's Docker socket as the only mount,
    and the poller works with a read-only root filesystem and no capability.

### The rules between packages

20. `scripts/lint` fails when `internal/deployer/monitoring` imports a package
    of `internal/deployer` other than `docker` and `stack`, and when a package
    below `internal/deployer` imports `internal/deployer/monitoring`.
21. Neither `deploy/scripts/monitoring` nor `deploy/scripts/upstream` exists,
    and no file of the repository names either.

### The shortcut

22. In a checkout, `just monitoring <arguments>` runs the program's `monitoring`
    with those arguments, each one unchanged: a LogQL query with spaces, quotes
    and `|` arrives as one argument.

## Decisions

- **Monitoring is a package of its own, `internal/deployer/monitoring`, that
  the package `deployer` alone calls.** No deploy runs monitoring (record 60),
  and an import rule makes that visible to a check. It shares `docker`, the one
  package that runs commands, and `stack`, which only reads text. *Rejected:*
  its commands in the package `deployer`, where nothing could keep the two
  parts apart; a second package that runs commands, since what a signal ends is
  decided in one place.

- **ADR, amends record 76. The program does everything the image does, and the
  image has no shell.** Its base is the one of `deploy/Dockerfile.backend`,
  `gcr.io/distroless/static-debian13:nonroot` with the same digest, and
  `USER 0:0`, since the Docker socket needs root. It holds the certificates and
  a `/tmp`. The build's one shell command, which writes `built-from` and refuses
  an empty `COMMIT`, runs in the stage of Docker's own image, which has a shell.
  A trial build ran the `docker` command and Compose's `up` and `down` on this
  base, read-only and with no capability. *Rejected:* `scratch`, which needs the
  certificates and `/tmp` put together by hand; the `latest` tag of the same
  distroless image, a second base for Dependabot to move, for a user the
  Dockerfile sets in one line; a build script that writes `built-from`, since
  the Dockerfile would then trust what it is given.

- **ADR, amends record 76. A checkout runs monitoring with
  `go -C deploy tool deployer monitoring <environment> ...`.** `go -C deploy`
  makes `deploy/` the working folder, which the program reads its files from. A
  public environment uses the deployer's image, as for every other command. A
  change to a configuration file is then tried without building an image, which
  is what the script allowed. *Rejected:* the image alone, which makes each try
  a build; a script that only calls the program, which is one more place for its
  arguments. A deploy still runs in the image alone.

- **`just monitoring` is the short form of that command,** since the `justfile`
  names the everyday commands and the full one is long to type. The recipe
  passes `"$@"`, not `{{args}}` as the other recipes do: `{{args}}` is pasted
  into the shell's line, which would split a LogQL query and take its `|` for a
  pipe. That needs `set positional-arguments` in the `justfile`, which changes
  no other recipe, since none reads its positional arguments. A trial with just
  1.21 passed such a query whole. *Rejected:* the attribute
  `[positional-arguments]` on the one recipe, which that version does not know.

- **`upstream` reads the list on standard input.** A script asks
  `go tool deployer upstream loki <deploy/Dockerfile.upstream`. `version
  highest` reads its names the same way, and like it the command then works
  from any folder. *Rejected:* reading `Dockerfile.upstream` from the working
  folder, since the scripts run in the repository's root and in `deploy/`; an
  `awk` line in each script, which writes the rule again.

- **ADR, amends record 76. A signal ends monitoring's commands, by TERM.** The
  record says that a signal never ends a change, which finishes before the lock
  is released; monitoring's commands, which hold no lock, become the exception.
  The package `docker` ends a
  command by killing it. For `docker run` that leaves the container running: a
  trial showed logcli still there after a KILL, and gone after TERM and after
  INT. Compose given TERM during `up --wait` ended at once with 130 and left its
  containers for the next `up`. So these commands are sent TERM, and killed if
  they are still there 10 seconds later. No lock is held, so nothing waits on a
  change being finished. *Rejected:* `up` and `down` running to their end
  whatever the signal, as a deploy's changes do: that rule protects the lock,
  and Ctrl-C would do nothing for up to three minutes. How every other Docker
  command ends stays as it is.

- **What follows `monitoring <environment> logs` belongs to `logs`.** Everything
  before it is read as every command's arguments are, so `-h` and `--help` give
  the program's help there. The script took a first argument that began with `-`
  for a service's name, which could only fail at Loki; it is a usage error.

- **A usage error prints one line,** as the other commands do, not the script's
  whole header.

- **The form of the hash may change.** The script hashed the output of
  `sha256sum`, file names included. The first `up` of the new program therefore
  replaces the four containers once and keeps their volumes. Nothing depends on
  the old form.

- **The unit does not wait until every environment that polls runs a version
  from step 3 or later.** The condition is in `docs/open-work.md` because a
  poller from before that step runs `cat` in the new version's image to read
  `/deploy/built-from`. The only such environment is public staging, on
  `v2026.12.16`. In that version's `deploy/scripts/poll`, a `cat` that fails is
  reported as "the commit of ... could not be read" and the version is passed
  over, so nothing should be deployed. That is read from the code and has not
  been tested. A deploy by hand runs the new image's own program and replaces
  the poller. `built-from` stays: the program reads it.

- **ADR, amends record 76. Record 76 keeps the list of what other versions rely
  on.** `docs/open-work.md` holds it and that section goes. The list: the
  commands and flags of the deployer and the exit codes of `check`; the
  variables passed with `-e`; that a stop signal ends a deploy, which then
  releases its lock; the name of the lock and its form, `<UTC time> <what took
  it>`; the names and contents of the stored values and of the two records of
  deploys; the names of containers; and every `nommie.` label.

- **ADR, amends records 60 and 74.** Both name the script as the way monitoring
  is run. They name the deployer's `monitoring` command in its place. Record 60
  also says that `scripts/lint` keeps the two parts apart. Neither decision
  changes.

- **Tests that go, and what protects the rule afterwards.** They are first run
  against the program, as "Tasks" says. In
  `internal/deployscripts/monitoring_test.go`, the whole file:
  - each named environment's port: a unit test of the new package;
  - any other name's port, over generated names: one row of the same test;
  - `up` and `down` change nothing of Swarm's: given up as a test, since the
    interface the package is given has no method that could;
  - usage errors: rows in `TestProgramWrongArguments`. `down --volumes` keeps
    its row, since it would delete the logs.

  In `internal/deployscripts/upstream_test.go`:
  - the script prints every name of the list: `TestUpstream`, the check that
    every image has a tag and a digest in `scripts/check-images`, and
    `TestStacksNameTheListsImages`, which stays;
  - refusals: rows in `TestProgramWrongArguments`, and one test of the command
    with a name that is there and one that is not;
  - any list, over generated lists: `TestUpstream`, which has the start of a
    name, a comment and words that are not names;
  - the program and the script agree: nothing is left to compare.

  Every end-to-end test of monitoring stays.

## Affected

### Binding

- **Commands.** `monitoring <environment> up | down | logs <service>|<LogQL>
  [logcli flags]`, with the behaviour above. `upstream <name>`, for scripts
  alone. No other command, flag, exit code, container name or label changes.
- **Unchanged about monitoring:** the project's name, its volumes, the
  variables `deploy/monitoring.yaml` reads, the label `nommie.config`, the ports,
  logcli running in the network namespace of Loki's container, and the images
  from `Dockerfile.upstream`.
- **`internal/deployer/docker` stays the one package that starts a process,**
  with no exception left: `syscall.Exec` goes.
- **`stack.Upstream` is the one reader of `Dockerfile.upstream`** in the program
  and in the scripts. `scripts/check-images` goes on checking how its `FROM`
  lines are written, as it does for every Dockerfile.
- **The program uses the standard library alone.**
- **The scripts that asked `deploy/scripts/upstream` ask the program:**
  `scripts/databases`, `scripts/scan-images`, `scripts/check-images`,
  `scripts/check-environments` and the `monitoring` job of
  `.github/workflows/ci.yml`. What each does when the image cannot be found does
  not change. In the CI job the step that pulls images comes after Go is set up
  and its cache restored, which `go tool` needs.
- **`scripts/databases` asks only in a command that runs Compose.** One run of
  the integration tests calls the script about six times, and `go tool` takes
  about 0.3 seconds. `cap`, `slug-pattern` and `run-prefix` need no image.
- **The deployer's image** meets criteria 16 to 19. The files copied into it are
  the ones copied today, less `deploy/scripts/`. The paths
  `/usr/local/bin/docker` and
  `/usr/local/libexec/docker/cli-plugins/docker-compose` stay:
  `deploy/trivyignore.yaml` names the second. The labels and the entry point
  stay.
- **`deploy/scripts/publish` stays,** in the front end's image alone.

### Suggested shape

- `internal/deployer/monitoring/monitoring.go`: a type that holds the
  environment's name, its stack's name, a small interface over Docker, the
  files as an `fs.FS` and the two writers, with `Up(ctx)`, `Down(ctx)` and
  `Logs(ctx, query, flags)`. Two small pure functions, the port of a name and
  the variables of `up` from the files, carry criteria 2 to 4. The configuration
  files and the service that reads each are one table.
- A hash is the first 12 hex digits of a SHA-256 over the SHA-256 of each file
  in turn, so that text moved from one file to the next changes it. Contents go
  to Compose as the file holds them, the last line end included. The comment
  about Linux's limit of 128 KiB for one variable moves with the code.
- `internal/deployer/docker/compose.go`: `ComposeUp`, `ComposeDown` (run in `/`,
  since Compose given no file looks for one in the working folder and above
  it), the ids of a project's containers, newest first, by the labels
  `com.docker.compose.project` and `com.docker.compose.service`, one
  container's status, health and service, and the end of a container's log,
  given 10 seconds. `invocation` gains the folder to run in and the signal that
  ends it, KILL when none is set. `logs` uses a new method: `RunTo` stays as it
  is, because `deploy.go` removes the container it leaves. The package comment
  says which commands end by TERM.
- `internal/deployer/deployer.go`: the special case at the top of `Main` goes.
  When the arguments begin `monitoring <x> logs`, those after the third are kept
  aside before `split` and added back to the words. `monitoring` is then an
  entry of `commands()` with `ofEnvironment`, and checks its own second word.
  The second special case, for flags before `monitoring`, goes too: `choose`
  refuses them.
- `internal/deployer/scripts.go`: `upstream`, over `c.readAll` and
  `stack.Upstream`.
- `internal/deployer/help.go`: what the script's header says that a person
  needs: the three commands, logs's arguments, Grafana's address, that volumes
  are kept, and that `down` and then `up` starts afresh.
- `.golangci.yml`: two `depguard` rules beside `deployer-commands`. One, strict,
  for `**/internal/deployer/monitoring/*.go` less tests, allows `$gostd`,
  `internal/deployer/docker` and `internal/deployer/stack`. The other, for
  `**/internal/deployer/*/*.go` less that package, denies
  `internal/deployer/monitoring`.
- `justfile`: `set positional-arguments`, with a comment that says why, and

  ```
  # Start, stop or read monitoring. Arguments pass through to the deployer's
  # monitoring: `just monitoring local up`.
  monitoring *args:
      @go -C deploy tool deployer monitoring "$@"
  ```

- `deploy/Dockerfile.deployer`:

  ```
  FROM docker:29.10.2-cli@sha256:... AS cli
  ARG COMMIT
  RUN test -n "$COMMIT" && printf '%s\n' "$COMMIT" >/built-from

  FROM gcr.io/distroless/static-debian13:nonroot@sha256:...
  ...
  COPY deploy /deploy
  COPY --from=binaries --chmod=755 deployer /deploy/deployer
  COPY --from=cli /built-from /deploy/built-from
  ...
  USER 0:0
  ```

  `deploy/Dockerfile.deployer.dockerignore` loses `!deploy/scripts/` and its
  comment.
- `internal/stagingcheck`: the two checks that run `test` and `find` in the
  deployer's image (`wantPollerFilesIn` in `deployerimage_release_test.go`,
  `wantNoSecretsIn` in `releasepublish_test.go`) read the file list of
  `docker create` and `docker export` instead, for every image they are given.
  The first also checks criterion 16.
- `internal/stagingcheck/monitoringhelpers_test.go`: `TestMain` compiles the
  program once into a temporary folder with `go build`, and `runMonitoringIn`
  starts it with the given `deploy/` as its working folder. `go -C` cannot serve
  the test that changes a copy of `deploy/`, which is outside the module.
  `listedImage` calls `stack.Upstream`.
- `internal/deployscripts`: `realScripts` holds `upstream` alone and goes, with
  the branch of `runWith` for scripts of `deploy/scripts/` if nothing uses it.
  `installScript` stays for `publish`. The trees that `check-images`,
  `check-environments` and `scan-images` are tested in need `installGo` on their
  `PATH`: a copy of the repository in a temporary folder is outside the module,
  so the real `go tool deployer` does not work there. `upstreamImage` reads the
  list through `stack.Upstream`.

### Documents and comments

- `docs/adr/0060-…`, `0074-…` and `0076-…`: amended as decided. In record 76 the
  bullet about monitoring's script, the clause "but for the step into
  monitoring's script", the consequence that begins "Until monitoring has moved"
  and the rejected "shell entry point for as long as one command is a script"
  go. The bullet on signals gains monitoring's exception, and the list of what
  other versions rely on is added. "An image with a shell" joins the rejected alternatives: it holds
  root on the host, and nothing in it runs a shell.
- `docs/monitoring.md`: how it is run from a checkout, with `just monitoring`,
  and through the image; the
  examples under "Reading logs" use the `deployer` function of
  `docs/operator-guide.md`; "Dashboards" names the new package in place of the
  script.
- `docs/architecture.md`: the row of `deployer` names `monitoring`, the row of
  `deployscripts` and the paragraph on `deploy/scripts/` name `publish` alone.
- `docs/testing.md`: where the unit tier's text says what the script tests run,
  if it no longer holds.
- `docs/open-work.md`: "The deployer as one Go program" goes whole, its
  condition on environments that poll with it. "Fewer tests" is then about the
  scripts that stay: the sentence on scripts that move goes, the count of lines
  is measured again, and the list of rules tested only in
  `internal/deployscripts` loses "those of monitoring's command", or names the
  test that is still the only one.
- Comments that name either script or bash: `deploy/Dockerfile.deployer`,
  `deploy/Dockerfile.upstream`, `deploy/monitoring.yaml`, `deploy/images.hcl`
  (the deployer's target), `scripts/staging`, `scripts/test`, `ci.yml`,
  `internal/deployer/{commands,scripts,deployer,help}.go`,
  `internal/deployer/stack/stack.go`, and the tests under
  `internal/stagingcheck` and `internal/deployscripts`.

## Open questions

None.

## Tasks

- [ ] Add what the package `docker` needs, the package `monitoring`, the
      commands `monitoring` and `upstream`, and the help.
- [ ] Add the recipe `monitoring` to the `justfile`, and check criterion 22 by
      hand with a query that holds a `|`.
- [ ] Move the callers of `deploy/scripts/upstream` to the program, the CI job
      included, and give the tests' trees the stand-in for `go`.
- [ ] Point `monitoring_test.go` at the program, changed only in how the command
      is started, and run it. Every case passes. `upstream_test.go` likewise,
      with the list on standard input.
- [ ] Have the test engineer write the unit tests from criteria 1 to 14.
      `docs/testing.md` asks for one test that each part of monitoring works,
      and in full for what guards the logs it holds: that `down` passes nothing
      that removes a volume, and refuses `--volumes`.
- [ ] Plant faults in that part, one at a time, and see each caught: `down`
      passing `--volumes`, and `down --volumes` accepted.
- [ ] Delete the tests listed under "Decisions", and both scripts.
- [ ] Add the two lint rules. See each fail on a planted import, then remove it.
- [ ] Change the image, its `.dockerignore` and the two checks of its files.
- [ ] Amend the three records, then the documents and comments above.
      `git grep -E 'scripts/(monitoring|upstream)'` finds nothing outside
      `plans/`.
- [ ] Run, in parallel where they do not share anything, `scripts/lint`,
      `scripts/test backend --unit`, `scripts/test backend --integration`
      (which `scripts/databases` serves), `scripts/vuln` and
      `scripts/generate --check`.
- [ ] Request the review and fix what it finds.
- [ ] Then the end-to-end tests, one after another, since there is one local
      staging: `scripts/test e2e`, `scripts/test e2e --monitoring`,
      `scripts/test e2e --publishing`, `scripts/test e2e --release`. The last
      three run in CI only after the merge, and this unit changes what they
      test. Each but `--publishing` resets local staging, its data included.
      `--release` goes last: it leaves a record that refuses other deploys until
      `scripts/staging reset`.
- [ ] Check criterion 11 by hand on local staging: stop
      `logs backend --tail` with Ctrl-C from a checkout, and with `docker stop`
      in the image, and see with `docker ps` that logcli's container is gone.
- [ ] Say in the unit's summary, and not in open work: soon after the first
      release that holds this unit, deploy public staging by hand
      (`up staging <version>`), or set `SITE_DEPLOYS` to `manual` before
      releasing and deploy by hand after; then `resume staging`. The old poller,
      meeting an image without `cat`, should fail without deploying, which is
      untested. Staging's data need not be deleted.

## Notes

