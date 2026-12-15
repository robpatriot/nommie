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
- It is a second stack, `nommie-staging`, with `deploy/stack.staging.yaml`
  and `deploy/migrate.staging.yaml`, deployed by `deploy/deploy staging`.

To decide in its design session:

- The name, and how its DNS record follows a changing address.
- How the certificate is obtained: Caddy's own challenge on port 443 with
  the stock image, or the Cloudflare DNS challenge with the custom image
  and its two plugins (D-06).
- Credentials in Swarm's secret store, which needs the server to read a
  setting from a file named by a variable ending in `_FILE` (D-47).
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
