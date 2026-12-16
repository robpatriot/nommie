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
- **`gopls`**, in `~/go/bin`, serves the Go language server that
  `.claude/settings.json` enables for Claude Code (the `gopls-lsp` plugin).
  It is not pinned; any recent version works.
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
- The cloud environment's setup script is kept in the environment's
  settings and not in the repository, so the two drift apart silently and
  this section is the only record of what it does. It installs `column` for
  `scripts/worktree list` and `just`; the Node major version `.nvmrc` names;
  Buf and golangci-lint at the versions `.buf-version` and
  `.golangci-lint-version` pin, because `scripts/lint` and
  `scripts/generate` refuse any other version and the image's golangci-lint
  is older than the pin; the front end's packages; the Go toolchain and
  module cache, so the first Go command of a session does not wait for
  them; and a session-start hook in `/root/.claude/settings.json`
  that starts the Docker daemon and then the development Postgres in the
  background. That hook does run in a new session, and leaves Postgres
  healthy with the development database present. If Docker is nonetheless
  down, start it with `setsid dockerd >/tmp/dockerd.log 2>&1 &`.
- The setup script does not install `gopls`, so the Go language server
  that `.claude/settings.json` enables does not start there. Open: whether
  to add `go install golang.org/x/tools/gopls@latest` to it.
- Tools come from GitHub's release downloads. The network allows GitHub, the
  package registries and `vuln.go.dev` and nothing else, so the install
  command `scripts/lint` prints cannot run there: the proxy refuses
  `golangci-lint.run` with a 403. Install either tool by its release asset.
- Anything the script installs for the front end runs from inside `web`.
  The `pnpm` on the path is the image's own, pinned older, and it reads
  `packageManager` from the working directory to decide which version to
  hand over to. From the folder above the checkout there is nothing to read,
  so it stays on its own version, and `--dir web` does not change that.
  Only from inside the project does it reach the version pinned there.
- The image's own Node is 22, older than `.nvmrc` and `web/package.json`
  accept. The script installs the wanted major under `/opt/node<major>` from
  `nodejs.org`, checks it against the published SHASUMS, and links `node`,
  `npm` and `npx` into `/root/.local/bin`, which already sits ahead of
  `/opt/node22/bin` on the path.
- **A Node install can report success and change nothing.** The session's
  environment is not built by sourcing profile scripts, so neither a file in
  `/etc/profile.d` nor `nvm`, which the image ships at `/opt/nvm`, moves a
  newer Node ahead of the image's own: the install succeeds, the profile
  line is correct, and `node --version` still answers 22. Linking into a
  directory already ahead on the path is what takes effect. Check the
  version itself rather than the install's exit status.
- The image's global packages stay in `/opt/node22/lib/node_modules` and go
  on working under a newer Node, Playwright included: `NODE_PATH` points at
  them and does not depend on the running version. Launching Chromium
  through Playwright under Node 26 was tried and works.
- Node dropped `corepack` from the distribution after 24, so a newer Node
  brings no `pnpm` of its own. The one on the path stays the image's, which
  reads `packageManager` from `web/package.json` and hands over to the
  version pinned there.

## CI

- CI's time is compiling, not testing: with a warm build cache both test
  tiers take about ten seconds together. If a step of `lint` or
  `backend-tests` downloads modules or takes half a minute again, check
  with `gh cache list` that `main` holds that job's Go cache
  (`go-lint-…` or `go-backend-tests-…`) for the present hash of `go.mod`
  and `go.sum` before looking at the tests. A key is saved once, so a
  cache saved long ago may be stale for the code it compiles.
- After a change to what is cached, delete the old cache on `main`, or it is
  restored until the key next changes. Caches belong to a branch: one saved
  by a pull request serves that pull request alone, and the one every branch
  restores is saved by the next push to `main`. The run on `main` after a
  merge is not waited for, but keep it: it saves that cache.
