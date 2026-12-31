# 45. A version is the name of a git tag

Status: accepted, on 2026-12-16; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-22; amended on 2026-12-30; amended on 2026-12-31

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
  and no image. The version's deployer,
  `nommie-deployer:<version> up <environment>`, deploys the commit it
  names.
- The operator's commands are `up` and `down`, the pair `scripts/staging`
  and monitoring use. `up` covers a first deploy, a new version, a changed
  value and a return after `down`. "A deploy" stays the name of the work, and
  `internal/deployer/deploy` is named after it.
- Each deploy, once its backends have converged, names its own deployer
  image `nommie-deployer:<environment>` on the host, and records what it
  deployed, `<UTC time> <version> <tag>`, in the swarm config
  `nommie-<environment>_deployed`. The operator runs the deployer of what
  was deployed by that name, with no version to hand. The name is the
  host's alone and is never pushed.
- Tags are by date: `vYYYY.M.N` is the Nth release of a month, such as
  `v2027.3.1`, and `vYYYY.M.N-rc.N` a candidate for one. A year has four
  digits, a month runs from 1 to 12 and counts from 1, none with a leading
  zero.
- A rollback is a new tag on the earlier commit, deployed as any other.
- A deploy records the version it was started as in the backend service's
  label `nommie.version`, `none` when it was started by commit. The
  deployer reads it from the name Docker started its own container under,
  not from what the operator types; started under
  `nommie-deployer:<environment>`, from the record above, when the record
  names its own commit, since that name carries no version. The host has no git, and a rollback by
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
- **A moving tag in the registry** for what an environment runs. Docker
  does not refresh a tag it holds, and it would break the rule that a tag
  in the registry is written once.
- **A fixed version in the operator's shell function, or a lookup of the
  running version in it.** A fixed one goes stale and needs a hand-over for
  every command; the lookup read the backend service, which a take-down
  removes, so every task that took the stack down began by noting the
  version.
- **A label on the deployer's image** for what was deployed. An image
  cannot be labelled after it is built.
- **Keeping `deploy` and adding only `down`.** `up` is the pair's other
  half in `scripts/staging` and monitoring, and reads right for every way a
  site is brought up.
- **Go's own version-control stamp** for the commit. It needs `.git` in the
  build's context, which the images leave out.

## Consequences
- Releasing needs no commit: tag, push the tag, deploy.
- The registry writes a version's tag once, so moving the git tag does not
  change what that version deploys.
- Which version runs is read on the host from the label, by the
  deployer's `status`, not from the site. Where one commit carries several
  versions, as after a rollback, the label is the one deployed; git still
  lists them all (`git tag --points-at <commit>`). A version whose stack
  file predates the label records none, and `status` says `unknown` while it
  runs.
- `down` and `up` need no version noted: the record and the name outlive a
  take-down, and `status` shows the record on `last deployed:`.
- Pruning images must keep the one named `nommie-deployer:<environment>`.
  When the name is gone, the deployer is started by a version's name, and
  the next deploy names it again.
