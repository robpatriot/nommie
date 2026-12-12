# The machines the work runs on

Read the section for the machine in hand when something about it gets in
the way.

## The development machine

It hosts both development and staging; `deployment-stream.md` defines the
two.

- **Tools present** as of 2026-12-04: Go 1.27, Node 26 (through `nvm`),
  pnpm 12, `just` 1.21, `buf` 1.66.1, `psql` 16, `gh`, `jq` 1.7,
  `golangci-lint` 2.15, Playwright's Chromium with its system libraries, and
  Docker 29 with Compose. Docker works only while Docker Desktop is running
  on the host. Caddy is not installed. `sqlc` and `goose` need no install:
  `sqlc` is a Go tool in `go.mod` and `goose` an ordinary dependency.
- A fresh machine needs Buf at the version in `.buf-version`;
  `scripts/require-buf` prints the command. The automatic dependency
  updates do not cover that file. `sqlc` needs a C compiler the first time
  it is built, and takes about half a minute.
- **Pushing** needs the session to see a loaded SSH agent: start the agent
  and add the key in a shell, then launch the editor from that shell. `gh`
  is installed and signed in.
- **The clock** (WSL) is stepped back about 1.9 seconds every 30 seconds to
  follow Windows. No test is known to fail from it, and none may rely on the
  clock moving forward between two changes.
- **The drive stalls.** Every one to three integration runs, each request
  to confirm a write took 30 to 300 ms for 6 to 12 seconds, where it
  normally takes half a millisecond; a plain file on the Windows side
  stalled in the same second, so the cause is below WSL and Docker. The
  development Postgres therefore runs with `fsync` and `synchronous_commit`
  off. A slow run on another machine is worth checking the same way: a
  small write and `fdatasync` every 100 ms beside the run.
- **A file behind the `integration` build tag** is invisible to the
  editor's Go language server unless it is given the tag.
  `.vscode/settings.json` sets it for VS Code.
- **Stop development servers** by the processes listening on the
  checkout's own ports, never by a pattern of names: another checkout runs
  the same programs. `just dev` stops its own three programs on Ctrl-C or
  `SIGTERM`, and frees their ports before it exits.

### Seeing a page in a headless browser

Playwright's headless shell is at
`~/.cache/ms-playwright/chromium_headless_shell-1255/chrome-headless-shell-linux64/chrome-headless-shell`.

- For a page that needs no session and no measured layout, `--screenshot=<file>
  --window-size=900,500 <url>` is enough.
- `--screenshot` and `--dump-dom` take the page as soon as it loads, before
  the dev server's modules have run, and neither `--timeout` nor
  `--virtual-time-budget` waits reliably for a measured layout. What works:
  start the shell with `--remote-debugging-port`, drive it from a short
  Node script over the DevTools protocol (Node has `WebSocket` built in),
  poll with `Runtime.evaluate` until the element wanted exists, then
  `Page.captureScreenshot`. `Emulation.setEmulatedMedia` with
  `prefers-color-scheme: dark` shows the dark scheme; `--force-dark-mode`
  did not.
- The shell falls back to a wider font than a browser's interface font, so
  text cut short in its screenshots may fit in a real window. Judge whether
  a name fits in a browser.

## Cloud sessions

- Cloud sessions refuse GitHub's GraphQL API, so every `gh pr` command and
  `gh auth status` fail there; `gh auth status` then calls a working token
  invalid. `scripts/worktree` asks GitHub through the REST API alone for
  that reason. In place of the `gh pr` commands in `CLAUDE.md`, a cloud
  session lists and opens pull requests with the REST API
  (`gh api repos/{owner}/{repo}/pulls`). The REST API cannot turn on
  merging when checks pass; a cloud session does it through a route its own
  proxy adds, which exists nowhere else:
  `gh api -X PUT repos/{owner}/{repo}/pulls/<n>/ccr/auto_merge -f merge_method=squash`.
  It waits for checks by subscribing to the pull request's activity, not
  with `gh pr checks --watch`. Open: whether `CLAUDE.md` should name these.
- The cloud environment's setup script, kept in the environment's settings
  and not in the repository, installs the golangci-lint that
  `.golangci-lint-version` names (the image's own copy is older), `column`
  for `scripts/worktree list`, and a session-start hook in
  `/root/.claude/settings.json` that starts Docker when it is not running.
  Whether that hook runs in a new session was not yet seen: if Docker is
  down, start it with `setsid dockerd >/tmp/dockerd.log 2>&1 &`.

## CI

- CI's time is compiling, not testing: with a warm build cache both test
  tiers take about ten seconds together. If a step of `checks` downloads
  modules or takes half a minute again, look at which job saved the cache
  (`gh cache list`) before looking at the tests.
- After a change to what is cached, delete the old cache on `main`, or it is
  restored until the key next changes. Caches belong to a branch: one saved
  by a pull request serves that pull request alone, and the one every branch
  restores is saved by the next push to `main`. The run on `main` after a
  merge is not waited for, but keep it: it saves that cache.
