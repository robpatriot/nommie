# 76. The deployer is one Go program that runs the `docker` command

Status: accepted, on 2026-12-30; amended on 2026-12-31

## Context
What runs in the deployer's image was a set of bash scripts. They hold
decisions, such as whether a version may be deployed or a stored value is
good, which bash makes hard to change and slow to test. Some rules were
written twice. Scripts outside the image, in `scripts/`, need the same rules.

## Decision
- The deployer is one program, `cmd/deployer`, at `/deploy/deployer` in its
  image, and the image's entry point. It answers every command, and holds the
  rules that scripts ask of it: a version's form and order, the lock, and what
  the registry says of an image. Each is written in Go alone.
- `monitoring` is the one command that is still a script,
  `deploy/scripts/monitoring`. The program replaces itself with it, so that a
  signal reaches it, and passes every argument on unread.
- It runs the `docker` command and reads its JSON, in
  `internal/deployer/docker`, the one package that starts a process,
  but for the step into monitoring's script.
  What may be absent is listed, so that "not there" is never taken from a
  lookup that failed.
- It uses the standard library alone, so it compiles with no module
  downloaded, in a job that sets up Go and nothing else. `scripts/lint` checks
  this and the rule above.
- Scripts in a checkout, which holds the source and no binary, run
  `go tool deployer`. A deploy runs in the image alone.
- The program ends with 1 on a fault of its own. Go's code for a panic is 2,
  which a poller reads as a version from before the check (record 51).
- A signal ends a question to Docker, a pull and a version's check, and never
  a change, which finishes before the lock is released. The record of an
  automatic deploy and its start are one change.

## Alternatives rejected
- **Docker's Go library.** It has no `docker stack deploy`, so the command
  would be needed beside it, and two ways to reach Docker could differ.
- **`go run` for the scripts of a checkout.** It turns every exit code but 0
  into 1, and a stop signal ends it while the program runs on.
- **A binary built into the checkout.** It can be out of date.
- **Running the program from the commit's published image.** Checking a
  version's name would need a registry and a pull.
- **One script that picks between the image's binary and `go tool`.** No script
  needs to run in both places.
- **A `reset` command in the program.** The image that runs production would
  hold a command that deletes an environment's data.

- **A shell entry point for as long as one command is a script.** It would
  read the arguments a second time, by rules of its own.
- **A command that deploys a tag given to it.** A deployer deploys the commit
  its image was built from, and no other.

## Consequences
- A decision is a function from facts to an answer, tested without a process.
- `scripts/staging`, the build, and the CI jobs that publish, release and scan
  images need Go. The first use
  after a change compiles the program: about 12 seconds with no cache.
- A deploy cannot be run from a checkout. Changing how one works means
  building the deployer's image again.
- Until monitoring has moved, the image holds bash, and the list of outside
  images is read in both languages: `deploy/scripts/upstream` serves
  monitoring, in the image and in a checkout alike.
