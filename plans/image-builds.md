# Faster image builds and Playwright install

## Goal

CI's `staging` job is the longest of a run, at about 340 s against about
200 s for `checks`. Two of its steps are cut here: `scripts/build-images`
(about 80 s) and the install of Playwright's browser (16 to 25 s). The
images are built at once, with Go's module and build caches mounted and
no download of modules the images do not use, and the browser is installed
without the system packages the runner already has. Estimates for CI: 40 to
45 s for the images, about 5 s for the browser. Local builds gain too.

## Acceptance criteria

Each is shown by the check named. No new automated test is written: see
"Decisions".

1. On a clean checkout `scripts/build-images` exits 0, the whole of its
   standard output is one line, the full commit, and `nommie-backend`,
   `nommie-frontend` and `nommie-fakeidp` exist in Docker under that tag.
   *Check:* run it on the committed plan, before any other edit, to see
   today's behaviour. The unit stays uncommitted until it is approved, so
   the new script meets a clean checkout only in CI: its
   `scripts/build-images` step shows it. Locally, criterion 2 stands in.
2. With `--allow-dirty` on a checkout with changes it does the same under
   the tag `<commit>-dirty-<UTC time>`. Without the flag it exits 1, says
   why on standard error, prints nothing on standard output and builds
   nothing. *Check:* run both.
3. When one image fails to build, the command exits non-zero, prints no tag
   on standard output, and standard error names the image's target and the
   error. *Check:* break `./cmd/fakeidp` in its Dockerfile for one run, then
   put it back.
4. A second run with nothing changed builds nothing again and takes a few
   seconds. *Check:* run `scripts/build-images --allow-dirty` twice; the
   second run's output shows the build steps as `CACHED`.
5. `nommie-backend` holds exactly `server`, `migrate` and `healthcheck` in
   `/usr/local/bin`, and never the fake provider; `nommie-fakeidp` holds
   exactly `fakeidp` there. *Check:* `docker create` on each image, then
   `docker cp <id>:/usr/local/bin - | tar t`; remove the containers after.
6. The two Go builds share their caches: with both caches empty, fakeidp
   built after the backend reuses the standard library the backend compiled.
   *Check:* for this check alone, in both Go Dockerfiles, give the two
   mounts new ids (the same new ids in both files) and add
   `ENV CHECK=<any new value>` after the first `FROM`, since a new id alone
   does not make the step run again. Build the `backend` target alone, then
   `fakeidp` alone, with `docker buildx bake --file deploy/images.hcl
   <target>`, `--progress plain` and the variables the script passes. For
   this run, start fakeidp's `RUN` command with
   `du -sh /root/.cache/go-build &&`: it prints about 200 MB when the cache
   is shared and 4 KB when it is not. Do not pass `--no-cache`: it gives each build
   an empty mount of its own. Undo the edits and remove the images after.
7. `scripts/test e2e` passes locally.
8. On the pull request's CI run, the `staging` job passes with the browser
   installed without `--with-deps`, and the two steps' times are reported
   beside those in "Goal", in the session's final message only: no document
   changes after the merge. *Check:* after `scripts/pr`, read the step times with
   `gh api repos/{owner}/{repo}/actions/runs/<id>/jobs`.

## Decisions

- **Drop `go mod download` and mount Go's caches.** The command fetches
  every module in `go.mod`, the development tools' included: a layer of
  954 MB, where the images' own modules take 67 MB. `go build` fetches what
  it needs and still verifies it against `go.sum`. Measured on four cores,
  all three images from empty caches: 53 to 60 s as today, 27 to 32 s with
  this change alone. *Rejected:* keeping the download beside a mounted build
  cache, which keeps the cost in CI, where the caches start empty.
- **Both Go Dockerfiles mount the same two caches,** ids `nommie-go-mod`
  and `nommie-go-build`, with the default sharing mode (`shared`). Go's
  build cache is safe for several processes at once and its module cache is
  locked. Every checkout on the machine shares them too, which is safe for
  the same reason: entries are found by content. *Rejected:* `locked`, which
  would make one build wait for the other; ids for each image, which compile
  the standard library twice.
- **The three images are built at once by `docker buildx bake`,** from a
  file in `deploy/`. Measured as above: 21 to 24 s. Bake handles the mixed
  output, a failure in one build and Ctrl-C. CI's runner and the development
  machine both have it. *Rejected:* background jobs in
  `scripts/build-images`, about 20 s when the front end ran beside the two Go
  builds, but with all of that to write and maintain; one after another,
  which gives up about 8 s.
- **`--with-deps` is dropped, with no fallback.** The runner image has
  every library Chromium needs; the flag adds nine font packages and
  upgrades 13 packages already there, through `apt`, whose time varies most.
  No test compares screenshots. If a later runner image drops a library,
  Chromium fails to start and the browser tests fail with an error; the
  flag is then put back. *Rejected:* trying again with the flag after a
  failure, which is code for a case that may never come and hides the
  change when it does; caching the browser, 3 to 4 s at most.
- **No layer cache in GitHub Actions** (`type=gha`). A pull request changes
  code, so the `go build` layer always misses, and that exporter does not
  save cache mounts.
- **No new automated test.** The scripts have none, and `scripts/test e2e`
  builds, deploys and uses all three images. The other criteria are checked
  by hand, once, and reported.

No decision here needs a record in `docs/adr/`: each is cheap to change.

## Affected

### Binding

- `scripts/build-images`: its arguments, its refusal of an unclean checkout,
  its tags, its exit codes and the tag alone on standard output do not
  change. It still reads the versions of Go, Node and pnpm from `go.mod`,
  `.nvmrc` and `web/package.json`, and fails if one cannot be read. No image
  is tagged `latest`.
- The bake file is `deploy/images.hcl`. It repeats no version and has no
  default for one; `scripts/build-images` passes them and the tag. It is
  the one list of the images that are built.
- The images load into Docker's own image store, whichever builder is in
  use.
- `deploy/Dockerfile.backend` and `deploy/Dockerfile.fakeidp`: static
  binaries (`CGO_ENABLED=0`) built with `-trimpath`, at today's paths. Base
  images, users, ports and entry points do not change, and neither does the
  rule that the backend image never holds the fake provider.
- `deploy/Dockerfile.frontend`, the `.dockerignore` files, `deploy/deploy`,
  `scripts/staging` and `scripts/test` do not change.
- `.github/workflows/ci.yml`: only the Playwright step changes.
- Documents:
  - `docs/staging.md`, "The images": the images are built at once, from
    `deploy/images.hcl`, and the Go builds share caches that
    `docker builder prune` clears. Only what the files do not show.
  - `docs/setup/test-speed-e2e-findings.md`:
    - the opening: two proposals are done, one is worth doing, three are
      not; it is now the starting point for one unit's design session;
    - "Where the time goes": keep the table, and say that it was measured
      before both finished units;
    - remove the section "Unit 2: faster image builds and Playwright
      install" whole; leave unit 3's section as it is;
    - "Not to pursue": keep "Cache the Playwright browser", and have it say
      that the install no longer runs `--with-deps`, not that unit 2 will
      see to it;
    - "How to measure": keep every bullet, "CI step times" included.
      Correct "Cold builds": `--no-cache` gives each build an empty cache
      mount of its own, so builds that share a cache are timed without it,
      with fresh mount ids and a changed `ENV` line after the first `FROM`
      to make the steps run. In "Machine state", say only that the
      experiments left unused cache mounts, without listing their ids.
  - `docs/setup/test-speed.md`: an entry under "Done" with the figures for
    all three images given in "Decisions" (53 to 60 s before, 21 to 24 s
    after, four cores, empty caches), not the estimates for CI. It says that
    the next design session reads CI's figures from the merged pull
    request's run. In "Next", the part "E2E and CI time" names only the
    browser tests on two workers; "Integration tier" stays as it is.
  - `docs/setup/handover-to-claude-code.md`: the "Test speed" status line
    and the date. Next is the browser tests on two workers, which waits for
    the fault tests' silent-network follow-up to merge; or, as the line says
    today, the test AI player on the integration tier.

### Suggested shape

This shape was tried outside the repository on the development machine: it
built all three images, loaded them, and exited 1 naming the target when
one failed.

`deploy/images.hcl`, with a comment saying that `scripts/build-images`
passes the variables through the environment:

```hcl
variable "IMAGE_TAG" {}
variable "GO_VERSION" {}
variable "NODE_VERSION" {}
variable "PNPM_VERSION" {}

group "default" {
  targets = ["backend", "fakeidp", "frontend"]
}

target "backend" {
  context    = "."
  dockerfile = "deploy/Dockerfile.backend"
  args       = { GO_VERSION = GO_VERSION }
  tags       = ["nommie-backend:${IMAGE_TAG}"]
  output     = ["type=docker"]
}
```

`fakeidp` is the same with its own names; `frontend` takes `NODE_VERSION`
and `PNPM_VERSION`. `context` is relative to the folder the command runs
in, and the script has already moved to the repository root.

`scripts/build-images`, in place of `build` and its three calls:

```bash
echo "build-images: building the images at $tag" >&2
IMAGE_TAG=$tag GO_VERSION=$go_version NODE_VERSION=$node_version PNPM_VERSION=$pnpm_version \
  docker buildx bake --file deploy/images.hcl >&2
```

The build step of `deploy/Dockerfile.backend`, in place of
`RUN go mod download` and the present build (fakeidp's is the same with
`./cmd/fakeidp`):

```dockerfile
RUN --mount=type=cache,id=nommie-go-mod,target=/go/pkg/mod \
    --mount=type=cache,id=nommie-go-build,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/server ./cmd/migrate ./cmd/healthcheck
```

`COPY go.mod go.sum ./` stays. A comment says why nothing downloads the
modules first: `go.mod` also lists the development tools' modules.

The Playwright step in `.github/workflows/ci.yml`:

```yaml
run: pnpm --dir web exec playwright install --only-shell chromium
```

with a comment that the runner image has the libraries Chromium needs, and
that `--with-deps` installs them if a later one does not.

## Open questions

None.

## Tasks

- [ ] Run `scripts/build-images` as it is, for criterion 1.
- [ ] Add `deploy/images.hcl` and call it from `scripts/build-images`.
- [ ] Change the two Go Dockerfiles.
- [ ] Change the Playwright step in `.github/workflows/ci.yml`.
- [ ] Check criteria 2 to 6 by hand, and restore every file broken or
      changed for a check.
- [ ] Update the four documents.
- [ ] Run `scripts/lint`, `scripts/generate --check`, `scripts/vuln` and
      `scripts/test e2e`.
- [ ] Request the review and fix what it finds.
- [ ] Present the work, uncommitted, and stop.
- [ ] After approval and `scripts/pr`: check criterion 8 and report the two
      steps' times. If Chromium does not start for want of a library, cancel
      the merge (`gh pr merge --disable-auto`) and raise it.

## Notes
