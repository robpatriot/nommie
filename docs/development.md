# Development

What the code and its configuration do not show about the tools, the
machines the work runs on and the repository. `CLAUDE.md` holds the working
rules.

## Two tools pinned outside `go.mod`

The Go generators are pinned in `go.mod` with Go's `tool` directive. Two
tools are not, and each has a version file that its scripts enforce.

- **`golangci-lint`** (`.golangci-lint-version`): its maintainers do not
  support installing it as a Go tool, since its several hundred
  dependencies would join the project's.
- **Buf** (`.buf-version`): as a Go tool its container, registry and
  network libraries would join the project's in `go.mod`, where the
  vulnerability check would report advisories against code the server
  never runs.

The automatic dependency updates cover neither file, nor Node's major
version, in `.nvmrc` and `deploy/Dockerfile.frontend`. Update them by hand.

## Updates and vulnerabilities

- Dependabot's pull request for Go changes `deploy/Dockerfile.upstream` alone
  and fails the lint. Change the `go` line of `go.mod` on its branch to match.
- `scripts/vuln` checks the Go and npm dependencies, and a pull request must
  pass it. `scripts/scan-images` checks the images, daily and after each merge
  (`.github/workflows/scan.yml`), and blocks nothing.
- The scan covers the project's own images alone, and has no exceptions. A
  failed scan names what it found. Fix a finding in a Go dependency in
  `go.mod`, and any other in the image's Dockerfile: a newer base image if one
  has the fix, which Dependabot proposes a week after it appears. Caddy's
  image is built again only when `deploy/Dockerfile.caddy` changes, so a newer
  Alpine package needs a change there too.
- The images of `deploy/Dockerfile.upstream` are not scanned. Dependabot's
  updates are what bring their publishers' fixes.
- A scan reads what is published, so a fix clears it only after the merge and
  its run on `main`.
- GitHub stops scheduled workflows in a public repository after 60 days with
  no activity. Turn the scan on again under Actions.

## The repository on GitHub

These settings live on GitHub, not in the repository's files.

- A ruleset on the main branch requires a pull request with no approving
  review, requires the `checks`, `vulnerabilities` and `staging` jobs to
  pass, and blocks force pushes and deletion. Nobody is exempt, the owner included.
  In an emergency, disable the ruleset and enable it again afterwards.
  `checks` is a gate that passes only when `lint`, `backend-unit`,
  `backend-integration` and `frontend-tests`, which run at once, have all
  passed.
- The Actions setting requires every action to be pinned to a full commit
  SHA: a workflow that names an action by a tag or a branch fails.
- A branch must be up to date with the main branch before it merges.
- Squash is the only merge method. A squash commit takes the pull
  request's title and description, which `scripts/pr` relies on.
- A branch is deleted when its pull request merges.
- Dependabot alerts are on, so a new advisory against a dependency is
  reported without a code change. Dependabot security updates are off: their
  pull requests would not wait the week that the version updates do.

## The development machine

It also hosts local and public staging (`docs/public-environments.md`).

- Docker works only while Docker Desktop is running on the host. Caddy is
  not installed. Node comes through `nvm`. `sqlc` and `goose` need no
  install: `sqlc` is a Go tool in `go.mod` and `goose` an ordinary
  dependency. `sqlc` needs a C compiler the first time it is built, and
  takes about half a minute.
- **`gopls`**, in `~/go/bin`, serves the Go language server that
  `.claude/settings.json` enables for Claude Code (the `gopls-lsp` plugin).
  It is not pinned; any recent version works.
- A fresh machine needs Buf at the version in `.buf-version`;
  `scripts/require-buf` prints the command.
- **Pushing** needs the session to see a loaded SSH agent: start the agent
  and add the key in a shell, then launch the editor from that shell. `gh`
  is installed and signed in.
- **The clock** (WSL) is stepped back about 1.9 seconds every 30 seconds to
  follow Windows. No test may rely on the clock moving forward between two
  changes.
- **The drive stalls** for several seconds about every one to three
  integration runs, each request to confirm a write taking hundreds of
  times its usual half a millisecond. The cause is below WSL and Docker: a
  plain file on the Windows side stalls in the same second. The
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
  does not.
- The shell falls back to a wider font than a browser's interface font, so
  text cut short in its screenshots may fit in a real window. It may also
  lack an emoji font, and draw an emoji as a box. Judge such things in a
  browser.

## Cloud sessions

- Cloud sessions refuse GitHub's GraphQL API, so every `gh pr` command and
  `gh auth status` fail there; `gh auth status` then calls a working token
  invalid. `scripts/worktree`, `scripts/pr` and `CLAUDE.md` ask GitHub
  through the REST API for that reason. The REST API cannot turn merging
  when checks pass on or off, so `scripts/pr` tries `gh pr merge`, then a
  route that the cloud's proxy adds and that exists nowhere else
  (`repos/{owner}/{repo}/pulls/<n>/ccr/auto_merge`, `PUT` with
  `merge_method=squash` to set it, `DELETE` to cancel it). A cloud session
  waits for checks by subscribing to the pull request's activity, not with
  `gh pr checks --watch`.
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
  background. If Docker is nonetheless down, start it with
  `setsid dockerd >/tmp/dockerd.log 2>&1 &`. It does not install `gopls`,
  so the Go language server does not start there.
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
  `npm` and `npx` into `/root/.local/bin`, which sits ahead of
  `/opt/node22/bin` on the path.
- **A Node install can report success and change nothing.** The session's
  environment is not built by sourcing profile scripts, so neither a file in
  `/etc/profile.d` nor `nvm`, which the image ships at `/opt/nvm`, moves a
  newer Node ahead of the image's own: the install succeeds, the profile
  line is correct, and `node --version` still answers 22. Linking into a
  directory already ahead on the path is what takes effect. Check the
  version itself rather than the install's exit status.
- The image's global packages stay in `/opt/node22/lib/node_modules` and
  work under a newer Node, Playwright included: `NODE_PATH` points at them
  and does not depend on the running version.
- Node has no `corepack` after 24, so a newer Node brings no `pnpm` of its
  own. The one on the path stays the image's, which reads `packageManager`
  from `web/package.json` and hands over to the version pinned there.

## CI

- CI's Go jobs spend their time compiling unless their cache is warm. Each
  push to `main` saves the Go caches of the `lint`, `backend-unit`,
  `backend-integration` and `staging-build` jobs, a cache each, under its
  commit, and every run restores the newest for the present `go.sum`.
  `release-test`, `release-publishing` and `monitoring`, which build the
  images too, restore `staging-build`'s and save none.
  If one of those jobs takes minutes again, check with `gh cache list` that
  `main` holds a recent `go-lint-…`, `go-backend-unit-…`,
  `go-backend-integration-…` or `go-staging-build-…` before looking at the
  tests.
- The cache space (10 GB) is expected to stay full: GitHub evicts the least
  recently used first, which are the superseded Go caches.
- The run on `main` after a merge is not waited for, but it matters: it
  saves the Go caches. A cache saved by a pull request serves that pull
  request alone.
