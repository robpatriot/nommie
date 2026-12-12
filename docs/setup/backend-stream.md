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

`just dev` without Caddy, and the staging stack with it (D-44): Caddy, the
backend and Postgres in Docker on the development machine, from the
production images. Then delete the unmerged `spike-streaming` branch. The
complete game in a browser against two backends (step 7) runs on the
staging stack; how is to be discussed here, before anything is built.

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
