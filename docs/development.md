# Pinned tools and the repository on GitHub

What the code and its configuration do not show about the tools and the
repository. `CLAUDE.md` holds the working rules.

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

The automatic dependency updates cover neither file, nor the Node major
version in `.nvmrc`. Update them by hand.

## The repository on GitHub

These settings live on GitHub, not in the repository's files.

- A ruleset on the main branch requires a pull request with no approving
  review, requires the `checks`, `vulnerabilities` and `staging` jobs to
  pass, and blocks force pushes and deletion. Nobody is exempt, the owner included.
  In an emergency, disable the ruleset and enable it again afterwards.
  `checks` is a gate that passes only when `lint`, `backend-tests` and
  `frontend-tests`, which run at once, have all passed.
- A branch must be up to date with the main branch before it merges.
- Squash is the only merge method. A squash commit takes the pull
  request's title and description, which `scripts/pr` relies on.
- A branch is deleted when its pull request merges.
