# The deployer's program, and its first five commands

Step 2 of "The deployer as one Go program" in `docs/open-work.md`. That
section holds the end state and what must not change; both bind this unit, but
for two exceptions: rules that stay in bash until step 4 (see Decisions), and
the text a lock records (see the same section).

## Goal

The deployer's image gains one Go program. It answers `status`, `check`,
`values`, `resume` and `unlock`, and holds the rules those commands share
with the scripts that are left. The scripts it replaces are deleted, and each
script that needs one of its rules asks the program. An operator and a poller
of another version see the same commands, exit codes and output as before,
but for the changes listed under Decisions.

## Acceptance criteria

"The program" is the compiled `cmd/deployer`. `<env>` is an environment's
name. Each criterion holds for the command as the image runs it.

**The interface**

1. In the deployer's image, `status`, `check`, `values <env> show|set`,
   `resume` and `unlock` take the arguments they took and end with the exit
   codes they had. A wrong number of arguments, an unknown command or an
   environment's name that is not `^[a-z][a-z0-9-]*$` ends with 2 and calls
   Docker for nothing.
2. A fault in the program itself (a panic) ends with 1, never 2. Go's own
   code for a panic is 2, which a poller reads as "this version has no check"
   and answers by deploying without one.
3. `INT` ends a command with 130 and `TERM` with 143, as process 1 of a
   container too. A command that holds the lock releases it first. A
   call that changes something in Docker is never cut off by the signal.

**`check`**

4. With every value good and every secret there: exit 0, nothing on standard
   output.
5. Otherwise exit 3, with one line for each fault: a value's (see 9), `no
   values are stored`, or `the secret <name> is missing`. The secrets are
   looked at even when no values are stored. The names of secrets come from the
   top-level `secrets:` of `postgres`, `stack`, `migrate` and `publish`, each
   as `<file>.yaml` and `<file>.public.yaml` where the file exists.
6. When the configs, the values or the secrets cannot be read: exit 1,
   nothing on standard output, a reason on standard error.
7. `check local` ends with 2.
8. No stored value appears on standard output or standard error, whatever is
   wrong. The command takes no lock, waits for none and changes nothing.

**The rules for stored values**

9. The faults of a set of stored values, and only these: a variable of
   `deploy/public.env.example` that is missing; one that is empty, other than
   `SITE_ALLOWED_EMAILS`, and other than `SITE_DNS_ZONE` unless
   `SITE_DNS_RECORD` is `dynamic`; `SITE_DEPLOYS` other than `poll` or
   `manual`; `SITE_ACCEPTS` other than `candidates` or `releases`;
   `SITE_DNS_RECORD` other than `dynamic` or `manual`; `SITE_POLL_INTERVAL` or
   `SITE_BACKENDS` not `^[1-9][0-9]*$`; `SITE_HOST` not a DNS name;
   `SITE_DNS_ZONE` not a DNS name of two parts or more; `SITE_HOST` neither
   the zone nor a name in it, asked only when both are DNS names. A part of a
   DNS name is 1 to 63 ASCII letters, digits or hyphens, beginning and ending with a
   letter or digit. A variable the example does not list is ignored. Of a
   variable stored twice, the last counts.
10. Each fault has two texts, those of today: one that may quote the value, for
    a deploy's log, and one that never does, for `check`.
11. `values set` refuses, besides these, a line that is not blank, a comment
    beginning `#`, or `NAME=value` with no space around the first `=`; a name
    the example does not list; and a value holding a quote or a carriage
    return. Each line is judged for its form, an empty value and a quote, so
    a faulty line is refused though a later one of the same name is good; the
    other rules look at the last. It reports the faults
    `deploy/scripts/values` reports at commit `08add56`, with the line's number
    where that gives one: a quoted host or zone has the quote's fault alone,
    and a quoted word or number has both. It ends with 1 and leaves what was
    stored.
12. `values show` prints exactly the bytes `values set` read, a missing final
    newline included. Nothing in a value is run or expanded.
13. However `values set` ends short of being killed outright, the new values or
    the ones before are stored, never neither. If storing the new ones fails,
    the ones before are put back and it ends with 1.
14. `values` for `local` ends with 1 and calls Docker for nothing.

**The lock, and `resume`**

15. The lock is the config `nommie-<env>_deploy-lock` holding `<UTC time>
    <what took it>`. While it is held, `resume`, `values set` and the scripts
    that take it are refused with 1; the message says it is busy, what holds
    it, since when, and how to clear it.
16. A lock that cannot be taken for another reason, such as no swarm, is
    reported with Docker's message and not as busy.
17. A lock is released only by its own id: a command that was refused, or
    whose lock was cleared and taken again, never removes another's.
18. `unlock` removes the lock whoever took it, and says what it recorded. With
    none it says so and ends with 0. When Docker cannot be asked it ends with 1.
19. `resume` sets the backend service's label `nommie.started-by` to
    `automatic` and removes `nommie.held-for`, in one update that replaces no
    task. It then releases the lock, and only then clears the three `held_`
    columns of `deploy_report`, giving up after 10 seconds; a failure there is
    logged and the exit code stays 0. With no backend service it ends with 1
    and changes nothing.

**`status`**

20. It prints the lines, in the order and with the values, that the head of
    `deploy/scripts/status` describes at commit `08add56`, and nothing else on
    standard output. It ends with 0 whatever Docker, Postgres or the registry
    could not say: each such value is `unknown`, and no other line suffers.
21. `SITE_ALLOWED_EMAILS` is shown as a number of entries with those a change
    adds and removes, never as the list.
22. The registry is given 15 seconds in all, or `REGISTRY_TIMEOUT`, and each
    of the two questions about the schema record 5 seconds.
23. It takes no lock and changes nothing.

**The other rules**

24. A version is `^v[1-9][0-9]{3}\.([1-9]|1[0-2])\.[1-9][0-9]*(-rc\.[1-9][0-9]*)?$`.
    Versions are ordered by year, month and count as numbers of any length; a
    full version is above its candidates, and those are ordered by number.
25. The list of a registry's tags is whole or absent. It is read page by page
    with the token rules at the head of `deploy/scripts/list-tags` at commit
    `08add56`: a redirect is not followed, a next page at another address is
    refused, and credentials go only to an address asked over `https`, or over
    `http` for a registry on `localhost` or `127.0.0.1`.
26. Whether a schema serves the backends that run on it is decided, and worded,
    as `deploy/scripts/serves` does at commit `08add56`.

**The scripts and the image**

27. No file names the path of a deleted script, `deploy/scripts/<name>`, and no
    script runs or sources one as `scripts/<name>`, other than
    `internal/storage/migrations/0001_initial.sql` (see Binding). `git grep`
    shows it. The bare names stay free: several are the program's commands.
28. `scripts/staging down` and `reset` hold the deploy lock from their start to
    their end, and release it on a stop signal.
29. `scripts/publish-version` refuses a name that is not a version with 2, in
    the release workflow as on a developer's machine.
30. `/deploy/built-from` is still read by running `cat` in the image.
31. `scripts/lint` fails when a package under `internal/deployer` other than
    `internal/deployer/docker` imports `os/exec`, or when `cmd/deployer` or any package
    there imports anything but the standard library and `internal/deployer`.
    Test files are exempt from both, as in that file's other strict rules.

## Decisions

- **One program that runs the `docker` command. ADR** (a new record; the next
  number is 76). The end state in `docs/open-work.md` gives the decision, the
  reasons and the alternatives. Record what this unit built, and that the
  poller and `deploy` follow.
- **A script runs the program directly.** Those of `deploy/scripts` run in the
  image and call `./deployer`; those of `scripts/` run in a checkout, which
  holds the source and no binary, and call `go tool deployer`.
  - One script that picks between the two is rejected: only
    `deploy/scripts/deploy` ran in both places, and none of its three uses from
    a checkout needs it to (see Binding).
  - `go run` is rejected: measured with Go 1.27.5, it turns every exit code but
    0 into 1, and a `TERM` ends it while the program runs on. `go tool` passes
    on both the code and the signals, keeps the compiled program, and answers
    in about 0.1 s once built.
  - A binary built into the checkout is rejected: it can be out of date.
  - Running the program from the commit's published image is rejected: the
    check of a version's name would need a registry and a pull.
- **The program uses the standard library alone.** It then compiles with no
  module downloaded (measured, with an empty module cache and no proxy), so the
  release workflow needs Go and nothing else. A cold build took 12 s.
- **The release workflow sets up Go, with no cache.** `scripts/publish-version`
  asks the program whether the tag's name is a version. The step is the one the
  jobs of `ci.yml` use, `cache: false` included.
  - Leaving the check out of that workflow is rejected: images would be
    published under a mistyped name, and nobody told.
  - Restoring the cache that `staging-build` saves on `main` is rejected: it
    holds every module and `sqlc`, which this job does not need, and
    downloading it may take as long as the compile it saves.
- **`scripts/staging` takes and releases the lock through the program,**
  `lock take` and `lock release`, as `deploy` and `poll` do.
  - The lock taken by the deployer's own `down` is rejected: `reset` goes on to
    remove the volumes and secrets after it.
  - A `reset` command in the program is rejected: the image that runs
    production would hold a command that deletes an environment's data.
- **What moves besides the five commands** is every rule they share with a
  script, or whose data they read or write: a version's form and order, the list of tags, the rules for values
  and DNS names, the lock, the schema record with its form, the verdict on a
  schema (`serves`), and the write of a hold. What stays in
  bash until the step that moves its script is an exception to "each rule is
  written once, in Go, at the end of every step":
  - `ask-registry`, which `pull-images` and three scripts of `scripts/` ask. Its
    rule for tokens is in two places today and stays in two until step 4.
  - The plain lookups of `environment-state`, each one `docker` call, with the
    names of configs and labels. The tests run them and the program against one
    stand-in for Docker, so a name that differs fails.
  - The remaining scripts' checks of their own arguments.
- **`status` and `check` read the names of secrets by one rule,** that of
  criterion 5, with `<file>.local.yaml` for `local`. `status` read only
  `postgres.yaml` and `stack.yaml`. The result is the same today. `status` keeps
  the order of first appearance and `check` sorts.
- **What an operator sees change,** besides that:
  - Messages name the deployer's command (`unlock staging`, `resume`, `values
    set`) instead of a deleted script's path. Scripts that stay keep theirs.
  - The text a lock records of what took it becomes the deployer's command:
    `resume`, `values set` and `down`, in place of a script's path. A deploy,
    the poller and `scripts/staging` record what they do now. This is an
    exception to "the contents of the lock must not change": the config's
    name and the form `<UTC time> <what>` stay, and every version only prints
    the text. Keeping the paths is rejected: they would name files that are
    gone.
  - When Docker cannot be asked, `resume` and `values` say that, and not that
    the stack or the values are not there. The exit code stays 1.
  - Releasing a lock that Docker did not remove is said on standard error. The
    exit code stays 0. It was silent.
- **Records 45, 48, 49, 50, 51, 52, 58 and 67: ADR, amends each.** Names of deleted
  scripts change in each; record 48 gains that the image holds the program; and
  record 50 no longer says that `deploy/scripts/deploy` runs on the host. Its
  rejected alternative "The run lock in `deploy/scripts/deploy` too" keeps the
  reason that the deployer's container does not see the host's file, and its
  consequence on a deploy during an end-to-end run names the deployer alone.
  `scripts/check-doc-paths` fails while a record names a deleted file.

## Affected

### Binding

- **Deleted from `deploy/scripts/`:** `status`, `check`, `values`, `lock`,
  `resume`, `check-version`, `highest-version`, `list-tags`, `serves`,
  `stored-values`, `dns-names`. From `environment-state`: `image_record`,
  `schema_record`, `record_form`, `write_hold`, `store_hold`, `clear_hold`.
- **Added:** `cmd/deployer`, and `internal/deployer` with its packages.
- **The image:** the program is `/deploy/deployer`. The entry point stays the
  script `deploy/scripts/deployer`, which passes the five commands on to
  `./deployer` with `exec` and keeps its `--help`. The base image, `bash`, `curl` and
  `/deploy/built-from` stay.
- **The program works in the current folder.** The five commands and
  `stored-values` read `public.env.example`, `registry` and the stack files
  there. The image's working folder is `/deploy`, and each script of
  `deploy/scripts` that asks the program goes to the folder above its own
  first, as now. What `scripts/` asks (`version`, `lock`) reads no file, so
  it is asked from the repository's top folder.
- **`deploy/scripts/deploy` runs in the image alone.** Nothing is built to let it
  run from a checkout, where there is no `./deployer`: taking the lock fails,
  with nothing changed. Its three uses from a checkout go:
  - `docs/operator-guide.md`, "Deploy images built elsewhere", on the host
    itself: the `docker run` command of its last step, without `ssh`, and with
    `$(cat deploy/registry)` for `$registry`, which is set only later. "Before
    you start" then says that a checkout's scripts serve local staging and, in
    an emergency, build the images.
  - `docs/test-speed.md`, "A changed deploy without a rebuild": deleted. The
    images are built again instead.
  - `internal/stagingcheck/values_test.go`: it runs the deployer's image, as
    the tests beside it do, with `values check set` and `show`, and
    `up check --images-on-host` for the refused deploy. No other test shows a
    deploy refused for a missing secret, so that part stays.

  `docs/deployment.md`, on the run lock, names the deployer alone.
- **Its commands for scripts,** which the deployer's `--help` does not list. Each
  ends with 2 on a usage error:

  | Command | Answer |
  |---|---|
  | `version check <name>` | 0, or 1 with the message of `check-version`, beginning `version:` |
  | `version highest candidates\|releases [--all]` | as `highest-version`: names on standard input, one a line |
  | `tags <registry>/<name>` | as `list-tags`: the tags; or 1, with `denied` or `unknown` alone on the first line of standard error. Reads `LIST_TAGS_PAGE`, `REGISTRY_USER`, `REGISTRY_PASSWORD` |
  | `lock take <env> <what>` | the lock's id alone, or 1 |
  | `lock release <env> <id>` | 0 |
  | `stored-values <env>` | 0 with `NAME=value` for each variable of the example, in its order; 3 with the faults that may quote a value, one a line, on standard output; 1 when none are stored or Docker cannot be asked |
  | `dns-label <host> <zone>` | the label, `@` for the zone itself; 1 when the host is not in the zone |
  | `image-record <image> <tag>` | the record in the image's labels, or nothing when it has none that is whole; 0 |
  | `schema-record <env>` | the record, or nothing when there is none; 1 with one line of reason. 10 seconds for each question |
  | `serves <env> <running> <target> <stored>` | as `serves`: 0 or 1 |
  | `store-hold <env> <version> <reason>` | 0, or 1 with one line of reason |

- **`lock take` and `lock release` ignore `INT` and `TERM`.** The script that
  asks has the trap, and releases the lock once it knows the id. A take that ended early could leave a
  lock nobody knows the id of.
- **`deploy` sets the `SITE_` variables from `stored-values`,** after unsetting
  every `SITE_` variable it was started with, as now. Its message on faults
  stays, but for the name of the command.
- **Do not edit `internal/storage/migrations/0001_initial.sql`,** though comments in it name
  `deploy/scripts/status` and `deploy/scripts/serves`. `scripts/schema-record` compares the file byte by
  byte: once a version is tagged with it, an edited comment makes the next
  build serve no earlier version. They are put right when the file next
  changes for another reason. "Comments count in the check of the first
  migration" in `docs/open-work.md` gains, without the paths, that comments
  there name the deployer's old scripts.
- **Comments that name a deleted script** are changed wherever they stand,
  among them `proto/nommie/v1/admin.proto`, after which `scripts/generate` runs.
- **No behaviour of `deploy`, `poll`, `down`, `monitoring` or `publish` changes**
  beyond where a rule is asked and the wording above.

### Suggested shape

Packages, each with a comment that carries over what its script's head says of
reasons and traps:

| Package | Holds |
|---|---|
| `cmd/deployer` | `main`: calls `deployer.Main` with the arguments, the environment and the three streams, and exits with its code |
| `internal/deployer` | `Main`: the commands, their arguments, the exit codes, signals, and the recovery that makes a panic 1. The only reader of the environment |
| `internal/deployer/docker` | Runs `docker`. One method for each question or change, answers as Go values, `found bool` apart from the error |
| `internal/deployer/registry` | The list of tags, over `net/http` |
| `internal/deployer/version` | Parse, compare, highest. Pure |
| `internal/deployer/values` | The rules of criteria 9 to 11, the reading of the example, the DNS label. Pure |
| `internal/deployer/schema` | The record's form, the reading of a line, the verdict. Pure |
| `internal/deployer/environment` | The names of an environment's configs, services and labels; the lock, the stored values, the hold, the schema record |
| `internal/deployer/status` | Gathers the facts, then a pure function makes the lines from them |

- `docker` starts each command in a process group of its own
  (`SysProcAttr.Setpgid`), so Ctrl-C reaches the program and not the call in
  hand. A question uses the command's context; a change uses
  `context.WithoutCancel`, so that it ends before the lock is released.
- `docker <kind> inspect --format '{{json .}}'` gives the facts of a service or
  a container in one call. A config's `Spec.Data` is base64, which decodes into
  a `[]byte` by itself. What may be absent is listed with a filter and compared
  in full, since the filter matches a prefix.
- The registry's client has `CheckRedirect` returning `http.ErrUseLastResponse`
  and 30 seconds for each request. `http.ProxyFromEnvironment` stands for what
  `curl` did with a proxy.
- The backend reads the allowlist with `auth.ParseAllowlist`, which `status`
  cannot use: that package imports more than the standard library. `status`
  trims and lower-cases entries itself, as the script does.
- `go.mod` gains `tool github.com/robpatriot/nommie/cmd/deployer`.
- `scripts/build-images` compiles it for the `deployer` target into
  `$binaries/deployer/`; `deploy/images.hcl` passes that as the context
  `binaries`, and `deploy/Dockerfile.deployer` copies it after the `deploy` folder with
  `--chmod=755`, as `deploy/Dockerfile.backend` does.
- **How the tests of `internal/deployscripts` run the program:** `TestMain` runs
  `deployer.Main` and exits when the test binary was started under the name
  `deployer`, before it parses flags. A stage links `deploy/deployer` to
  `os.Executable()`. For the scripts of `scripts/`, a stand-in for `go` on the
  `PATH` runs that link when asked for `tool deployer`, in the caller's folder,
  as `goEnvironment` in `checkremovals_test.go` already stands in for
  `go tool sqlc`. The tests then depend on
  the program's packages, so Go's test cache sees a change to them, and nothing
  is compiled during a test. `installScript` for a deleted script becomes that
  link, and `stage.run` maps a deleted script's name to its command, which
  leaves most tests as they are.
- The stand-in for `docker` in `fakedocker_test.go` learns the JSON the program
  asks for, from the state it already keeps. Its settings stay.
- Tests that put a stand-in where `scripts/status` was
  (`deployerpoll_test.go`, `deployreportstdin_test.go`) put one at
  `deploy/deployer` that answers `status` and passes everything else to the
  test binary.
- In `internal/stagingcheck`, `values_test.go` gives `docker run` the values with
  `--interactive`. `listtags_release_test.go` calls the `registry` package
  directly. `newPubRepo` in `releasepublish_test.go` copies `cmd/deployer` and
  `internal/deployer` beside the scripts it copies, with a `go.mod` of the
  module, the Go version and the `tool` line: `go tool` then runs with nothing
  downloaded (measured with a small program). `wantPollerFilesIn` in
  `deployerimage_release_test.go` looks for `/deploy/deployer`,
  `/deploy/scripts/poll` and `/deploy/scripts/environment-state`. `hold_test.go`
  expects the busy message to name `unlock local` alone.
- `Main` hands its table of commands to an unexported function that runs one
  and turns a panic into 1. The test of a panic gives that function a command
  that panics, so it sits inside the package and the lead session writes it.

### Files that change besides

`.golangci.yml` (criterion 31), `.github/workflows/release.yml`,
`scripts/{staging,publish-version,schema-record,check-removals,fetch-release-tag,build-images,staging-run-lock}`,
`deploy/scripts/{deploy,poll,deployer,down,environment-state}` where they ask
or name what is gone, comments in `deploy/*.yaml`, `deploy/public.env.example`,
`deploy/dynamic-dns.dynamic` and the Dockerfiles, `internal/storage/admin.go`,
`web/src/admin/DeploysPage.tsx`, and in `docs/`: `architecture.md`,
`deployment.md`, `testing.md` (how the script tests run the program),
`operator-guide.md` where it names a script and in "Deploy images built
elsewhere", `test-speed.md`, and `open-work.md`.

### The tests, and what goes

First every test below runs the program and passes. Only then are unit tests
written and the rest deleted. This is the agreed list.
Protection given up goes in the pull request's description.

| Tests today | What stays, and where | What goes |
|---|---|---|
| `highestversion_test.go` | `version`: the form with its near misses, the order as one property and the examples | That two scripts agree on the form; usage |
| `listtags_test.go` | `registry`: all pages or nothing, the token with and without credentials, an address for tokens that is not `https` refused, `denied` and `unknown` told apart | The default page size, usage, quoting for `curl` |
| `serves_test.go` | `schema`: every case and the property | That it is a script |
| `check_test.go` | `values`: a table of every fault with its two texts. Through the program: exit codes 0, 1, 2 and 3, a missing secret of each stack file, that it only looks, and the property that no value is quoted | The same faults again through the deployer; the seventeen faults through a deploy, but for "host outside the zone", whose message quotes two values |
| `values_test.go`, `dnsrecord_values_test.go`, `sitehost_test.go`, the parts of `pollervalues_test.go` and `backends_test.go` on values | `values`: what `set` refuses and accepts, as tables. Through the program: `show` after `set` is exact (the property), a refused `set` leaves what was stored, nothing in a value is run, a deploy reads only stored values | Every fault again through `set` and again through a deploy; usage |
| `lock_test.go` | Through the program: all but the usage test, since a wrong lock leaves a deployment hard to recover | Usage |
| `resume_test.go`, `hold_test.go` | Through the program: the label, the refusal with no stack (no other test has it), the hold lifted and the columns cleared, `resume` when "psql does not answer", which alone meets the limit of 10 seconds. The other tests of `hold_test.go` stay whole, the poller's hold with its four failed writes among them | `resume` with the other three failed writes; usage |
| `status_test.go`, `status_settings_test.go`, `status_schema_test.go`, `status_lastdeployed_test.go`, `dnsrecord_status_test.go` | `status`: one table of facts to lines, the allowlist's row, the value in effect. Through the program: one whole output for a public environment and one for `local`, one with Docker not answering, one with the registry not answering, that it only looks, that the list of emails is never shown, and that `stack.public.yaml` keeps the form it reads | Running the program for each case: every case becomes a row of the table, but for "a registry with a port and a path", "one missing" of the secrets and "a record of a candidate", which repeat a row beside them. The tests of the order of rows and of `local` become the two whole outputs |

New, since nothing tests it today: `values set` whose second write fails puts
the values before back (criterion 13), and a panic ends with 1 (criterion 2).
One table of wrong arguments for every command (criterion 1) replaces the usage
tests listed as going.

## Open questions

None.

## Tasks

- [ ] The packages `version`, `values`, `schema` and `registry`.
- [ ] `docker` and `environment`; then the commands, `status` last; `Main` and
      `cmd/deployer`; the `tool` line in `go.mod`.
- [ ] Each script asks the program; the scripts and functions listed are
      deleted.
- [ ] The tests of `internal/deployscripts` run the program, and pass before
      any is deleted.
- [ ] The image: `scripts/build-images`, `deploy/images.hcl`,
      `deploy/Dockerfile.deployer`.
- [ ] `.github/workflows/release.yml` sets up Go. `.golangci.yml` has the rule
      of criterion 31, seen to fail on a planted import.
- [ ] Unit tests and the new tests, by the `test-engineer`; then the tests agreed to go.
- [ ] `internal/stagingcheck` and its release tests.
- [ ] Comments, `scripts/generate`, the documents, the new record and the eight
      amended ones. `docs/open-work.md`: step 2 and its open points go, and
      what must not change of the lock is its name and form, not its text;
      step 4 loses its open point, which this unit settles, says that `ask-registry`'s token rule joins the `registry`
      package, and gains the open point that `scripts/publish-images` and
      `scripts/scan-images` ask it in jobs that do not set up Go.
- [ ] `scripts/lint`, `scripts/test`, `scripts/vuln`, `scripts/generate
      --check`; then `scripts/test e2e` once, since `deploy/` changes, and
      `scripts/test e2e --release` and `--publishing`, since both change and CI
      runs them only on `main`.

## Notes
