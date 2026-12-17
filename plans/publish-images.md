# CI publishes the images, and public environments pull them

## Goal

Today a public environment builds its images on the host, and
`deploy/deploy-version` asks GitHub's API whether CI passed. After this unit
CI pushes the images it tested to GitHub's container registry (GHCR), once
every job on `main` has passed. `deploy/deploy-version` pulls them, and their
being there is the proof that CI passed. Pushing a version's git tag also adds
the version to those images.

This is the third unit of step 9 (`docs/setup/deployment-stream.md`). Local
staging still builds from the working tree.

## Terms

- **The registry prefix** is `ghcr.io/robpatriot/`, the registry and owner
  with a closing slash. It is written once, in `deploy/registry`.
- **The published images** are `nommie-backend`, `nommie-frontend` and
  `nommie-caddy`, under the prefix. `nommie-fakeidp` is never published.
- **A commit's tags:** the backend and the front end are tagged with the full
  commit. Caddy is tagged with the first twelve characters of the SHA-256 of
  that commit's `deploy/Dockerfile.caddy`, as now.
- **A public environment** is any environment but `local`, as in
  `deploy/deploy`.

## Acceptance criteria

Asking the registry, `deploy/ask-registry <image>` (tests in
`internal/deployscripts`, against a server on loopback):

1. It prints one line and exits 0: `present <digest>` for a 200, the digest
   from the `Docker-Content-Digest` header; `absent` for a 404; `denied` for
   any final 401 or 403, whether from the registry or from the token address,
   a 401 that names no Bearer realm included; `unknown` for anything else,
   including no connection, a timeout, a 429 and any 5xx, from either
   address.
2. When the first answer is a 401 naming a Bearer realm, it asks that realm
   for a token, with the service and scope named, and repeats the request
   with it. With `REGISTRY_USER` and `REGISTRY_PASSWORD` set, the token
   request carries them as basic authentication; otherwise it carries none.
3. A registry at `localhost` or `127.0.0.1` is asked over http, every other
   over https. A wrong number of arguments exits 2.

Deploying a version (tests in `internal/deployscripts`, no Docker needed):

4. For a public environment, when any one of the three images is absent or
   denied, `deploy/deploy-version` exits 1 and names that image, and nothing
   is pulled or deployed. This holds even if another image's answer is
   unknown. The message for an absent image names the three causes: CI has
   not finished, a job failed, or the commit changed documents alone. The one
   for a denied image says that the package may still be private.
5. When the registry cannot be reached and an image is not on the host, it
   exits 1 and names each such image.
6. `--ci-unreachable` is an unknown flag: exit 2. The script asks nothing of
   GitHub's API, and an origin that is not on GitHub is accepted. Every other
   refusal of `deploy-version` (usage, tag, `origin/main`, lock) is as before.
7. A version whose commit has no `deploy/pull-images` is refused for a public
   environment with exit 1, saying that it is older than published images.

With a real registry on loopback (release test, `scripts/test e2e --release`):

8. `scripts/publish-images <commit>` pushes the three images under the prefix
   in `deploy/registry`. Run again after the local images were replaced by
   different ones of the same names, it pushes nothing, and all three digests
   in the registry are unchanged.
9. With one of the three missing from the registry, it pushes that one alone.
10. `scripts/publish-version <version>` gives each image a tag named after the
    version, with the same digest as the commit's. Run again, it succeeds and
    changes nothing. It exits 1 and adds no tag when any of the commit's
    images is not `present`, when the version already names another digest on
    any image, or when the registry's answer about a version's tag is `denied`
    or `unknown`. A version of the wrong form is a usage error, exit 2, as in
    `deploy-version`.
11. `deploy/pull-images <commit>` brings all three images to the host. With
    the registry stopped it exits 0 when all three are on the host, saying
    that it goes on with them, and 1 when one is not.

Deploying images (staging check, `scripts/test e2e`):

12. `deploy/deploy` for a public environment asks for images under the prefix.
    With images missing on the host it exits non-zero before it creates
    anything, naming each missing image in full, beside any missing secrets.
    It looks for the backend, the front end and Caddy, and on `local` for the
    fake provider too, there under names with no prefix. It does not look for
    Postgres, which Swarm pulls from Docker Hub.
13. `scripts/build-images --public` builds the three published images under
    the prefix, with the tags of "Terms", and not the fake provider. The tag
    is still the last line of its output, and `--allow-dirty` combines with
    it. Without `--public` its behaviour is unchanged.
14. Every image built carries the label `org.opencontainers.image.source`
    with the value `https://github.com/robpatriot/nommie`.

CI (shown by reading the workflow, and by the first run on `main`):

15. In `.github/workflows/ci.yml` the job `publish` runs only on a push to
    `main` that changed code, after `checks`, `vulnerabilities`, `staging` and
    `release-test` all succeeded. It pushes the images the `staging` job built
    and tested, received as an artifact, and builds nothing.
16. `.github/workflows/release.yml` runs `scripts/publish-version` on the push
    of a `v*` tag. Only its job and `publish` hold `packages: write`, and
    neither builds or tests anything.
17. `deploy/ci-verdict` and its tests are gone, and
    `git grep -nE 'ci-verdict|ci-unreachable|GITHUB_API_URL' -- ':!docs/setup' ':!plans' ':!*_test.go'`
    finds nothing. (The test of criterion 6 names the old flag.)

## Decisions

- **A published image replaces the release gate (ADR, same record as the next
  two).** CI publishes only
  after every job passed, so the image says what the gate asked GitHub's API.
  Two checks of one fact can disagree. `deploy/ci-verdict` and
  `--ci-unreachable` go. Rejected: keeping both.
- **The tested images are published, not built again (ADR, same record).** Base images are
  pinned by tag, so a second build could differ from what was tested. The
  `staging` job saves its images and `publish` pushes them. Rejected: building
  in `publish`.
- **A tag in the registry is written once (ADR, same record).** Before pushing, the scripts
  ask whether the tag is there and leave it if so. A run repeated after a
  partial publish adds only what is missing. Its images may then come from two
  runs of one commit, both of which passed. `denied` and `unknown` stop a
  push: only `absent` shows that nothing would be overwritten.
- **The backend is written last,** for a commit and for a version: Caddy, the
  front end, the backend. A backend tag therefore means that the others are
  there, so a later automatic deployer can look at the backend alone.
- **A version is added to all three images, Caddy included.** The registry
  alone then says what a version consists of.
- **A deploy by hand finds images by commit, not by version tag.** It resolves
  the git tag itself, so it does not depend on the release workflow having
  run. The version tags are for the later deployer.
- **No pinning by digest: `--resolve-image never` stays (ADR, a record of its
  own).** Tags are
  written once, so a digest adds little. Swarm replaces a service when its
  image's name changes, digest included: with `--resolve-image always`,
  `postgres:18.7` published again upstream would restart Postgres in an
  ordinary deploy, and an unreachable registry would drop the digests and
  restart Postgres and Caddy. Rejected too: pinning this project's images
  alone, which needs a digest passed for each image and a second form of name
  for emergency builds.
- **Public images have a name of their own, with the prefix; local ones do
  not.** The development machine holds both stagings, so with one name a
  local build could pass for a published image while the registry is down.
  Rejected: the registry's name everywhere.
- **An emergency build asks for the public names** with
  `scripts/build-images --public`. `deploy/deploy` pulls nothing, so it
  accepts such a build. A clean emergency build has the same name as the
  published image would have. That is accepted, since only a deliberate
  command makes one, and the next pull replaces it.
- **Pulling is a script of its own,** `deploy/pull-images`, called by
  `deploy/deploy-version`. In `deploy/deploy` it would refuse emergency
  builds, which no registry holds.
- **When the registry cannot be reached, the deploy goes on with the images on
  the host, without a flag, and says so.** The same holds when the registry
  has an image but Docker fails to pull it. An answer of absent or denied is
  always obeyed.
- **The label is in each Dockerfile, not in `deploy/images.hcl`.** Caddy's tag
  and its CI cache key are hashes of its Dockerfile. A label added elsewhere
  would leave both unchanged, and the cached image without a label would be
  published.
- **curl asks the registry, not Docker.** Docker's commands report "absent"
  and "unreachable" only in the wording of their errors. GHCR's answers were
  checked with anonymous calls: 401 with a Bearer realm when no token is sent;
  404 for a missing tag of a public package; 403 from the token address for a
  package that does not exist.
- **The release workflow does not wait for CI.** A version pushed before its
  commit's images are published fails, and the job is run again by hand.

## Affected

### Binding

- **New commands:** `deploy/ask-registry <image>`, `deploy/pull-images
  <commit>`, `scripts/publish-images <commit>`, `scripts/publish-version
  <version>`, with the behaviour above. Each explains itself in its header
  comment and exits 0, 1 (refused or failed) or 2 (usage).
  `pull-images` and the publishing scripts read the prefix and
  `Dockerfile.caddy` from the checkout they are in, so `pull-images` and
  `publish-images` exit 1 when `<commit>` is not that checkout's `HEAD`.
  `publish-version` acts on `HEAD` and does not look at git tags: the workflow
  checks out the tag that was pushed.
- **`deploy/registry`:** one line, the prefix without its closing slash.
- **The stack files** (`deploy/stack.yaml`, `deploy/migrate.yaml`,
  `deploy/publish.yaml`) name this project's images as
  `${IMAGE_PREFIX?}nommie-<name>:…`. `deploy/deploy` sets `IMAGE_PREFIX`:
  empty for `local`, the prefix for a public environment, whatever the caller
  had set. `deploy/stack.local.yaml` does not change.
- **`deploy/deploy-version`, public environment:** the checks of the tag, the
  clone, the clone's `deploy/pull-images`, then the clone's `deploy/deploy`.
  It builds nothing. For `local` it builds as now.
- **Must not change:** the order of a deploy, `deploy/order`, the lock, local
  staging's image names, and the rule that no script deletes an image. A test
  may remove only tags it made itself.
- **Workflows:** the top-level permission stays `contents: read`; actions are
  pinned by commit with the version in a comment; a tag's name reaches a
  script through `env`, never inside `run`.

### Suggested shape

- `ask-registry`: `curl --head` on `/v2/<name>/manifests/<tag>`, with an
  `Accept` header listing the OCI and Docker manifest and index types, and a
  limit of 30 seconds. Give curl the credential through a config on a file
  descriptor, not as an argument.
- `pull-images`: ask for all three first and refuse on any `absent` or
  `denied`. Then `docker pull` each one present. Then `docker image inspect`
  each one not pulled.
- `publish-images`: ask for all three first. For each absent one,
  `docker tag` the local `nommie-<name>:<tag>` to the public name and push.
- `publish-version`: ask for all six names first. Then
  `docker buildx imagetools create --prefer-index=false --tag <version>
  <commit's image>`, and compare the digests afterwards. Without that flag
  buildx may wrap the manifest in an index, which changes the digest. Whether
  it uses plain http for a registry on `localhost` was not tried; if not,
  copy the manifest with a GET and a PUT.
- The version's form is checked in `deploy-version` and `publish-version`:
  move the pattern to one small script that both call, each exiting 2 when it
  refuses.
- `images.hcl`: a variable `IMAGE_PREFIX`, used in the tags of every target
  but `fakeidp`.
- `deploy/deploy`: the image check goes in `check_before`. It builds the names
  from its own variables, so that it works when a stack does not render.
- `scripts/check-environments` exports an empty `IMAGE_PREFIX`.
- `ci.yml`, job `staging`: on a push, `docker save` the three images to one
  file straight after `scripts/build-images`, before the tests can retag
  anything, and upload it after the tests pass, kept for 7 days so that a
  failed `publish` can be run again. Job `publish`: `needs: [scope, checks,
  vulnerabilities, staging, release-test]` and the same condition as
  `release-test`; check out, download, `docker load`, `docker login ghcr.io`
  with `GITHUB_TOKEN` on standard input, `scripts/publish-images`. The
  job in `release.yml` checks out the tag, logs in the same way and runs
  `scripts/publish-version`. Both set `REGISTRY_USER` to `github.actor` and
  `REGISTRY_PASSWORD` to `GITHUB_TOKEN`: asked anonymously, GHCR denies a
  package that is private or does not exist yet, and `denied` stops a push.
  The comments on `scope` and `release-test` that name the release gate change.
- The test with a real registry: a new file in `internal/stagingcheck` with
  the release test's build tags and a name beginning `TestRelease`. It starts
  a `registry` container, pinned to a version, on a free port of 127.0.0.1. It
  works in a temporary repository whose `deploy/registry` names that port,
  with small images tagged with that repository's commit. Its
  `Dockerfile.caddy` is given a random line, so that Caddy's tag is the test's
  own too.
- `internal/deployscripts`: remove `civerdict_test.go`, the gate's tests and
  `asGitHub`. `deploy-version` now runs scripts from its clone, so the
  fixtures must commit them.

## Open questions

1. **What architecture is the production host?** CI and the development
   machine are amd64. Recommended if it is still unknown: build for amd64
   alone, which public staging needs in any case. If it is arm64, stop: CI
   must then build and test both, and this plan does not cover that.
2. **Does a ruleset on GitHub protect `v*` tags from being changed or
   deleted?** The repository's owner makes it. The code can be built without
   it, but no version may be tagged before it exists. Check with
   `gh api 'repos/{owner}/{repo}/rulesets'`. `docs/development.md` describes it
   only once it exists.

## Tasks

- [ ] Ask the open questions.
- [ ] `deploy/registry`, the labels, and `IMAGE_PREFIX` in `images.hcl`,
      `scripts/build-images`, the stack files, `deploy/deploy` and
      `scripts/check-environments`.
- [ ] `deploy/ask-registry` and `deploy/pull-images`; `deploy/deploy-version`
      pulls; remove `deploy/ci-verdict` and the gate.
- [ ] `scripts/publish-images` and `scripts/publish-version`.
- [ ] The `publish` job and `.github/workflows/release.yml`.
- [ ] Tests for criteria 1 to 14, by the `test-engineer` subagent. Name to it
      the existing tests that change: `deployversion_test.go`,
      `helpers_test.go` and `publicdeploy_test.go`.
- [ ] Run `scripts/lint`, `scripts/test`, `scripts/test e2e`,
      `scripts/test e2e --release`, `scripts/generate --check` and
      `scripts/vuln`.
- [ ] Two records in `docs/adr/`: CI publishes the images it tested, once, and
      a published image is the proof that CI passed; and images are not pinned
      by digest.
- [ ] `docs/staging.md`: the commands, the images and their names, deploying,
      the release gate's section replaced, rolling back, deploying by hand
      with `--public`, and the pruning command, which must match the public
      names too. `docs/testing.md`: `release-test` and the script tests.
- [ ] `docs/rewrite/decisions.md`, D-47: replace the "Not decided" point with
      the outcomes. Delete O-41 and O-42 from `docs/rewrite/open-items.md` and
      from its status line.
- [ ] `docs/setup/deployment-stream.md` and the handover's status line. The
      stream file gains the steps left for after the merge:
      1. Confirm that the first `publish` run on `main` passed. How GHCR
         answers a signed-in caller about a package that does not exist yet
         was not tried: if it is `denied`, the job stops having pushed
         nothing, and needs a fix.
      2. The owner sets each of the three packages public, once.
      3. The proof of step 9 on public staging: deploy a first version, a
         second, then a rollback to the first under a new version. The first
         must name a commit that holds this unit. Its deploy replaces Caddy
         once, because the image's name changes.
- [ ] The review by the `code-reviewer` subagent.

## Notes
