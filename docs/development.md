# Commands, tool versions and CI

How the checks are run, which versions of the tools run them, what CI does
and how the repository is set up on GitHub. `CLAUDE.md` holds the working
rules; `docs/worktrees.md` holds the checkouts, their ports and their
databases; `docs/testing.md` holds the tests.

## Commands

A task with real logic is a script in `scripts/`. `just` is a menu over
them and over a few one-line commands: `just` alone lists it. CI calls the
same scripts.

| Script | Does |
|---|---|
| `scripts/test` | Runs tests. The one way to run any. `--help` lists its scopes. |
| `scripts/lint` | Formats and lints Go, the API's definitions and the front end, checks its types and its production build, and checks the paths named in the agent documentation. |
| `scripts/generate` | Regenerates the generated code. With `--check`, fails if what is committed differs. |
| `scripts/vuln` | Runs the vulnerability checks. |
| `scripts/dev` | Behind `just dev`: starts Postgres if it is not running, applies the schema, then runs the server, the fake identity provider and the front end's dev server in the foreground, and stops those three together. |

- Postgres runs in Docker and is left running, since every checkout shares
  it. Everything else runs directly on the machine.
- There is no proxy in development: the front end's dev server passes
  `/api` to the server.

## Settings

- In development `just` loads a git-ignored `.env`; `.env.example` lists
  the settings and is committed.
- The server reads and checks its settings once, at start-up, in
  `internal/config`, and refuses to start on one that is missing or
  malformed. Nothing else reads the environment.
- The migration runner reads its one setting, the database's URL, for
  itself: it is a separate program.
- A database is named by one complete URL, never put together from parts.

## Tool versions

Every version is pinned in the repository.

| Tool | Pinned in |
|---|---|
| Go | `go.mod` |
| `sqlc`, `govulncheck` and the two Go generator plugins of the API | `go.mod`, with Go's `tool` directive |
| `golangci-lint` | `.golangci-lint-version` |
| Buf | `.buf-version` |
| Node | `.nvmrc` |
| `pnpm` | `packageManager` in `web/package.json` |
| The front end's packages, its generator plugin included | `web/pnpm-lock.yaml` |

- **`golangci-lint` is not a Go tool in `go.mod`.** Its maintainers do not
  support installing it so: its several hundred dependencies would join the
  project's. `scripts/lint` refuses to run any version but the pinned one.
- **Nor is Buf.** Its container, registry and network libraries would join
  the project's in `go.mod`, where the vulnerability check would report
  advisories against code the server never runs. `scripts/lint` and
  `scripts/generate` refuse any version but the pinned one.

## Generated code

Three folders are generated and committed: `internal/gen` and
`web/src/gen` from `proto/`, and `internal/storage/db` from the SQL
queries. None is edited by hand. `.gitattributes` marks them, so a pull
request collapses them, and the front end's lint and formatting leave its
folder out.

## Dependencies

- `.github/dependabot.yml` opens update pull requests weekly, one group
  each for Go modules, the front end's packages and GitHub Actions. A
  release is proposed once it is a week old.
- `.golangci-lint-version`, `.buf-version` and the Node major version in
  `.nvmrc` are not covered, and are updated by hand.
- `scripts/vuln` runs `govulncheck`, which reports only what the code
  calls, and the package manager's audit of the front end's production
  dependencies: an advisory against a development tool does not reach
  users. A finding blocks merging.
- A workflow names each GitHub Action by its exact commit, with the
  version in a comment. A version tag can be moved to other code; a commit
  cannot.

## CI

`.github/workflows/ci.yml` runs on every pull request and on every push to
the main branch. It has two jobs:

| Job | Runs |
|---|---|
| `checks` | `scripts/check-no-plans`, `scripts/lint`, `scripts/generate --check`, `scripts/test`, `scripts/test backend --integration` |
| `vulnerabilities` | `scripts/vuln` |

- Only CI runs `scripts/check-no-plans`: locally a plan is expected to be
  there until the commit that goes up for the pull request.
- A check is added in the change that introduces what it checks.

## The repository on GitHub

These settings live on GitHub, not in the repository's files.

- A ruleset on the main branch requires a pull request with no approving
  review, requires the `checks` and `vulnerabilities` jobs to pass, and
  blocks force pushes and deletion. Nobody is exempt, the owner included.
  In an emergency, disable the ruleset and enable it again afterwards.
- A branch must be up to date with the main branch before it merges.
- Squash is the only merge method.
- A branch is deleted when its pull request merges.
