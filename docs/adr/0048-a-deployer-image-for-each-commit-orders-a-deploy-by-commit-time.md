# 48. A deployer image for each commit, and a deploy ordered by commit time

Status: accepted, on 2026-12-17; amended on 2026-12-20; amended on 2026-12-21; amended on 2026-12-23; amended on 2026-12-30

## Context
A deploy ran from a checkout on the host: the script `deploy-version` cloned
the tagged commit and ran its scripts. A host then needed git, a clone of
the repository and access to `github.com`, and the deploy depended on
GitHub as well as the registry. A host may be an external party's. Later
units will deploy without a person, and the scripts that deploy must match
the images they deploy: the stack files name the images' settings.

A deploy that goes back to an older commit publishes the front end before
it replaces the backends, and found that order through git, asking whether
the target was an ancestor of the commit running. Without a repository
there is no history, and the target's image cannot know of a commit made
after it.

## Decision
- Each commit has an image `nommie-deployer`, built and published with the
  others under the commit's tag. It holds the commit's `deploy/` folder, the
  deployer's program (record 76) and the tag it was built with, and deploys
  that commit's images: started once with the host's Docker socket, it pulls
  them (for a public environment), deploys and exits. A host needs Docker
  alone.
- The deployer is the one way to deploy a version. The release test
  deploys each of its versions through that commit's own deployer, started
  under the version's name, so it proves the path a host takes.
- The image holds no file of values and no development secret: its build
  context lets in a list of files and nothing else.
- The last check of a deploy runs in a throwaway container of the
  deployer's image on the host's network, so that `127.0.0.1` is the
  daemon's host and the request goes through the published port wherever
  the script runs.
- The backend's image carries `nommie.commit-time`, its commit's committer
  time. A deploy is a rollback when the target's time is lower than the
  running image's; equal times are ordinary. `main` is linear and only
  GitHub commits to it, by squash, so time order is commit order.
- A person can deploy images that no registry holds, loaded onto the host
  by hand, with `deploy --images-on-host`. An automatic deploy cannot.

## Alternatives rejected
- **One long-lived deployer that checks each version's commit out of
  GitHub.** Each deploy would depend on two sources, and the deployer
  would need an upgrade procedure of its own.
- **Keeping git for the order where there is a checkout.** Two mechanisms
  for one question.
- **A count of commits as the order.** CI would need the whole history.
- **Asking GitHub for the order.** Another dependency for every deploy.
- **Asking Caddy over the stack's network for the last check.** It would
  not show that the published ports answer.
- **Skipping the registry whenever the images are on the host.** It drops,
  for every deploy, the rule that an answer of absent refuses, which keeps
  an untested commit from passing for a published one.

## Consequences
- The stack files and the images are published together, and a rollback
  runs the older commit's deployer. No deployer ever replaces itself.
- Versions up to `v2026.12.6` have no deployer and cannot be deployed.
- No script deploys a version from a checkout.
- An image published before the label has no commit time, and a deploy to or
  from one is refused.
- Building the deployer adds about ten seconds to CI's `staging-build` job.
