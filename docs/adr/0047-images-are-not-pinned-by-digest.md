# 47. Images are not pinned by digest

Status: accepted, on 2026-12-17

## Context
`docker stack deploy --resolve-image always` asks the registry for each
image's digest and writes it into the service, so that the service names
one exact image. Swarm replaces a service whenever its image's name
changes, and the digest is part of the name. The stack runs this project's
images, published by CI, and Postgres from Docker Hub.

## Decision
Every deploy passes `--resolve-image never`: a service names its image by
tag alone, as it is on the host.

## Alternatives rejected
- **`--resolve-image always`.** If `postgres:18.7` is published again
  upstream, an ordinary deploy would restart Postgres. If the registry
  cannot be reached, the names lose their digests and Postgres and Caddy
  restart together.
- **Pinning this project's images alone.** It needs a digest passed for
  each image and a second form of name for an emergency build, which no
  registry holds. Tags in the registry are written once, so a digest adds
  little for these images.

## Consequences
- A deploy replaces a service only when its tag changes, and works the same
  whether the registry answers or not.
- What a tag names is trusted to stay the same: this project's tags are
  written once by its own scripts; Postgres's by its publishers.
