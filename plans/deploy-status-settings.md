# deploy-status-settings

## Goal

`deploy/scripts/status <environment>` (and the deployer's `status`) shows
every setting in effect in one place, beside what runs: the environment's
stored values, each marked when the next deploy will change it; whether the
secrets the stack needs exist; and what the deploy worked out that `status`
does not show yet, the registry and the number of backends. Today the values
need `values show` and the secrets `docker secret ls`, and neither says
whether a value stored by `values set` has reached the services.

## Acceptance criteria

The output stays lines of `name: value` on standard output, exit 0, and
`status` stays read-only: every Docker call is an inspection or a listing,
and it takes no lock.

1. **The rows, in order.** `environment`, `running`, `version`, `held`,
   `polling`, `highest`, `last automatic`, `last automatic result` as today,
   then `registry`, `backends`, `secrets`, `values`, then one row for each
   `SITE_` variable stored, in the order `deploy/public.env.example` lists
   them. The `accepts` row is gone; every other existing row keeps its
   meaning, and `highest` is still worked out from the stored
   `SITE_ACCEPTS`, `unknown` both when nothing is stored and when the
   stored values cannot be read.
2. **`registry`** is the part of the backend service's image before
   `nommie-backend:`, without its final `/` (for example
   `ghcr.io/owner`); `none` when the image has no registry (built on the
   host); `-` when no backend service exists; `unknown` when the services
   cannot be listed or the backend cannot be inspected.
3. **`backends`** is the number of replicas the backend service wants;
   `-` when no backend service exists; `unknown` when the services cannot
   be listed or the backend cannot be inspected.
4. **`secrets`** checks each secret named in the top-level `secrets:` of
   `deploy/stack.yaml`, as `nommie-<environment>_<name>`:
   - `all present` when the swarm has every one, and when `stack.yaml`
     names none;
   - `missing <name>, <name>` naming those absent by their short name
     (`google_client_secret`), in the order `stack.yaml` lists them;
   - `unknown` when the swarm's secrets cannot be listed.
   Local staging is checked the same way. A secret added to the
   `secrets:` of `stack.yaml` is checked with no change to `status`.
   No secret's contents are read.
5. **`values`** is `stored`; `none stored` when the swarm has no config
   `nommie-<environment>_values`; `unknown` when the configs cannot be
   listed or the stored config cannot be read; `-` for local staging. The
   `SITE_` rows appear only with `stored`.
6. **A `SITE_` row** is `SITE_<NAME>: <value>`, the stored value, when the
   value in effect is the same. When it differs, the row is
   `SITE_<NAME>: <in effect> -> <stored>`. The value in effect is read from
   the environment setting of the running service that `stack.public.yaml`
   passes the variable to, with any text `stack.public.yaml` puts around it
   removed: `SITE_HOST` from the backend's `PUBLIC_URL` without
   `https://`, `SITE_ACCEPTS` from the poller's `ACCEPTS`, and so on.
   Where a variable reaches more than one service (`SITE_HOST` reaches the
   backend and Caddy), the first service in `stack.public.yaml` is read.
   - When `stack.public.yaml` passes the variable to no service, or the
     service that holds it does not exist, the row is the stored value
     alone, with no arrow.
   - When the services cannot be listed, or the service exists but cannot
     be inspected, the row is `unknown -> <stored>`.
   - When the service exists without that setting, the row is
     `unset -> <stored>`.
7. **A `SITE_` variable added** to `deploy/public.env.example` and passed
   to a service in `stack.public.yaml` is shown and compared with no change
   to `status`: the mapping from variable to service and setting is read
   from `stack.public.yaml` at run time.
8. **`SITE_ALLOWED_EMAILS`** shows a count, never the list:
   - Entries are read as the backend reads them: the comma-separated parts,
     with surrounding spaces removed and in lower case, each counted once
     (`a@x.com,A@x.com` is 1 entry); a `*@domain` rule is one entry. A
     value of nothing but spaces and commas has none.
   - A side alone is `<n> entries`, `1 entry`, or
     `empty, anyone may sign up` with none.
   - When the value in effect differs from the stored one, the row is
     `<in effect> -> <stored>`, the stored side being the bare number
     (`15`), or `empty, anyone may sign up`; then `, adds a, b` and/or
     `, removes c`, each list in the order its entries first appear in its
     own value, written as compared (trimmed, lower case), adds before
     removes. For example
     `SITE_ALLOWED_EMAILS: 14 entries -> 15, adds new@example.com` and
     `SITE_ALLOWED_EMAILS: 2 entries -> empty, anyone may sign up, removes a@example.com, b@example.com`.
   - When the two values differ as text but hold the same entries, the row
     ends `, same entries` (for example `2 entries -> 2, same entries`):
     the next deploy still replaces the backends.
   - With an `unknown` or `unset` side in effect, the stored side is
     written as a side alone: `unknown -> 15 entries`,
     `unset -> empty, anyone may sign up`; no adds or removes.
9. **Local staging** prints `registry` (`none` for images built on the
   host), `backends`, `secrets`, `values: -` and no `SITE_` rows.

## Decisions

- **Stored value, with an arrow from the value in effect.** Rejected:
  stored values alone, which look applied after `values set` before a
  deploy; values in effect alone, which hide a pending change; both on
  separate rows, which doubles the output to show a difference that is
  nearly always empty.
- **The allowlist as a count, with what changes.** The list can be long,
  and two long lists either side of an arrow hide the one email that
  changed. `values show` still prints it whole.
- **Secrets as one row.** Four rows would mostly say `present`; the fault
  worth seeing is a missing secret, which makes the next deploy fail.
  Rejected: names only, where a missing one silently does not appear; the
  date each was made, which nothing uses.
- **Only `registry` and `backends` added from what the deploy works out.**
  The backend's tag, the labels and the poller's replicas are shown already
  (`running`, `version`, `held`, `polling`); the stack's name is always
  `nommie-<environment>`; Caddy's tag is a hash of `Dockerfile.caddy` and
  follows from the version.
- **The `accepts` row removed.** It would repeat the stored
  `SITE_ACCEPTS`, and could appear to disagree with that row during a
  pending change. Nothing reads `status` by row name; the deployer passes
  its output through.
- **The mapping from variable to setting read from `stack.public.yaml`.**
  A table in `status` would be a second copy that silently goes stale when
  a variable is added. Rejected: labelling services with the values
  deployed, which adds state to every deploy for one command's sake.
- **The secrets' names read from `deploy/stack.yaml`**, for the same reason.
  The job stacks' secrets are a subset of the main stack's.
- No ADR: the output of an operator's command, described in
  `docs/deployment.md`.

## Affected

### Binding

- `deploy/scripts/status`: the rows of the criteria; its header comment
  lists every row and its values, as today. The deployer runs it, so its
  `status` prints the same; the header comment of `deploy/scripts/deployer`
  says what `status` shows, and gains the settings.
- Unchanged: the exit codes, the usage line, the note on standard error
  after a failed automatic deploy, and `status` changing nothing.
- `docs/deployment.md`: "Where each setting comes from" says that `status`
  shows the values with what the next deploy changes, the secrets and what
  the deploy worked out, and the Commands table describes `status` as
  showing them.
- `docs/setup/deployment-stream.md`: the section "Proposed improvement"
  removed; `docs/setup/handover-to-claude-code.md`: the deployment row's
  status no longer names the proposal.

### Suggested shape

- In `status`, after the existing questions:
  - `registry` and `backends` from `docker service inspect` of the backend
    (`.Spec.TaskTemplate.ContainerSpec.Image`, and `backend_replicas` in
    `deploy/scripts/environment-state`).
  - `secrets`: the names from `stack.yaml` with
    `sed -n '/^secrets:/,/^[a-z]/s/^ *name: \${STACK:?}_//p'`, compared
    with one `docker secret ls --format '{{.Name}}'`, each in full
    (`grep -qxF`), as `environment-state` does for configs.
  - The mapping: walk `stack.public.yaml`, tracking the service of each
    two-space-indented key under `services:`, and for each line
    `SETTING: <before>${SITE_X…}<after>` record SITE_X → service, setting,
    before, after, keeping the first. The forms in use are `${X:?}` and
    `${X?}`.
  - Whether `nommie-<environment>_values` exists from `listed config` in
    `environment-state`; then its contents as `values show` reads them.
  - Whether each service exists from one `docker service ls` (as
    `listed`), then one
    `docker service inspect <service> --format '{{range .Spec.TaskTemplate.ContainerSpec.Env}}{{println .}}{{end}}'`
    per service needed, one `NAME=value` per line; a value may hold `=`.
  - The allowlist's comparison in bash with associative arrays.
- `internal/deployscripts/status_test.go`: `statusWant` gains the new rows
  and loses `accepts`; a test for each case of criteria 2 to 9. The stage
  that `newStage` makes writes `deploy/stack.yaml` and
  `deploy/stack.public.yaml` empty, and the deploy's tests rely on that:
  leave `newStage` as it is, and have the status stage copy the real two
  files into its tree (a helper in `fakedocker_test.go`, the lead
  session's). Criterion 7 is tested by adding a variable to the stage's
  copies of `public.env.example` and `stack.public.yaml`; criterion 4's
  last point by adding a secret to the copy of `stack.yaml`.
- `internal/deployscripts/fakedocker_test.go`: a kept service gains an
  environment (`service.Env`, `NAME=value` lines, answered for a
  `ContainerSpec.Env` format in place of the fixed Caddy answer when the
  service is kept with one; a service kept without one, or not kept,
  answers as today), and `secret ls` lists secrets
  kept under the state (`engine.addSecret`), failing under
  `DOCKER_FAIL=secret:ls`. The existing fixed answer for Caddy's
  `SITE_ADDRESS` stays for the deploy's tests that rely on it.

## Open questions

None.

## Tasks

- [ ] The fake Docker: services' environment, `secret ls`, and copying the
      real stack files into a stage (helpers, so the lead session's).
- [ ] Tests from the acceptance criteria, by the `test-engineer`, as
      `docs/testing.md` says under "Who writes the tests"; it is named
      `status_test.go`, whose existing tests change.
- [ ] `deploy/scripts/status`: the new rows, the `accepts` row removed, the
      header comment.
- [ ] `docs/deployment.md`.
- [ ] `docs/setup/deployment-stream.md` and the handover's deployment row.
- [ ] `scripts/test backend --unit -- ./internal/deployscripts`, then
      `scripts/test`, `scripts/generate` run twice changing nothing the
      second time, and `scripts/vuln`.

## Notes
