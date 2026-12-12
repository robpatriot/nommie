# `just dev`: one command that runs development

## Goal

Development needs three programs running side by side: the server, the fake
identity provider and the front-end dev server, after Postgres is up and
the schema applied. Today each is started by hand in its own terminal. This
unit adds `just dev`, which does all of it in one terminal, in the
foreground, and stops all of it together.

It is the first of two units that make up the back end's ninth pull
request. The staging stack with Caddy is the second, and nothing here
touches Docker images, Caddy or CI.

## Acceptance criteria

No automated test covers this unit: it is a shell script that manages
processes, and its behaviour is shown by the named checks below, run by
hand in the main checkout with `.env` copied from `.env.example`. "The
three ports" are those of `LISTEN_ADDR`, `OIDC_ISSUER_URL` and
`PUBLIC_URL` (8080, 8081 and 5173 in the main checkout). A port is free
when `ss -ltn` shows nothing listening on it.

1. **It starts everything.** With Postgres stopped (`just db-down`) and the
   three ports free, `just dev` starts Postgres, applies the schema and
   starts the three programs. Within a minute
   `curl -s -o /dev/null -w '%{http_code}' http://localhost:5173/` prints
   `200`, and the sign-in by `curl` in `docs/sign-in.md`, "Signing in
   without Google", leaves a session cookie in the jar.
2. **Each line names its source.** Every line the three programs print
   starts with a label of the same width, `server`, `idp` or `web`, and a
   separator. The server's lines are in the readable form of
   `scripts/pretty-logs`, not raw JSON.
3. **Ctrl-C stops everything.** Pressing Ctrl-C once in the terminal ends
   `just dev` within 15 seconds with exit status 0. The three ports are
   then free and Postgres is left running. Nothing printed after the
   Ctrl-C is an error from `just` about a recipe (`error: Recipe ...`),
   whether from the outer `just dev` or, behind a label, from a `just`
   that `scripts/dev` started.
4. **`SIGTERM` does the same.** `kill -TERM` of the `scripts/dev` process
   gives the result of criterion 3, except that the exit status is not
   required to be 0.
5. **One program ending ends them all.** With `just dev` running, killing
   the process that listens on the server's port stops the other two. `just
   dev` prints a line naming `server` as the program that ended, exits
   with a status other than 0, and the three ports are free. The same
   holds for the process on each of the other two ports.
6. **A program that cannot start ends them all.** With something already
   listening on the server's port, `just dev` ends as in criterion 5 and
   the other two ports are free afterwards. The process that held the port
   beforehand is untouched.
7. **A failed migration starts nothing.** If `just migrate` fails, `just
   dev` stops there with its error and none of the three programs starts.
8. **A real identity provider is not replaced.** With `OIDC_ISSUER_URL` set
   to an `https` address, `just dev` prints one line saying that the fake
   identity provider is not started, starts the other two, and criteria 3
   and 5 still hold for them.
9. **A worktree keeps its own ports.** In a worktree made by
   `scripts/worktree new`, `just dev` listens on the main checkout's ports
   plus that worktree's offset, added once, and uses the worktree's own
   development database. It runs at the same time as `just dev` in the
   main checkout. Stopping one leaves the other's ports listening.
10. **Colour follows the terminal.** Run in a terminal, the server's log
    levels are coloured as they are under `just run`. With output
    redirected to a file, or with `NO_COLOR` set, the output holds no
    escape sequences.
11. **The single commands still work.** `just run`, `just fakeidp` and
    `just run-web` behave as before when run alone: Ctrl-C on `just run`
    still ends the server and frees its port.
12. `scripts/lint` passes.

## Decisions

- **A shell script, `scripts/dev`, runs the processes; no process manager
  is added.** A task with real logic is a script and `just` only calls it.
  The job is three long-running programs with no restarts and no order
  among them. Rejected: `overmind` or `process-compose`, tidier but one
  more tool to pin, check and install on every machine and in cloud
  sessions, when the restarting they add is not wanted (Vite reloads
  itself, and the server is restarted by hand); `concurrently` from npm,
  which would make the back end's command depend on the front end's
  packages being installed.
- **`scripts/dev` starts the three programs through their existing
  recipes:** `just run`, `just fakeidp` and `just run-web`. Each command
  then has one definition, and the recipe for the fake identity provider
  keeps the logic that takes its address from `OIDC_ISSUER_URL`. `just`
  does not replace variables already in the environment when it loads
  `.env`, and `scripts/dev-env` does not move settings a second time, so
  the nested calls see the checkout's own settings. Rejected as the first
  choice: repeating the three command lines in the script.
  - The one case where that is done instead: if an inner `just` prints an
    error about its recipe when it is stopped, which criterion 3 forbids,
    `scripts/dev` runs the commands themselves. The server's and the dev
    server's are one line each and are repeated. The logic of the
    `fakeidp` recipe moves, unchanged in behaviour, to a new
    `scripts/fakeidp`, which that recipe and `scripts/dev` both call.
    Record in "Notes" which of the two was built.
- **The `dev` recipe depends on `migrate`, then runs `scripts/dev` through
  `scripts/dev-env`.** `migrate` already starts Postgres, creates the
  development database if it is missing and applies the schema. It never
  resets a database: after a change to the schema file `just db-reset` is
  still run by hand, because it loses data.
- **The fake identity provider is started only when `OIDC_ISSUER_URL` is
  plain `http` on this machine** (`localhost` or a loopback address, the
  test `scripts/dev-env` makes). Otherwise `scripts/dev` says in one line
  that it is not started. Started against any other address it would
  refuse and end, and by the next decision that would end everything.
- **When one program ends, all end.** A server that has crashed must not
  hide behind a page that still loads. `scripts/dev` names the program
  that ended first and exits with a status other than 0. Rejected:
  restarting it, which hides a crash loop and is what a process manager
  would be for.
- **A stop that was asked for is not a failure.** After Ctrl-C the exit
  status is 0, so `just` prints no error about the recipe.
- **Each program runs in a process group of its own, with its standard
  input from `/dev/null`, and is stopped by `SIGTERM` to the whole
  group.** Three facts force this:
  - `go run` starts the real program as a child and does not pass
    `SIGTERM` on to it, so a signal to the one process would leave the
    server listening.
  - A command a non-interactive bash starts in the background has `SIGINT`
    ignored, so the terminal's Ctrl-C cannot be relied on to reach the
    programs. `scripts/dev` traps `INT` and `TERM` itself and sends
    `SIGTERM` to each group.
  - A background program that reads the terminal is stopped by the
    system. The Vite dev server reads keys from a terminal when it has
    one.

  How the group is made is the implementer's choice between bash's job
  control (`set -m`) and `setsid`: both are present on every machine the
  work runs on, and the criteria show whichever is used.
- **A group that has not ended 12 seconds after `SIGTERM` is sent
  `SIGKILL`.** The server's graceful shutdown takes up to ten seconds, and
  criterion 3 allows 15 in all.
  `scripts/dev` does not exit before every group has ended, so the ports
  are free when the prompt returns.
- **The `jq` of `scripts/pretty-logs` ignores `SIGTERM` as well as `INT`
  and `QUIT`.** It already outlives the command it formats so as to print
  what the command writes while shutting down, and ends when its input
  closes. Killed with the group it would die first. A clean shutdown logs
  no line of its own, but the server may log while it shuts down (a
  request that was in flight, an error): that line would be lost, and the
  write to the closed pipe would end the server in the middle of its
  shutdown.
- **Colour is requested, not detected, under `scripts/dev`.** Each
  program's output passes through a pipe that adds the label, so none
  sees a terminal. When `scripts/dev`'s own standard output is a terminal
  and `NO_COLOR` is unset, it sets `FORCE_COLOR=1` for the programs.
  Otherwise it unsets `FORCE_COLOR` and sets `NO_COLOR=1` for them, so a
  `FORCE_COLOR` inherited from the shell cannot colour a redirected run.
  Vite honours both already. `scripts/pretty-logs` is changed to colour when its
  output is a terminal or `FORCE_COLOR` is set to anything but `0` or
  empty, and never when `NO_COLOR` is set. The labels are coloured, one
  colour each, by the same rule.
- **Postgres is left running when `just dev` stops.** Every checkout
  shares the one server, and `just db-down` stops it for all of them.

None of these needs a record in `docs/adr/`: each is cheap to reverse and
confined to the development scripts.

## Affected

Changes:

- `scripts/dev`: new, executable, with an opening comment in the manner of
  `scripts/dev-env` that says what it does and why groups and `SIGTERM`
  are used.
- `justfile`: a `dev` recipe with a one-line description, placed before
  `run`.
- `scripts/pretty-logs`: `SIGTERM` ignored by `jq`; `FORCE_COLOR`
  honoured. Its comments updated to match.
- `docs/web-app.md`, "Running it": `just dev` in place of the three
  commands side by side.
- `docs/walkthrough.md`, step 1, "See it work": `just dev` in place of
  `just migrate` and the three commands.
- `docs/sign-in.md`, "Signing in without Google": `just dev` runs the fake
  identity provider with the rest; `just fakeidp` remains for running it
  alone. The sentence that says `just run-web` must be running too is
  reworded to fit.
- `docs/worktrees.md`, "What a checkout has to itself": one line that
  `just dev` in each checkout runs on that checkout's ports.
- `.env.example`: its comments name `just dev` where they tell the reader
  what to run.
- `docs/setup/environment.md`, "The development machine": a line that
  `just dev` stops its own programs, beside the rule on stopping
  development servers by port.
- `docs/rewrite/decisions.md`, the decision on the task runner (D-44).
  Its bullet "Development processes" is replaced by: "**Development
  processes:** `just dev` starts everything in the foreground from one
  script, `scripts/dev`, with no separate process manager. It starts
  Postgres if it is not running and applies the schema, then runs the
  backend (D-09), the fake identity provider and the frontend dev server,
  and stops those three together. Postgres runs in Docker and is left
  running, since every checkout shares it; the others run directly on
  the host." Its status paragraph says that `just dev` is built and the
  staging stack is still to come.
- `scripts/fakeidp` and the `fakeidp` recipe, only in the case the
  decision on the recipes names.
- `docs/setup/backend-stream.md` and `docs/setup/handover-to-claude-code.md`:
  the handover described under "Tasks".

Must not change:

- The `run` and `run-web` recipes, and the `fakeidp` recipe outside the
  one case named above.
- `scripts/dev-env`, `scripts/databases`, the compose files, CI, and every
  Go and TypeScript file.
- What `scripts/pretty-logs` prints for a given line, and its exit status.

## Open questions

None.

## Tasks

- [ ] Write `scripts/dev`.
- [ ] Add the `dev` recipe to the `justfile`.
- [ ] Change `scripts/pretty-logs`: ignore `SIGTERM` in `jq`, honour
      `FORCE_COLOR`.
- [ ] Run the checks of criteria 1 to 11 by hand and record in "Notes"
      what each showed.
- [ ] Criterion 9 is checked inside this checkout, since a session never
      works in another and a real worktree would not hold this branch.
      `scripts/dev-env` treats any checkout that holds `.env.worktree` as
      a worktree, and git ignores that file.
      1. Run `scripts/worktree list` and choose an offset, a multiple of
         100, that no worktree holds; the steps below write 900.
      2. Start `just dev` in one terminal, with no `.env.worktree`. It
         keeps the main checkout's ports.
      3. Create `.env.worktree` holding the two lines
         `WORKTREE_SLUG=devcheck` and `WORKTREE_PORT_OFFSET=900`, and
         start `just dev` in a second terminal. It must listen on 8980,
         8981 and 6073, create and use the database `nommie_dev_devcheck`,
         and the sign-in by `curl` against `http://localhost:6073` must
         leave a session cookie.
      4. Stop the second. The first's three ports must still be
         listening. Stop the first.
      5. Delete `.env.worktree`, then run
         `scripts/databases drop-slug devcheck`.
- [ ] Update the documents listed under "Affected".
- [ ] Update `docs/setup/backend-stream.md`: under "Ninth pull request",
      record that `just dev` is built and what was learned the hard way,
      and that the staging stack is next, with these points for its
      design session to settle, none of them decided: how staging signs
      people in (the fake identity provider as a container that both the
      browser and the backends reach at one address, which would mean
      letting it listen beyond loopback inside its container, or a real
      client at Google); whether staging serves `https` with Caddy's own
      certificate; whether the Caddy image carries the two production
      plugins yet; how the number of backends is set and how Caddy finds
      them; whether CI builds the images and checks the stack; and that
      deleting the `spike-streaming` branch is confirmed before it is
      done. Update the status line of the back-end track in
      `docs/setup/handover-to-claude-code.md` and its order of work.
- [ ] Request the `code-reviewer` subagent and fix what it finds.
- [ ] Run `scripts/lint`, `scripts/generate` twice to see that the second
      changes nothing, `scripts/test backend --integration` and
      `scripts/vuln`.

## Notes
