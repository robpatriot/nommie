# 70. The image scan reports and never blocks

Status: accepted, on 2026-12-24; amended on 2026-12-24

## Context
`scripts/vuln` covers the Go and npm dependencies, and nothing covered the
rest of an image: its system packages and the programs others compiled. A
vulnerability there often has a fix in a library long before any image has
it. When this was decided, the current images of Caddy, Postgres, Loki, Alloy
and Grafana all had findings of high severity with such a fix.

## Decision
- `scripts/scan-images` scans the newest published images and the outside
  images the environments run, with Trivy, for vulnerabilities of high or
  critical severity that have a fix. A workflow of its own runs it daily and
  after each merge. No merge, publish or deploy waits for it.
- What cannot be fixed yet is listed in `deploy/trivyignore.yaml`, for named
  versions and for at most 90 days. It holds for the outside images alone, so
  that a failed run means something new or overdue in one of those, or
  something to fix in one of this project's.
- The logs and that file are public. The published images can be pulled by
  anyone, who can then make the same list.
- Trivy runs from an image pinned by digest, without the Docker socket, and
  no action of its publisher is used: in March 2026 an attacker replaced the
  tags of its actions and published false releases.

## Alternatives rejected
- **Blocking a merge or a publish.** Each newly published vulnerability would
  stop unrelated work, fixes included.
- **Scanning on pull requests without blocking.** It takes time and nobody is
  made to read it.
- **Grype.** Its ignore rules have no expiry.
- **Running it from a private repository.** It would be a second place to
  keep, for a list anyone can make.
- **One ignore file for every image.** An entry names a package and its
  version, not an image, so one for Grafana would hide the same fault in the
  deployer, where it can be fixed.
- **An ignore file for this project's images.** What they hold is chosen
  here, so a finding is a reason to update or replace a part, not to excuse
  it.

## Consequences
- A finding in one of this project's own images fails the scan until it is
  fixed: nothing can silence it.
- A clean result for the front end's image says nothing about its base:
  BusyBox's image has no package database, so Trivy finds no packages in it.
  Its fixes arrive only as updates of the base image.
- A pull request can bring in a vulnerable image, which is learned after the
  merge.
- An entry of the ignore file comes back by itself, when the image is updated
  or the date passes, and has to be looked at again.
