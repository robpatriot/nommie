# Remove the files of replaced builds

## Goal

The last unit of step 9 of the build order, deployment by version on public
staging. Every deploy adds the front end's built files to the volume Caddy
serves, and nothing ever removes one. The publish step is to remove the files
of a build once it has been replaced for thirty days.

## Acceptance criteria

The script takes two optional arguments, the build's folder and the site's
folder, `/dist` and `/site` when not given. A build folder holds
`index.html` and a flat `assets/`. "Publishing" below means running the
script once. A test ages a file by setting its modification time.

1. Publishing into an empty site folder leaves the build's `index.html` and
   every one of its assets there, with the same contents, and exits 0.
2. After build A, then build B, are published, `index.html` is B's and every
   asset of A and of B is there.
3. The thirty days count from the replacement, not from the build's own
   publishing: A is published, every file in the site folder is aged 60
   days, and B is published. A's assets are all still there.
4. After criterion 3, the assets only A has are aged 31 days and a build C is
   published: they are gone. Aged 29 days instead, they are still there.
5. An asset that both the replaced build and the current one have is never
   removed: A and B share a file; A is published, all is aged 60 days, B is
   published, all is aged 60 days, B is published again. The shared file and
   B's own are there.
6. The current build's files survive any age: one build, aged 400 days and
   published again, is whole.
7. A build that is published again after being replaced (a rollback) is
   whole, and counts as current from then on: A, then B, then A, all aged
   60 days, then C. A's files are all there, replaced just now.
8. With the list of the current build (`.published`, under "Binding")
   missing, files already in the site folder count as replaced at this
   publish: aged 400 days with the list deleted, they are still there after
   the next publish. This is the state of every volume that exists today.
9. A publish that fails before `index.html` is replaced (a build folder with
   no `index.html`, for one) exits non-zero, leaves the previous
   `index.html` as it was, and removes no file.
10. The script prints one line for each file it removes, naming it, and
    `published` at the end of a publish that succeeded.
11. The image works as the script does: the front end's image that local
    staging runs, started with `docker run` on a volume made for the test,
    publishes the build; a file planted in that volume's `assets/` and aged
    31 days is gone after a second publish when it is not in the list, and
    one aged 29 days is still there.

## Decisions

- **A file's date is the record of when it was last current.** On each
  publish the step sets the date of the files of the build being replaced to
  now, writes the new build's files, whose dates are then also now, and
  removes every file dated more than thirty days ago. The only other record
  is the list of the current build's files. This gives exactly the rule
  wanted: thirty days from the publishing of the build that replaced it, the
  current build never touched, and a file that several builds share kept by
  the latest of them.
  - Rejected: a list for each build with the time it was replaced, which is
    what `docs/rewrite/decisions.md` (D-47, "Remove a build's files once it
    has been replaced for 30 days") describes. It gives the same result with
    more to write, read and prune. That text is changed in this unit.
  - Rejected: the age since a file was first published. A build that had been
    current for two months would lose its files at the next deploy, under
    pages loaded that morning.
- **A missing list means everything there was replaced just now.** It is
  safe, since nothing is then removed for thirty days, and it serves both the
  volumes that exist today and one whose list was lost, with no code of its
  own for either.
- **Removal happens only when something is published.** Files past thirty
  days stay until the next deploy. Rejected: a scheduled job, for files that
  do no harm while they wait.
- **Each asset is copied under a temporary name and renamed.** Today an asset
  that has not changed is written over in place while Caddy serves it, and
  Caddy tells browsers to keep an asset for a year: one caught half written
  would be kept. `index.html` is already replaced this way.
- **The step is a shell script in a file of its own,** `deploy/publish`, not
  a line in the Dockerfile, so that it can be read and tested. Rejected: a
  Go program, which would add a Go build to the front end's image.
- **The list is not hidden from the web.** Caddy serves the volume, so
  `/.published` answers with the names of the current build's files. They
  are public already. Rejected: a rule in the Caddyfile, whose change
  replaces Caddy and drops every connection.
- **No record in `docs/adr/`:** none of these is costly to change.

## Affected

### Binding

- `deploy/publish [<build> [<site>]]`, as the criteria describe. It runs
  under busybox's `sh` in the image and under the system's `sh` in tests, so
  it uses only what both have. Its order is: date the files of the build
  being replaced, copy the assets, replace `index.html`, write the list,
  remove. Nothing is removed before the new page is in place.
- `<site>/.published`: the names of the current build's assets, without their
  folder, one on each line, replaced by a rename.
- The front end's image runs `deploy/publish` when started with no command,
  as the same user as today.
- The order of a deploy, `deploy/deploy`, the stack files' settings and the
  `Caddyfile` do not change.
- Not part of this unit: the screen that asks the user to reload when a page's
  own file is gone. It comes with rolling updates (step 11).

### Suggested shape

`deploy/publish`, tried in parts against `busybox:1.37`, whose `touch -c`
and `find -mmin … -print -delete` work:

```sh
#!/bin/sh
set -eu
build=${1:-/dist} site=${2:-/site}
list=$site/.published
mkdir -p "$site/assets"

if [ -f "$list" ]; then
  while read -r name; do touch -c "$site/assets/$name"; done <"$list"
else
  find "$site/assets" -type f -exec touch -c {} +
fi
for file in "$build"/assets/*; do
  name=${file##*/}
  cp "$file" "$site/assets/$name.new"
  mv "$site/assets/$name.new" "$site/assets/$name"
done
cp "$build/index.html" "$site/index.html.new"
mv "$site/index.html.new" "$site/index.html"
ls "$build/assets" >"$list.new"
mv "$list.new" "$list"
# 43200 minutes are thirty days. The build's own files were written just now.
find "$site/assets" -type f -mmin +43200 -print -delete
echo published
```

`find -print` gives a bare path; criterion 10 asks only that the line names
the file.

`deploy/Dockerfile.frontend`: `COPY deploy/publish /usr/local/bin/publish`
and `CMD ["publish"]`, with its comment on the order moved to the script.
`deploy/Dockerfile.frontend.dockerignore` excludes everything but `web`, so
it needs `!deploy/publish`. The script is committed executable.

Tests: `internal/deployscripts` (unit tier, no Docker) holds criteria 1 to 10.
`internal/stagingcheck` (build tag `staging`, run by
`scripts/test e2e --deploy`) holds 11, with `docker run` on a volume made for
the test and removed at its end, and before it starts if an earlier run was
killed. CI's `staging` job has a budget of about five minutes, so the test
does not deploy. No test touches `nommie-staging`.

Documents:

- `docs/staging.md`: the paragraph on the publish step in "A deploy", which
  says that it removes nothing.
- `docs/rewrite/decisions.md`, D-47 "Publishing the frontend": the sub-point
  that says the publish step records each build's file list and when it was
  replaced.
- `docs/testing.md`: the description of `internal/deployscripts` in "Tiers",
  where it says what the script tests run against.
- `docs/setup/deployment-stream.md`: unit 4 built, step 9 finished but for the
  proof below, step 10's unit 1 next. The unit's entry also asks for a
  command that shows an environment's logs: remove that requirement, with
  no note in its place. It was dropped, since `docker logs` is enough.
- `docs/setup/handover-to-claude-code.md`: the deployment row of the tracks
  table and the order of work, nothing else.

## Open questions

None.

## Tasks

- [ ] `deploy/publish`, and the front end's image running it
- [ ] Tests from the criteria, by the `test-engineer`; then planted faults
- [ ] `scripts/test --unit`, `scripts/lint`, and `scripts/test e2e`, which a
      change in `deploy/` requires. It resets local staging
- [ ] The `code-reviewer`, with this plan and the branch
- [ ] `scripts/generate --check` and `scripts/vuln`
- [ ] The documents listed above
- [ ] In the summary, name what is left for public staging once the change has
      merged and CI has published its images: a new version, tagged and
      deployed when told to, after which `/.published` on the site lists the
      build's files. No file is due for removal there until thirty days after
      a build was replaced

## Notes
