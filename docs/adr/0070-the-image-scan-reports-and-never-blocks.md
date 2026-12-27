# 70. The image scan reports and never blocks

Status: accepted, on 2026-12-24; amended on 2026-12-24; amended on 2026-12-25;
amended on 2026-12-27

## Context
`scripts/vuln` covers the Go and npm dependencies, and nothing covered the
rest of an image: its system packages and the programs others compiled. A
vulnerability there often has a fix in a library long before any image has
it. When this was decided, the current images of Caddy, Postgres, Loki, Alloy
and Grafana all had findings of high severity with such a fix.

## Decision
- `scripts/scan-images` scans the newest published images, which are this
  project's own, with Trivy, for vulnerabilities of high or critical severity
  that have a fix. A workflow of its own runs it daily and after each merge.
  No merge, publish or deploy waits for it.
- What these images hold is chosen here, so a finding is a reason to update
  or replace a part, not to excuse it. The deployer alone has exceptions: it
  holds programs that others compile, whose newest release can lack a fix.
  `deploy/trivyignore.yaml` lists them, each for named files and package
  versions, with its reason and for at most 30 days.
- The outside images the environments run are not scanned. Each is pinned by
  digest, and Dependabot proposes its publisher's updates, which is the only
  way a fix reaches one.
- The logs are public. The published images can be pulled by anyone, who can
  then make the same list.
- Trivy runs from an image pinned by digest, without the Docker socket, and
  no action of its publisher is used: in March 2026 an attacker replaced the
  tags of its actions and published false releases.

## Alternatives rejected
- **Blocking a merge or a publish.** Each newly published vulnerability would
  stop unrelated work, fixes included.
- **Scanning on pull requests without blocking.** It takes time and nobody is
  made to read it.
- **Scanning the outside images too, with a list of what cannot be fixed
  yet.** This was built first. Nothing found in such an image can be fixed
  here, so every finding became an entry of the list, each to be looked at
  again when its date passed, for no change that could be made.
- **No exceptions at all.** The deployer's Compose had findings that its
  newest release did not fix. The scan failed on every run, which hides the
  next finding.
- **Compiling Compose here with the fixed versions.** It is a second build to
  maintain, for a program whose publisher releases often.
- **An exception for a package in any file or image.** It would hide the same
  fault in the backend, where it can be fixed.
- **Grype.** Its ignore rules have no expiry.
- **Running it from a private repository.** It would be a second place to
  keep, for a list anyone can make.

## Consequences
- A finding fails the scan until it is fixed or, in the deployer alone,
  listed. One that is listed comes back by itself when its date passes, or when
  the program is updated and still holds the fault in another version.
- A known vulnerability in an outside image is not reported. It stays until
  its publisher's update is merged.
- A clean result for the front end's image says nothing about its base:
  BusyBox's image has no package database, so Trivy finds no packages in it.
  Its fixes arrive only as updates of the base image.
- A pull request can bring in a vulnerable image, which is learned after the
  merge.
