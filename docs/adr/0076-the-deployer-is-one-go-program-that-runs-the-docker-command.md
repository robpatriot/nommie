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
  the registry says of an image, and which outside image a name stands for.
  Each is written in Go alone.
- The image holds the program, the `docker` command with Compose, the files a
  deploy or monitoring reads, and no shell. Its base is the backend's, with the
  user set to root, which the Docker socket needs.
- It runs the `docker` command and reads its JSON, in
  `internal/deployer/docker`, the one package that starts a process.
  What may be absent is listed, so that "not there" is never taken from a
  lookup that failed.
- It uses the standard library alone, so it compiles with no module
  downloaded, in a job that sets up Go and nothing else. `scripts/lint` checks
  this and the rule above.
- Scripts in a checkout, which holds the source and no binary, run
  `go tool deployer`. A deploy runs in the image alone. Monitoring runs from a
  checkout too, with `go -C deploy tool deployer monitoring`
  (`just monitoring`), so that a changed configuration file is tried without
  building an image.
- The program ends with 1 on a fault of its own. Go's code for a panic is 2,
  which a poller reads as a version from before the check (record 51).
- A signal ends a question to Docker, a pull and a version's check, and never
  a change, which finishes before the lock is released. The record of an
  automatic deploy and its start are one change. Monitoring's commands, which
  hold no lock, are the exception: a signal ends them, and so does the terminal
  closing. Compose is sent TERM, and killed if it does not end within 10
  seconds. The `docker run` of `logs` is killed at once and its container, which
  only reads, removed by name: a signal passed on to it would be lost while it
  is being made, and leave it running.
- What a deployer or a poller of another version relies on does not change:
  - the commands and flags of the deployer, and the exit codes of `check`;
  - the variables passed with `-e`;
  - that a stop signal ends a deploy, which then releases its lock;
  - the name of the lock and its form, `<UTC time> <what took it>`;
  - the names and contents of the stored values and of the two records of
    deploys;
  - the names of containers, and every `nommie.` label.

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
- **An image with a shell.** It holds root on the host, and nothing in it runs
  a shell.
- **`scratch` as the image's base.** The certificates and `/tmp` would have to
  be put together by hand.
- **Monitoring's commands running to their end whatever the signal,** as a
  deploy's changes do. That protects the lock, which they do not hold, and
  Ctrl-C would do nothing for up to three minutes.
- **A command that deploys a tag given to it.** A deployer deploys the commit
  its image was built from, and no other.

## Consequences
- A decision is a function from facts to an answer, tested without a process.
- `scripts/staging`, `scripts/databases`, `scripts/lint`, the build, and the CI
  jobs that publish, release and scan images need Go. The first use
  after a change compiles the program: about 12 seconds with no cache.
- A deploy cannot be run from a checkout. Changing how one works means
  building the deployer's image again.
- Nothing can be looked at from inside the deployer's container. Its files are
  read with `docker cp` or `docker export`.
