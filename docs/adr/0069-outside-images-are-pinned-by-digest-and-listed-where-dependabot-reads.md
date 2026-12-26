# 69. Outside images are pinned by digest and listed where Dependabot reads

Status: accepted, on 2026-12-24; amended on 2026-12-25; amended on 2026-12-26

## Context
A publisher can point a tag at other contents, so an image named by tag
alone can change with no commit to review. The deployer's image, which holds
root on the host, is built from such images. A digest names exact contents,
but then security fixes arrive only by a change to the repository, and
someone has to notice them. Dependabot finds images in Dockerfiles, in
Kubernetes manifests and in files with `compose` in their name, and in no
other YAML file.

Swarm replaces a service whenever its image's name changes, and a digest is
part of the name. `docker stack deploy --resolve-image always` asks the
registry for each image's digest and writes it into the service.

## Decision
- Every image this project does not build is named by its tag and digest.
  The tag is for people and for Dependabot, which compares it.
- Those run unchanged are named in `deploy/Dockerfile.upstream`, one `FROM`
  line each. The file is never built. The scripts read it and fill variables
  of the stack and Compose files, which have no fallback. It also names the Go
  image, which nothing runs.
- Dependabot proposes a new version or a new digest a week after it appears.
- The programs in the images are compiled outside Docker by the Go version
  `go.mod` names (record 46), not by a compiler pinned by digest. The Go image
  is listed so that Dependabot proposes each new version, and
  `scripts/check-images` fails while `go.mod` differs. Go has a pull request
  of its own.
- This project's own images are named by tag, which its scripts write once,
  and every deploy passes `--resolve-image never`.

## Alternatives rejected
- **`--resolve-image always`.** If the registry cannot be reached, the names
  of this project's images lose their digests and every service restarts.
- **Pinning this project's images too.** It needs a digest passed for each
  image and a second form of name for an emergency build, which no registry
  holds. Their tags are written once, so a digest adds little.
- **Digests in the stack files, updated by hand.** Fixes would go unnoticed.
- **Naming the stack files as Compose files.** They would pass for files run
  with `docker compose`.
- **Renovate.** It can be told which files to read, but is one more party
  able to write to the repository.
- **Letting the listed Go run ahead of `go.mod`.** An update that Dependabot
  proposed would merge and change nothing: the tests and what ships would
  still use the older version.
- **Not listing the Go image.** Dependabot updates no `go` line of a `go.mod`,
  so a new version of Go would be noticed only once the vulnerability check
  reported a flaw in the old one.

## Consequences
- A change to an outside image is a reviewed pull request. Merging one for
  Postgres restarts it at the next deploy.
- An update of Go needs a commit by hand on Dependabot's branch.
- A command that renders the stack or Compose files must set the variables.
- What is pinned is not therefore safe. A known vulnerability in an outside
  image is reported nowhere: the scan (record 70) reads this project's own
  images alone, and a fix arrives as its publisher's update.
