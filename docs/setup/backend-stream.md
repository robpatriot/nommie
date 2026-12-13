# Back end: the rest of step 6

Step 6 is the API and sign-in, planned as nine pull requests. The first
eight and the ninth's first unit, `just dev`, are built, described in
`docs/api.md`, `docs/live-updates.md`, `docs/ai-turns.md`,
`docs/sign-in.md` and `docs/web-app.md` ("Running it"), with the records
in `docs/adr/`. This file holds what is left.

Read before working here: the decisions D-07 to D-11, D-18 to D-21, D-24 to
D-29, D-32 and D-41. In each pull request,
go through the matching sections of
`docs/rewrite/v2-reference/v2-test-scenarios.md` (D-41).

Propose each pull request's approach before building it, and raise its open
points then.

## Ninth pull request, second unit: the staging stack

Caddy, the backend and Postgres in Docker on the development machine, from
the production images, on Docker Swarm as production does. Design it from
the Swarm spike's findings in `deployment-stream.md` and its files on the
unmerged branch `spike-swarm`. Once the stack is built, delete the unmerged
spike branches, `spike-swarm` and `spike-streaming`. The complete game in a
browser against two backends (step 7) runs on the staging stack; how is to be discussed here,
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
