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

## Next: public staging

Local staging is built (`docs/staging.md`). Public staging is the same
stack reachable from the internet, a unit with its own design session.

Known:

- It serves port 443, forwarded by the router of the development
  machine's connection. That port is free there now and stays free: nothing
  else on that connection uses it.
- It signs in through Google. The server needs an https `PUBLIC_URL` and a
  client registered at Google with the redirect address `PUBLIC_URL`
  followed by `/api/auth/callback`. The fake provider cannot serve it: the
  server accepts a plain-http provider only for a site on this machine.
- It is a second stack, `nommie-staging`, deployed by
  `deploy/deploy staging`.
- Agreed on 2026-12-16, to keep the environments alike (D-06, D-44, D-47):
  - Public staging and production share one file of differences, with a
    file of values each. How `deploy/deploy` finds the two files is for
    the design session.
  - Every environment, local staging included, runs the custom Caddy image
    with its two plugins, from one Caddyfile. `acme_dns cloudflare` is a
    global option: Caddy uses it only for a public name, and gives
    `localhost` a certificate of its own. The `dynamic_dns` block is in a
    file the Caddyfile `import`s, supplied by each environment as a Swarm
    config and empty on local staging.
  - Credentials are in Swarm's secret store in every environment, local
    staging included (`scripts/staging` creates throwaway ones). The
    server reads a credential only from the file named by its `_FILE`
    variable, with no fallback to a plain one. `DATABASE_URL` holds a
    password: either it becomes a secret whole or the password leaves it.
    The fake provider needs the client secret too; it may keep taking it
    as a flag.
  - A check renders each environment with `docker stack config` and fails
    on any difference outside a list of allowed ones. It runs in an
    existing CI job: a new job's start-up would cost more than the check,
    and CI is not to grow by more than ten seconds.

To decide in its design session:

- The name.
- Check first: whether the Cloudflare DNS plugin starts with no token, as
  on local staging (if not, local staging is given a dummy one); and
  whether `import` works inside the Caddyfile's global options block (if
  not, the imported file holds the whole block).
- Whether the two database roles (D-47) come with it.
- `ALLOWED_EMAILS`, so that strangers cannot sign up.
- Docker Desktop hides callers' addresses on this machine, so every
  outside caller shares one rate limit there.
- Whether a deploy to it uses a clean build and a version tag.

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
