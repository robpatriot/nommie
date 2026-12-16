# Back end: the rest of step 6

Step 6 is the API and sign-in, planned as nine pull requests, all built;
the ninth's second unit is local staging (`docs/staging.md`). They are
described in `docs/api.md`, `docs/live-updates.md`, `docs/ai-turns.md`,
`docs/sign-in.md` and `docs/web-app.md` ("Running it"), with the records
in `docs/adr/`. This file holds what is left.

Read before working here: the decisions D-09, D-20, D-24 to
D-29, D-32 and D-41. In each pull request,
go through the matching sections of
`docs/rewrite/v2-reference/v2-test-scenarios.md` (D-41).

Propose each pull request's approach before building it, and raise its open
points then.

## Public staging

Built (`docs/staging.md`): the stack `nommie-staging`, deployed by
`deploy/deploy staging` with its values in the git-ignored
`deploy/staging.env`. With it came what makes the environments alike: one
custom Caddy image and Caddyfile everywhere, every credential read from a
file and held in Swarm's secret store, the backend connected as the
restricted role `nommie_app`, the shared file `deploy/stack.public.yaml`,
and `scripts/check-environments`. The sign-in callback became
`/api/auth/callback/google`.

Every checkout does this once after the change merges:

- Take the new lines of `.env.example` into `.env`: `DATABASE_URL` loses
  its password and names `nommie_app`, `DATABASE_PASSWORD_FILE`,
  `DATABASE_OWNER` and `DATABASE_OWNER_PASSWORD_FILE` are added, and
  `GOOGLE_CLIENT_SECRET` becomes `GOOGLE_CLIENT_SECRET_FILE`. Then
  `just migrate`, which creates the role.
- Run `just staging-reset` once on the machine: Caddy's old volume belongs
  to root, and the new image runs as 65532.

The public staging site itself is first deployed by hand from a clean
`main` after the merge (`docs/staging.md`, "Public staging").

Carried from step 6, still open: a stream stuck sending to a caller that
stopped reading without closing is not ended by shutdown, which then takes
its full ten seconds and exits with an error. Accepted: behind Caddy the
caller is always Caddy, which reads. A write deadline on each send would
cure it, and needs the response writer passed to the stream. Look again if
it is ever seen.

`TestSignOutOverHTTP` failed once on 2026-12-15 because its sign-in failed;
why is not known. A test sign-in that fails now stops its test and shows the
service's log: if it happens again, start from that log.

## Learned the hard way

- A test's changes share one transaction, so the database's `now()` is the
  same instant for all of them. A time that orders a list must come from
  the change's instant (`at`), or a test cannot set the order. The end of
  a game does; the start and the creation still use `now()`, since
  nothing orders by them.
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
