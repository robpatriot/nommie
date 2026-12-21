# Move the deploy scripts into deploy/scripts/

## Goal

`deploy/` mixes the scripts that deploy with the files that define an
environment: stack files, Dockerfiles, the Caddyfile and its imports, the
monitoring configuration, `registry` and `public.env.example`. Every script
moves into `deploy/scripts/`, so that `deploy/` itself holds only what
defines an environment. Nothing behaves differently: the same commands do
the same things, from their new paths.

The files that move, all of them, with their history (`git mv`):
`ask-registry`, `ask-site`, `check-version`, `deploy`, `deployer`,
`environment-state` (sourced, not run), `highest-version`, `list-tags`,
`lock`, `monitoring`, `order`, `poll`, `publish`, `pull-images`, `resume`,
`status`, `values`.

## Acceptance criteria

1. `deploy/` holds no executable file and none of the files listed above;
   `deploy/scripts/` holds exactly those files, with the same modes.
2. Every script runs from its new path, from any working directory, as it
   ran from the old one: `scripts/test backend` passes, the
   `internal/deployscripts` tests included.
3. `scripts/test e2e` passes, every part, `--release` included: local
   staging deploys, the browser test runs, monitoring starts and stops,
   and versions deploy and roll back through their deployers.
4. The deployer's image runs as before:
   `docker run --rm nommie-deployer:<tag> --help` prints the deployer's
   help, and every command the deployer takes (`deploy`, `resume`,
   `unlock`, `values`, `status`, `poll`, `monitoring`, `ask-site`) is passed
   to the script beside it.
5. The deployer's image holds the moved scripts under `/deploy/scripts/`,
   the files they read under `/deploy/` as before, and the commit it was
   built from at `/deploy/built-from`, unchanged. It holds the same set of
   files as before, at their new paths, and no other.
6. The front end's image holds the publish step at `/usr/local/bin/publish`,
   as before.
7. Every usage line, error and hint a script prints that names a script by
   its path, `deploy/<name>`, names it by its new path,
   `deploy/scripts/<name>`: `deploy/scripts/resume staging` where it said
   `deploy/resume staging`. A message that names a script by its bare name,
   such as the prefix `lock:` of `lock`'s errors, the `deploy:` of
   `deploy`'s log lines or `usage: ask-site <address>`, stays as it is.
8. No tracked file outside `docs/rewrite/` and `plans/` names a moved
   script by its old path, in the repository or inside an image
   (`/deploy/<name>`). This finds nothing:

   ```
   git grep -nP 'deploy/(ask-registry|ask-site|check-version|deploy|deployer|environment-state|highest-version|list-tags|lock|monitoring|order|poll|publish|pull-images|resume|status|values)\b(?![\w-]|\.[a-z])' -- ':!docs/rewrite' ':!plans'
   ```

   The lookahead passes over configuration files that share a script's
   name, such as `deploy/publish.yaml` and `deploy/monitoring.local.yaml`,
   and over names such as `deploy/deploy-lock`. It finds 247 lines before
   the change.
9. `scripts/lint` passes, `scripts/check-doc-paths` included, and
   `scripts/generate --check` and `scripts/vuln` pass.

## Decisions

- **Every script moves, `deployer` included.** Nobody types the deployer's
  path: it is the image's entry point, reached by `docker run` of the
  image. Leaving one script at the top would break the rule that
  `deploy/` holds only configuration. Rejected: keeping `deployer`, or the
  commands people type, at the top level.
- **The folder is `deploy/scripts/`,** as the repository's own tools are in
  `scripts/`. Rejected: `deploy/bin/`.
- **Each script keeps `deploy/` as its working directory.** Each one that
  changes directory now does `cd "$(dirname "$0")/.."` in place of
  `cd "$(dirname "$0")"`, and calls a sibling as `scripts/<name>` in place
  of `./<name>`. So every file a script reads (`stack.yaml`, `registry`,
  `built-from`, `Dockerfile.caddy`, `grafana-datasources.yaml` and the
  rest) keeps the path it has now. Rejected: working from `deploy/scripts/`
  and reading `../<file>`, which changes every read of a file.
- **`/deploy/built-from` stays where it is.** A poller of one version reads
  it from the deployer image of another, with
  `docker run --entrypoint cat <image> /deploy/built-from`, in both
  directions across this change: a poller from before the move reads a
  newer image, and one from after reads an older image. Moving it would
  break automatic deploys across the change.
- **The deployer's entry point becomes `/deploy/scripts/deployer`.** A
  deployer image is always run through its own entry point, by a person or
  by a poller of any version, so no caller names the path. A rollback to a
  version from before the move runs that version's own image, with its own
  layout.
- **The deployer's `.dockerignore` keeps listing files one by one,** at the
  new paths, so that the image holds the same files as before; `publish`
  stays out of it, as now. Rejected: `!deploy/scripts/`, which would add
  `publish` and `check-version` to the image.
- **ADR, amends records 36, 42, 45, 46, 49, 50, 51, 52, 58, 60, 63, 64 and
  65,** and any other record that names a moved script: each path to a
  moved script is rewritten to its new one, nothing else in the record
  changes, and its status line gains `amended on <date of the change>`.
  Leaving the old paths would make the records wrong about what is built.
  No new record: where the scripts live is plain from the code and cheap to
  change.
- **`docs/rewrite/` is left as it is.** It describes the Rust version and
  is deleted later.

## Affected

### Binding

- The 17 files above move to `deploy/scripts/` with `git mv`; their modes
  stay.
- What every command does, its arguments, its exit codes and its output,
  except that paths in messages name the new location (criterion 7).
- The configuration files keep their names and paths, and their content
  but for comments: a comment that names a moved script names its new
  path.
- `/deploy/built-from` in the deployer's image, and every configuration
  file's path in `deploy/` and in the image.
- The `docker run` of the deployer, in `docs/operator-guide.md` and
  elsewhere, is unchanged.
- The stack files run the poller with `command: ["poll", ...]` through the
  image's entry point; that stays.

### Suggested shape

- **The scripts.** In each one: the `cd` above; `./<sibling>` becomes
  `scripts/<sibling>`; `. ./environment-state` becomes
  `. scripts/environment-state`. `deployer` and `monitoring` print their
  header with `sed -n '2,/^[^#]/p' "./${0##*/}"`, which reads the file
  from the working directory: it becomes `"scripts/${0##*/}"`. Lock
  descriptions such as `"deploy/resume"` and `"deploy/values set"`, and
  every usage line and hint (`deploy/lock clear`, `deploy/resume`,
  `deploy/status`, `deploy/values ... set`, `deploy/monitoring ... up`),
  name the new path. Header comments that name a sibling
  (`deploy/ask-registry`, `deploy/highest-version` and so on) name the new
  path. `publish` runs in the front end's image from
  `/usr/local/bin/publish` and changes no directory, so only its path in
  comments changes.
- **Images.** `deploy/Dockerfile.deployer`: `COPY deploy /deploy` stays;
  `ENTRYPOINT ["/deploy/scripts/deployer"]`; its comment names the new
  path. `deploy/Dockerfile.deployer.dockerignore`: each `!deploy/<script>`
  becomes `!deploy/scripts/<script>`. `deploy/Dockerfile.frontend`:
  `COPY deploy/scripts/publish /usr/local/bin/publish`;
  `deploy/Dockerfile.frontend.dockerignore`: `!deploy/scripts/publish`.
- **Tests.** `internal/deployscripts/fakedocker_test.go` lays out a stage
  "as the deployer's image is": `realScripts` are copied to
  `deploy/scripts/` in the stage, `st.run` runs `deploy/scripts/<script>`,
  and stubs written over a script (`deploy/deploy`, `deploy/poll`,
  `deploy/status` in `deployer_test.go` and `deployerpoll_test.go`) go to
  `deploy/scripts/`. Files the stage reads (`registry`, `built-from`,
  `Dockerfile.caddy`, the stack files) stay at the stage's `deploy/`.
  Expected messages in the tests (`"deploy/resume "+environment`,
  `"deploy/lock clear local"`, `"deploy/status local"` and the like) name
  the new path. In `internal/stagingcheck/`, each
  `filepath.Join(repoRoot(t), "deploy", "<script>")` gains `"scripts"`, and
  `deployerimage_release_test.go` looks for `/deploy/scripts/poll` and the
  rest in the image. `installScript` in
  `internal/deployscripts/helpers_test.go` reads `../../deploy/<name>` and
  writes `<dir>/deploy/<name>`: it reads and writes under `scripts/`
  instead. `publishscripts_test.go` uses it to build a repository in which
  `scripts/publish-version` and `scripts/publish-images` call
  `deploy/scripts/check-version` and `deploy/scripts/ask-registry`; the
  `registry` and `Dockerfile.caddy` it commits stay in that repository's
  `deploy/`. Tests that copy the whole of `deploy/` need no change
  beyond the path they run.
- **Callers.** `scripts/staging`, `scripts/test`, `scripts/build-images`,
  `scripts/check-removals`, `scripts/publish-images`,
  `scripts/publish-version`, `scripts/fetch-release-tag`,
  `.github/workflows/ci.yml` and `.github/dependabot.yml`: each call and
  comment naming a moved script.
- **Configuration comments.** `deploy/stack.yaml`, `deploy/stack.public.yaml`,
  `deploy/migrate.yaml`, `deploy/monitoring.yaml`,
  `deploy/monitoring.local.yaml` and `deploy/public.env.example` name moved
  scripts in comments; those comments name the new path.
- **Documents.** `docs/deployment.md`, `docs/operator-guide.md`,
  `docs/monitoring.md`, `docs/testing.md`, `docs/future-ideas.md`,
  `docs/architecture.md` (its line on what `deploy/` holds names
  `deploy/scripts/`), `docs/setup/deployment-stream.md`,
  `docs/setup/monitoring-stream.md`, `docs/setup/test-speed.md`, and the
  records above. In `docs/deployment.md`, the Commands table can name the
  folder once in place of listing each script's path. The deployment
  track and the handover drop the move from what comes next.
- Search with the grep of criterion 8 and also for `\./(deploy|lock|...)`
  inside the scripts, and for `/deploy/` in Go tests and Dockerfiles.

## Open questions

None.

## Tasks

- [ ] `git mv` the 17 files into `deploy/scripts/`.
- [ ] Change each script's working directory, sibling calls, sourcing,
      header printing, messages and comments.
- [ ] Update the two Dockerfiles and their `.dockerignore` files.
- [ ] Update the tests in `internal/deployscripts/` and
      `internal/stagingcheck/`.
- [ ] Update the callers in `scripts/`, the workflows and
      `.github/dependabot.yml`, and the comments in the configuration
      files.
- [ ] Update the documents and amend the records.
- [ ] `scripts/test backend`, then `scripts/test e2e` and
      `scripts/test e2e --release`.
- [ ] `scripts/lint`, `scripts/generate --check`, `scripts/vuln`.
- [ ] Check criteria 4 to 6 against a built image (`docker run --rm
      --entrypoint ls <deployer image> -R /deploy`, and the same for
      `/usr/local/bin/publish` in the front end's image).

## Notes
