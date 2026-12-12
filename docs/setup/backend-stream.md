# Back end: the rest of step 6

Step 6 is the API and sign-in, planned as nine pull requests. The first
eight are built, the seventh in three parts and the eighth in two units
(settings, then admin); what they built is described in
`docs/api.md`, `docs/live-updates.md`, `docs/ai-turns.md` and
`docs/sign-in.md`. This file holds what is left.

Read before working here: the decisions D-07 to D-11, D-18 to D-21, D-24 to
D-29, D-32 and D-41. In each pull request,
go through the matching sections of
`docs/rewrite/v2-reference/v2-test-scenarios.md` (D-41).

Propose each pull request's approach before building it, and raise its open
points then.

## Seventh pull request, third part: finished games (D-26)

Built: `LobbyService.ListFinishedGames`, described in `docs/api.md` and
recorded in D-15, D-20 and D-26. O-38 is deleted. Nothing is left of it for
the back end. Learned on the way:

- A test's changes share one transaction, so the database's `now()` is the
  same instant for all of them. A time that orders a list must come from
  the change's instant (`at`), or a test cannot set the order. The end of
  a game now does; the start and the creation still use `now()`, since
  nothing orders by them.

Next: step 7, fifth step, moves (`frontend-stream.md`). The eighth pull
request follows the front end's sixth step, as the order of work in the
handover says.

## Eighth pull request, first unit: settings and the display name (D-27)

Built: `UserService.SetDisplayName` and `SetSetting`, the settings in
`GetMe`, the `account` message first on every user stream and again on a
change, and the announcement that a user changed. Described in
`docs/api.md` and `docs/live-updates.md`; the stream's account and the one
call for a setting are recorded in `docs/adr/`. The package
`internal/account` holds a person's own account and the rule for a display
name, which sign-in uses too.

Next: the second unit, admin, in a design session of its own.

## Eighth pull request, second unit: admin

Built: `AdminService` (`SearchUsers`, `GrantAdmin`, `RevokeAdmin`,
`ListAuditLog`), the `admin_audit` table, the bootstrap admin's entry at
sign-in, and `DeleteGame` widened to admins. Described in `docs/api.md`
("Admin" and "Deleting a game"), `docs/sign-in.md` and
`docs/live-updates.md`; the audit log's scope and the one delete call are
recorded in `docs/adr/` (0003, 0004), and D-11, D-17, D-20 and D-24 are
brought up to date. The package `internal/admin` holds the search, the
grant and revoke, and the log's reading; the game service writes an
admin deletion's entry itself.

- No last-admin rule exists: an admin cannot revoke their own role, and
  the caller's flag is read again under `storage.LockAdmins`, so the
  caller always remains an admin.
- The front end's admin page, and the game page's delete button for an
  admin, are step 7's eighth step.

Next: the ninth pull request.

## Ninth pull request: running it all together

Two units: `just dev` without Caddy, then the staging stack with it
(D-44).

### First unit: `just dev`

Built: `just dev` and `scripts/dev`, described in `docs/web-app.md`
("Running it"); D-44 is brought up to date. `scripts/fakeidp` holds what
the `fakeidp` recipe ran, and `scripts/pretty-logs` honours `FORCE_COLOR`
and outlives a `SIGTERM` to its group. Learned on the way:

- `just` 1.21 catches `SIGTERM`, and when the command it runs dies of the
  signal it prints `error: Recipe ... terminated`, depending on timing. So
  `scripts/dev` runs the three commands itself, not their recipes.
- `just` 1.21 exits 130 after Ctrl-C even when its recipe exits 0, and
  prints no error; `scripts/dev` itself exits 0. It also ignores
  `NO_COLOR` for its echo of a recipe's command lines: only `--color`
  turns that off. Both were accepted.
- Vite 8.4 refuses a second dev server for the same project folder. Two
  worktrees are separate folders, so it does not arise between checkouts;
  a check that runs two `just dev` in one folder needs `--bypass-lock` on
  the second's dev server.
- `just` runs each recipe line with `sh -cu`, so that `sh`'s command line
  ends with the script's name too. Find `scripts/dev` by the port its
  programs listen on, not by its name.

Next: the second unit, in a design session of its own.

### Second unit: the staging stack

Caddy, the backend and Postgres in Docker on the development machine, from
the production images. It runs on Docker Swarm, as production does, and
waits for the deployment track's Swarm spike (`deployment-stream.md`). Then delete the unmerged `spike-streaming` branch,
once that is confirmed. The complete game in a browser against two
backends (step 7) runs on the staging stack; how is to be discussed here,
before anything is built. Points for its design session, none decided:

- How staging signs people in: the fake identity provider as a container
  that both the browser and the backends reach at one address, which would
  mean letting it listen beyond loopback inside its container, or a real
  client at Google.
- Whether staging serves `https` with Caddy's own certificate.
- Whether the Caddy image carries the two production plugins yet.
- How the number of backends is set, and how Caddy finds them.
- Whether CI builds the images and checks the stack.

Already settled, to carry into it:

- Forward `/api` alone. The readiness endpoint runs a query on every
  request and has no limit, so `/healthz` and `/readyz` stay off the public
  side (D-06).
- Set `TRUSTED_PROXIES` to `private` behind Caddy (D-21); it is unset in
  development, where the dev server passes calls on and adds no
  `X-Forwarded-For`.
- A stream stuck sending to a caller that stopped reading without closing
  is not ended by shutdown, which then takes its full ten seconds and exits
  with an error. Accepted (D-21): behind Caddy the caller is always Caddy,
  which reads. A write deadline on each send would cure it, and needs the
  response writer passed to the stream. Look again here if it is ever seen.

## Not yet placed

- **The sign-in endpoints have no time limit.** They are plain HTTP
  handlers outside the interceptor. Raise it when work next touches them.
- **The engine's events carry details nobody reads.** Their only readers
  are the storage writer and the check that anything changed. Remove what
  neither reads (whether a player who left was removed, and the like) and
  update the engine's tests, as a small change of its own. Keep a finished
  game's totals and winners: finished games give them a reader. `AIDue`
  and `Waited` on a change do not come from the events.
- **Whether to store when an AI played a seat for a human who had left**
  (O-40). A replay shows what each seat did, not who was in it at the time.
