# Caddy takes a new Caddyfile by reload

## Goal

Today the Caddyfile and the two files it imports (`deploy/dynamic-dns.*`,
`deploy/grafana-site.*`) are Swarm configs on the Caddy service, so any
change to them changes the service's definition and Swarm replaces Caddy:
the site drops every connection while Caddy restarts, and a broken
Caddyfile leaves Caddy to Swarm's rollback, which can stall for a minute
with the site down (Caddy's ports are in host mode, so a restart task on
the broken definition blocks the rollback's task until Swarm's fixed
one-minute timeout).

After this unit, the deploy hands the files to the running Caddy and asks it
to reload. Caddy loads a valid set without dropping connections, or refuses
an invalid one and keeps serving the old, and the deploy fails within
seconds naming Caddy. A Caddy task is replaced only when its image or its
environment changes, and a Caddy that starts for any reason reads only a
set of files that has loaded before.

The skipped `TestDeployWithBrokenCaddyfileFails`
(`internal/stagingcheck/deploy_test.go`) is deleted and replaced by tests of
what the deploy does.

## Acceptance criteria

Staging (`internal/stagingcheck`, real Swarm on local staging):

1. A deploy from a copy of `deploy/` whose Caddyfile is broken (the
   skipped test's `"\nnot a directive {\n"` appended) exits non-zero in
   under 30 seconds. Its output names the Caddy service
   (`nommie-local_caddy`) and holds Caddy's own error for the file: the
   error `caddy reload` prints, which on Caddy v2.11.9 is expected to begin
   `adapting config using caddyfile`. The implementer confirms the wording
   by running the reload on the broken file by hand, and if it differs,
   the test checks the confirmed wording and Notes record it.
2. After that deploy: Caddy's task ids are those from before it; the
   publish job's run number is unchanged; the backends' task ids are
   unchanged (the main stack is unchanged, the images being the same); the
   lock is free; the page answers 200 through Caddy; the volume's
   `current` names the same set as before the deploy.
3. While that deploy runs, the page keeps answering 200 (asked at least
   once a second from before the deploy starts until it ends; no failed
   request).
4. After that deploy, the Caddy container is killed (`docker kill`); the
   container Swarm starts in its place serves the page with 200 within 30
   seconds.
5. A deploy from a copy of `deploy/` whose Caddyfile adds a response header
   of the test's own (for example `header X-Reload-Check <random value>`
   in the site block) succeeds; Caddy's task ids are those from before it;
   the page's response then carries that header with that value.
6. Each staging test above leaves the environment as an ordinary deploy
   from `deploy/` leaves it (its cleanup deploys from `deploy/` when it
   changed anything).
7. A deploy from a reset environment (`scripts/staging reset`, then
   `scripts/staging up`) serves the site, the Caddy volume starting
   empty. The staging suite's own start shows this; no new test is needed
   if it already starts from a reset stack.

Unit (`internal/deployscripts`, the fake Docker):

8. An ordinary deploy runs, in this order: the main stack's update and its
   wait, Caddy's reload, the publish job. A rollback-order deploy runs: the
   publish job, the main stack's update and its wait, Caddy's reload.
9. A refused reload fails the deploy with exit 1; stderr names the Caddy
   service and holds the reload's own error output; no later step runs
   (in an ordinary deploy, no publish; in either order, no site check and
   no wait for the poller); the lock is released.
10. A refused reload in a deploy started by a person (DEPLOY_STARTED_BY
    unset or `manual`) says that the environment is held and how to lift
    it (`deploy/resume <environment>`), as a failed update does today. One
    started automatically does not say so.
11. A refused reload leaves `current` as it was and removes the set it
    copied, unless that set is the one `current` names.
12. An accepted reload points `current` at the new set and removes every
    other set from the volume.
13. A deploy whose set is the one `current` already names copies nothing,
    still asks Caddy to reload (Caddy itself skips an unchanged
    configuration), and on success does not write `current` and removes
    nothing from the volume.
14. With no `current` in the volume (a first deploy), the deploy copies the
    set, reloads and points `current` at it, as on any deploy.
15. When the stack has not exactly one running Caddy container on the
    daemon's host, the deploy fails naming Caddy and runs no later step.
16. The main stack renders without CADDYFILE_HASH, DYNAMIC_DNS_HASH or
    GRAFANA_SITE_HASH, and the Caddy service names no config
    (`scripts/check-environments` and the existing render checks pass).

## Decisions

1. **The deploy copies the files into a named volume on Caddy's container
   and reloads Caddy with `docker exec`.** ADR (new record).
   - The three files stop being Swarm configs. The Caddy service mounts a
     named volume, `caddy-config`, at `/etc/caddy`. The deploy copies the
     files into it through the running container and runs `caddy reload`
     inside the container.
   - Caddy's admin endpoint is on, at `localhost:2019` inside Caddy's own
     network namespace, replacing `admin off`. Nothing on the stack's
     network or the host's published ports reaches it; only a process in
     Caddy's container does, which `docker exec` is.
   - Every file and folder in the volume is owned by root and not writable
     by Caddy's user (65532): Caddy only reads them. Writes go through
     `docker exec -u 0` (or `docker cp`, which writes as root).
   - No new privilege: the deploy already drives Docker fully (stack
     deploys, `docker run --network host`, the host's socket in the
     deployer and the poller).
   - Rejected: a job stack, like the publish step, that writes the volume
     (an extra stack and wait, and the reload still needs `docker exec`);
     Caddy's `--watch` (documented for development only, and it gives the
     deploy no signal that a reload failed); a bind mount of a host folder
     (the host would need a folder made and owned for it, and the deploy
     may run on another machine).
2. **Caddy starts from a `current` pointer that moves only after a
   successful reload; a first deploy starts Caddy empty and reloads it like
   any other.** ADR (same new record).
   - Each set of files sits in a folder of its own named after a hash of
     its contents: `/etc/caddy/<hash>/{Caddyfile,dynamic-dns,grafana-site}`,
     the latter two copied from the environment's `dynamic-dns.<differences>`
     and `grafana-site.<differences>`. `/etc/caddy/current` is a file
     holding the name of the set last loaded. The Caddyfile imports the
     other two by paths relative to itself.
   - Caddy's image starts Caddy from the set `current` names, or, when
     there is no `current`, with an empty configuration (admin endpoint
     only, serving nothing).
   - A deploy copies its set into a new folder (under a temporary name,
     renamed once complete), reloads from it, and on success replaces
     `current` by a rename, then removes every other set. On refusal it
     removes the folder it made and fails. It never removes the set
     `current` names.
   - Rejected: Caddy's `--resume` (the saved configuration has environment
     values such as the site's address baked in, so a Caddy replaced for a
     new address would start on the old one, and it needs a second
     volume); one fixed path overwritten on each deploy (a refused file
     would stay there and the next start would read it).
3. **The reload runs right after the main stack converges; a refusal fails
   the deploy like any other step.**
   - Ordinary order: main stack, reload, publish. Rollback order: publish,
     main stack, reload.
   - After the main stack, because on a first deploy Caddy exists only
     then, and a new Caddy image's task is the one reloaded, so a Caddyfile
     that needs the new image's plugin loads.
   - A refusal: exit 1, naming Caddy with its error, no later step, lock
     released. A person's deploy is then held without any new mechanism:
     the main stack's update succeeded and set `nommie.started-by=manual`,
     and no rollback restores the label; the deploy says that it is held.
     An automatic deploy whose reload is refused is not tried again, as
     with any failed automatic deploy.
   - Rejected: reloading before the main stack, to stop before anything
     changes (no Caddy on a first deploy, and a Caddyfile needing the new
     image's plugin would be refused by the old image). Accepted cost: a
     refused Caddyfile leaves the backends on the new version with Caddy on
     the old files, as a Caddy rollback does today.
4. **Swarm's rollback stays on Caddy and covers its image alone; tests prove
   what the deploy does, not what Swarm does.** ADR, amends record 64 (its
   consequence about Caddy's rollback stalling applies to a change of
   Caddy's image or environment only). ADR, amends record 62 (its
   consequence says a deploy replaces Caddy when its Caddyfile changed;
   it is replaced when its image or environment changes).
   - The one-minute stall can still follow a broken Caddy image. Accepted:
     the image changes only when `deploy/Dockerfile.caddy` does.
   - The skipped staging test is deleted. Its assertions on Swarm restoring
     Caddy's definition are not carried over; the existing unit tests cover
     the deploy's handling of a rollback.
5. **Swarm configs left behind are not removed.** Configs named
   `nommie-<environment>_caddyfile-*`, `_dynamic-dns-*` and
   `_grafana-site-*` from earlier deploys stay in the swarm until removed
   by hand; they are small and unused. No cleanup code.

## Affected

### Binding

- `deploy/stack.yaml`: the Caddy service mounts the named volume
  `caddy-config` at `/etc/caddy` and names no config; the configs
  `caddyfile`, `dynamic-dns` and `grafana-site` and the variables
  CADDYFILE_HASH, DYNAMIC_DNS_HASH and GRAFANA_SITE_HASH are gone, from the
  stack and from its header comment's list. `failure_action: rollback`
  stays on Caddy.
- `deploy/Caddyfile`: admin endpoint on `localhost:2019`, not off; imports
  `dynamic-dns` and `grafana-site` relative to the Caddyfile's folder.
- `deploy/Dockerfile.caddy`: the image starts Caddy from `current`, or
  empty without it (Decision 2). The image still runs as 65532. The start
  script and the empty configuration are written by the Dockerfile itself
  (a heredoc or `printf` in a `RUN`), not copied from files: the image's
  tag is a hash of the Dockerfile alone, computed in `scripts/build-images`,
  `deploy/deploy`, `scripts/publish-images` and `scripts/publish-version`,
  and `deploy/Dockerfile.caddy.dockerignore` admits nothing. Both stay as
  they are.
- `deploy/deploy`: the reload step of Decision 3 with the behaviour of
  criteria 8 to 15; the hash variables gone; the header comment's list of
  steps describes the reload.
- `scripts/check-environments`: no hash variables, and the two `ALLOWED`
  patterns `'^configs\.dynamic-dns\.file$'` and
  `'^configs\.grafana-site\.file$'` removed, since no config remains for
  them to match. `internal/stagingcheck/pollerstack_test.go`: no hash
  variables.
- `internal/stagingcheck/deploy_test.go`: `TestDeployWithBrokenCaddyfileFails`
  and its helper `caddyConfigs` deleted; criteria 1 to 6 as new tests.
- `internal/deployscripts`: criteria 8 to 16 as tests. The fake Docker
  (`fakedocker_test.go`) models Caddy's volume as a folder of its state, so
  that tests assert on what the volume holds, not on command text:
  - `docker ps` filtered on the Caddy service's label answers one running
    container by default, so every existing successful-deploy test still
    passes; a test can set none or two (criterion 15).
  - `docker exec` against that container runs the step's own commands
    (`sh -c`, `tar`, `cat`, `mv`, `rm`) with `/etc/caddy` mapped to the
    folder; `caddy reload` succeeds by default, or fails with output a test
    sets (criteria 9 to 11).
  - A test seeds the folder to stand for an earlier deploy: a set and a
    `current` naming it (criteria 11 to 13), or nothing (criterion 14).
  - Each `docker exec` is recorded with the existing call log, so that the
    order in criterion 8 is read from it.
- Must not change: the order and behaviour of every other step; the lock;
  the hold for a failed update; `deploy/ask-site`; Caddy's served routes.
- Documents: `docs/staging.md` ("Caddy's image", "What Caddy serves" and
  the description of a deploy's steps) describes the volume, `current` and
  the reload; `docs/setup/deployment-stream.md` loses the section "Caddy
  takes a new Caddyfile by reload" and its item in the list of what comes
  next, and records the stall that remains for a broken Caddy image only
  if not in record 64; `docs/setup/handover-to-claude-code.md` changes only
  its deployment status line and order of work. `docs/setup/test-speed.md`
  belongs to another track and is left as it is, though its measurement
  names the deleted test. ADRs: one new record
  (Decisions 1 and 2), records 62 and 64 amended.

### Suggested shape

- Caddy's start, a small `sh` script in the image (the stock Caddy image is
  Alpine, with BusyBox):

  ```sh
  #!/bin/sh
  set -eu
  if [ -f /etc/caddy/current ]; then
    exec caddy run --adapter caddyfile --config "/etc/caddy/$(cat /etc/caddy/current)/Caddyfile"
  fi
  exec caddy run --config /usr/share/nommie-caddy/empty.json
  ```

  `empty.json` holds `{}`, which runs the admin endpoint at its default,
  `localhost:2019`. Remove the stock `/etc/caddy/Caddyfile` in the image so
  that a new volume, which Docker fills from the image's folder, starts
  holding nothing of it.
- Caddy resolves a relative `import` against the importing file's folder.
  Confirm this on the pinned version; if it resolves against the working
  directory instead, run Caddy and the reload with the set's folder as the
  working directory.
- In `deploy/deploy`, `reload_caddy`:
  1. Build the set in a temporary folder: `Caddyfile`,
     `dynamic-dns.$DIFFERENCES` as `dynamic-dns`, `grafana-site.$DIFFERENCES`
     as `grafana-site`. Its name is the first twelve hex characters of a
     SHA-256 over the three files in that order.
  2. Find the container:
     `docker ps -q --filter label=com.docker.swarm.service.name=${STACK}_caddy --filter status=running`;
     exactly one, or fail.
  3. Read `current` (`docker exec <id> cat /etc/caddy/current`, empty when
     missing).
  4. If the set is not already in the volume:
     `tar -C <tmp> -c . | docker exec -i -u 0 <id> sh -c 'mkdir /etc/caddy/.<hash>.tmp && tar -x -C /etc/caddy/.<hash>.tmp && chown -R 0:0 /etc/caddy/.<hash>.tmp && chmod -R a+rX,go-w /etc/caddy/.<hash>.tmp && mv /etc/caddy/.<hash>.tmp /etc/caddy/<hash>'`.
  5. `timeout $STEP_TIMEOUT docker exec <id> caddy reload --adapter caddyfile --address localhost:2019 --config /etc/caddy/<hash>/Caddyfile`,
     capturing its output.
  6. Accepted, when the set is the one `current` already named: nothing
     more. Accepted otherwise: `docker exec -u 0 <id> sh -c 'echo <hash> > /etc/caddy/.current.tmp && mv /etc/caddy/.current.tmp /etc/caddy/current'`,
     then remove every entry of `/etc/caddy` but `current` and `<hash>`.
     Refused: remove `/etc/caddy/<hash>` unless it is the set `current`
     names; log `caddy refused the new configuration: <output>` naming
     `${STACK}_caddy`; when DEPLOY_STARTED_BY is manual, log the held
     message `hold_after_failure` logs; exit 1.
- In `update_main`, call `reload_caddy` after `wait_converged` succeeds, so
  that both orders get it in the right place.
- Staging tests: reuse `deployFrom`, `copyDir`, `serviceTasks`,
  `runningContainer`, `jobIteration`, `requireNoConfig`, `lockConfig` and
  `pageStatus` (keep `pageStatus`). Read `current` with
  `docker exec <caddy container> cat /etc/caddy/current`.

## Open questions

None.

## Tasks

- [ ] Caddy's image: start script, empty configuration, stock Caddyfile removed.
- [ ] `deploy/Caddyfile`: admin endpoint, relative imports (confirm Caddy's resolution).
- [ ] `deploy/stack.yaml`: volume, configs and hash variables removed.
- [ ] `deploy/deploy`: reload step, hash variables removed, header comment.
- [ ] `scripts/check-environments`, `pollerstack_test.go`: hash variables removed.
- [ ] Fake Docker: what the reload step calls.
- [ ] Unit tests for criteria 8 to 16.
- [ ] Staging tests for criteria 1 to 6; skipped test and `caddyConfigs` deleted; criterion 7 confirmed.
- [ ] Documents: `docs/staging.md`, `docs/setup/deployment-stream.md`, handover status line and order of work.
- [ ] ADRs: new record for Decisions 1 and 2; records 62 and 64 amended.
- [ ] `scripts/generate --check`, `scripts/vuln`, `scripts/test e2e` (this unit changes `deploy/` and a Dockerfile).
- [ ] Review by `code-reviewer`.

## Notes
