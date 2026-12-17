# Scripts no longer delete images

## Goal

Two scripts delete Docker images: `scripts/staging reset`, and the release
test (`scripts/test e2e --release`) at its end. Both stop. Local staging,
public staging and every checkout on the development machine share one
Docker, so no script there can tell which images are unwanted. `reset` has
failed because public staging's history held an image it tried to delete,
and the release test's removal can be refused in the same way. The
development machine is pruned by hand instead, with a documented command.

This is the second unit of step 9 (`docs/setup/deployment-stream.md`).

## Acceptance criteria

In 1 to 3, "the images" is the sorted output of
`docker image ls --filter 'reference=nommie-*' --format '{{.Repository}}:{{.Tag}}'`.

1. `scripts/staging reset` removes no image: every line listed before it is
   listed after it, those holding `-dirty-` included. It still removes the
   stacks, the volumes and the secrets of `nommie-local`, and its last line
   is `staging: reset: data and secrets removed`.
2. `scripts/test e2e` passes, and every image listed before it is listed
   after it.
3. `scripts/test e2e --release` passes, and every image listed before it is
   listed after it. Afterwards the backends run the tag they ran when the
   test itself began, with two replicas.
4. `scripts/staging --help` prints the whole header comment and no line of
   code.
5. `grep -rnE '"rmi"|docker (image rm|rmi|image prune|system prune)' scripts deploy internal justfile .github`
   finds one line: the one in `internal/stagingcheck/environments_test.go`
   that removes the `caddycheck-` tags (see Decisions).
6. `docs/staging.md` says that no script deletes images, gives the command
   that removes unused ones by hand, and does not say that public staging
   runs only images of a clean commit.

## Decisions

- **Remove the deletion; replace it with nothing.** Rejected: making
  `reset` pass over images that are in use. It would stop the failure, but
  the script would still be deleting images that another checkout may be
  about to deploy.
- **The release test also stops removing stopped containers.** It did so
  only to free the images. Swarm keeps a bounded history (five tasks for
  each service slot, five runs of each job), so they need no cleaning.
- **`TestDeployWithANewImageTagLeavesCaddyAlone` keeps its `rmi`.** It gives
  the images under test a second tag, `caddycheck-<random>`, and takes that
  tag off again. The original tag remains, so Docker removes the name and
  deletes no image.
- **No new automated test.** The unit removes code, and a test that no
  script deletes images would only repeat criterion 5's search. The criteria
  are shown by the runs in Tasks.
- **On the development machine, pruning by hand is one documented command,
  not a script or a `just` recipe.** Production is not pruned by hand: there
  the deployer removes unused images after each deploy that succeeded, which
  is built in step 12. `docs/staging.md` describes the development machine
  alone. This is the command:

  ```
  docker image ls --filter 'reference=nommie-*' --format '{{.Repository}}:{{.Tag}}' | xargs docker image rm
  ```

  Without `--force`, Docker refuses each image that a container holds,
  running or stopped, and removes the others. This was tried on the
  development machine with throwaway images. What the stacks run, and what
  Swarm's history holds, therefore stays. The command exits non-zero when
  any image was refused, which is expected. Rejected:
  `docker image prune --all`, which takes every unused image on the
  machine, other projects' included.
- **No ADR.** Nothing here is a new lasting choice: pruning on production
  is recorded when the deployer is built.

## Affected

### Binding

- `scripts/staging`: `reset` is `down`, then the volumes, then the secrets,
  as now, and nothing after them but the log line of criterion 1. `up` and
  `down` do not change.
- `internal/stagingcheck/release_test.go`: the cleanup only deploys the
  starting tag again with two backends, and logs the time taken. Every
  other check in the test stays as it is.
- `docs/staging.md` describes a clean commit as the normal path for public
  staging, not a guarantee: `deploy/deploy-version` always builds a clean
  commit, while `deploy/deploy` accepts any image tag, so that an emergency
  release can be built from a checkout with local changes.

### Suggested shape

- `scripts/staging`:
  - delete the block at the end of `reset` that begins
    `local image refs=()`, and the `IMAGES` array, which nothing else uses;
  - the header's `reset` entry becomes "down, then remove the data and the
    secrets", one line shorter, so `usage` prints lines 2 to 15, not 16.
- `internal/stagingcheck/release_test.go`, in `TestReleaseDeployVersions`:
  - delete the two loops over `commits`, the image listing between them and
    the log line, and the `commits` variable with its assignment;
  - cut the comment above `t.Cleanup` to what is left.
- `justfile`: the comment above `staging-reset` no longer mentions images.
- `docs/staging.md`:
  - "Commands": the `just staging-reset` row loses the images;
  - "The images": replace "Public staging runs only images of a clean
    commit." with the normal path above. Add a short paragraph: no script
    deletes images, since both stagings and every checkout share one
    Docker; the command; that Docker refuses the images in use, so a
    non-zero exit is expected; and to run it while no build or deploy is
    running, or it could take images built but not yet deployed;
  - "Rolling back": "Its images are still on the machine, so nothing is
    built" holds only until they are pruned. Say that images still on the
    machine are not built again, and others are;
  - "Deploying by hand": keep the command, and add that in an emergency
    `--allow-dirty` builds a checkout with local changes.

## Open questions

None.

## Tasks

- [ ] Edit `scripts/staging`, `internal/stagingcheck/release_test.go` and
      `justfile`. The implementation session edits the test itself: it only
      removes code, so the test engineer is not needed.
- [ ] Edit `docs/staging.md`.
- [ ] Run `scripts/lint`, `scripts/staging --help` (criterion 4) and the
      search of criterion 5.
- [ ] Save the list of images, run `scripts/test e2e`, and compare:
      `comm -23 <before> <after>` prints nothing (criterion 2). The run
      begins with `scripts/staging reset`, with images of uncommitted work
      on the machine from earlier runs.
- [ ] The same for `scripts/test e2e --release` (criterion 3). CI runs it
      only after the merge, so this run is the check before it.
      Then show the second half of the criterion:
      `docker service inspect --format '{{.Spec.TaskTemplate.ContainerSpec.Image}} {{.Spec.Mode.Replicated.Replicas}}' nommie-local_backend`
      names two replicas and the one `-dirty-` tag that is in the list after
      the run and not in the list before it. The run builds that tag from
      the uncommitted working tree before the test begins; the test's own
      versions are tagged with plain commits.
- [ ] The same for `scripts/staging reset` alone (criterion 1), then
      `scripts/staging up`, to leave local staging running.
- [ ] Request the `code-reviewer`, then run `scripts/generate --check` and
      `scripts/vuln`.
- [ ] Update `docs/setup/deployment-stream.md`: unit 2 of step 9 is built
      and unit 3, publishing from CI and pulling, is next. In "Images left
      behind", keep what the later pruning unit needs (a stopped container
      holds its image, Swarm's bounded history, the builder's cap on its
      cache) and drop the points about `reset` and the release test.
- [ ] Update the Deployment row in
      `docs/setup/handover-to-claude-code.md`: step 9's second unit is
      built, and its third is next. The two things unit 3 waits for stay in
      the track's file: the production host's architecture, and the
      ruleset that protects `v*` tags.

## Notes
