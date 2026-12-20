# 45. A version is the name of a git tag

Status: accepted, on 2026-12-16; amended on 2026-12-20

## Context
A deploy to a public environment needs a name for what is deployed, one
that a person can type and that a rollback can reuse. Images are tagged by
the commit they were built from and are never built again for that
commit, and in later stages they are to be built when a change merges,
before anyone decides to release it. A deploy also has to be confirmed
from outside, on a site whose backends may have been replaced a moment
before.

## Decision
- A version is the name of a git tag on `origin`, and is written in no file
  and no image. `deploy/deploy-version <environment> <version>` deploys the
  commit it names.
- Tags are by date: `vYYYY.M.N` is the Nth release of a month, such as
  `v2027.3.1`, and `vYYYY.M.N-rc.N` a candidate for one. A year has four
  digits, a month runs from 1 to 12 and counts from 1, none with a leading
  zero.
- A rollback is a new tag on the earlier commit, deployed as any other.
- A deploy records the version it was started as in the backend service's
  label `nommie.version`, `none` when it was started by commit. The
  deployer reads it from the name Docker started its own container under,
  not from what the operator types. The host has no git, and a rollback by
  Swarm restores the service's definition, labels included, so the label
  goes back with the image.
- The server reports its commit, never its version, at `GET /api/version`.
  The image's build stamps it with the linker from the image's tag, so a
  build of uncommitted work reports `<commit>-dirty-<time>`.

## Alternatives rejected
- **A version in a file.** Each release would need a commit of its own, and
  the file could disagree with the tag.
- **Semantic versions.** They say something about compatibility that nobody
  reads here: the site is one deployment, not a library.
- **Stamping the version into the image.** An image is built once for its
  commit, before any tag names it, and a rollback names the same commit by
  a new tag; the image cannot know either.
- **Go's own version-control stamp** for the commit. It needs `.git` in the
  build's context, which the images leave out.

## Consequences
- Releasing needs no commit: tag, push the tag, deploy.
- The same version can name different commits only if a tag is moved;
  `deploy/deploy-version` fetches the tag from `origin` and refuses a local
  tag that names another commit.
- Which version runs is read on the host from the label, by
  `deploy/status`, not from the site. Where one commit carries several
  versions, as after a rollback, the label is the one deployed; git still
  lists them all (`git tag --points-at <commit>`). A version whose stack
  file predates the label records none, and `deploy/status` says
  `unknown` while it runs.
