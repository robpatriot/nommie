# 46. CI publishes the images it tested, and a published image is the proof that CI passed

Status: accepted, on 2026-12-17; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-22

## Context
A public environment built its images on the host from the tagged commit,
and the script `deploy-version` asked GitHub's API whether the commit's CI run
on `main` had passed every job. Building on a host makes images that CI
never tested: base images are pinned by tag, so a second build can differ.
A host may be an external party's, with no toolchain and no reason to
build. Each check of CI's result through GitHub's API also needed a way
round it for when the API was down.

## Decision
- CI's `publish` job, on a push to `main` that changed code, runs only
  after `checks`, `vulnerabilities`, `staging`, `release-test` and
  `release-publishing` have all passed. It pushes the backend, front-end and Caddy images that the
  `staging-build` job built once, and that `staging-deploy` and
  `staging-browser` each tested from that build, carried to it as an
  artifact, to GitHub's container registry. It builds nothing; nor do the
  two test jobs, which check before their tests that every image they
  need is the one loaded from the artifact. The fake identity provider is
  never published.
- `staging` is a gate over the three staging jobs, passing only when all
  three did, and is the check a pull request must pass and the one
  `publish` waits on.
- A published image is the proof that CI passed. The deployer, through
  `deploy/scripts/pull-images`, asks the registry for a commit's images and
  refuses the deploy when any is absent or denied. Nothing asks GitHub's API.
- A tag in the registry is written once. The publishing scripts ask whether
  a tag is there before writing it and leave it if so; an answer other
  than "absent" stops them. A run repeated after a partial publish adds
  only what is missing.
- Pushing a version's git tag adds the version, as a tag, to all three
  images, Caddy included (`.github/workflows/release.yml`). The backend is
  written last, for a commit and for a version, so its tag means the
  others are there.
- Public images are named under the registry's prefix, written once in
  `deploy/registry`; local staging's are not. An emergency build asks for
  the public names (`scripts/build-images --public`).
- When the registry cannot be reached, or Docker fails to pull an image it
  has, a deploy goes on with the images on the host, and says so.

## Alternatives rejected
- **Keeping the gate on GitHub's API beside the registry.** Two checks of
  one fact can disagree, and the gate needed a flag to pass it over.
- **Building again in the `publish` job.** What is published would not be
  what was tested.
- **Each staging test job building its own images, one build published.**
  About 40 seconds faster, but the browser tests would pass on a build that
  is never published.
- **Requiring the three staging jobs by name, without a gate.** A failed
  build skips both test jobs, and a skipped job passes a required check.
- **Overwriting a tag on publish.** A second CI run on an old commit would
  replace the images that were tested with new builds.
- **One name for local and published images.** The development machine
  holds both stagings, so a local build could pass for a published image
  while the registry is down.
- **Asking Docker whether an image is published.** Its commands tell
  absent from unreachable only in the wording of their errors; the scripts
  ask the registry's API with curl.

## Consequences
- A commit that changed documents alone has no images, and cannot be
  deployed to a public environment: tag the commit that changed code.
- A version tagged before its commit's images are published fails in the
  release workflow, which is run again by hand.
- A version whose commit predates publishing cannot be deployed to a public
  environment.
- A commit's images may come from two CI runs of that commit, both of which
  passed, when a publish was repeated after a partial one.
- The packages are private when first published and are set public by
  hand, once each.
