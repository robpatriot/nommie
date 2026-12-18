# Back end: the rest of step 6

Step 6 is the API and sign-in, described in `docs/api.md`,
`docs/live-updates.md`, `docs/ai-turns.md`, `docs/sign-in.md`,
`docs/web-app.md` ("Running it") and `docs/staging.md`, with the records in
`docs/adr/`. This file holds what is left.

Read before working here: the decisions D-09, D-20, D-24 to
D-29, D-32 and D-41. In each pull request,
go through the matching sections of
`docs/rewrite/v2-reference/v2-test-scenarios.md` (D-41).

Propose each pull request's approach before building it, and raise its open
points then.

## Open

- A stream stuck sending to a caller that stopped reading without closing
  is not ended by shutdown, which then takes its full ten seconds and exits
  with an error. Accepted: behind Caddy the caller is always Caddy, which
  reads. A write deadline on each send would cure it, and needs the
  response writer passed to the stream. Look again if it is ever seen.
- `TestSignOutOverHTTP` failed once because its sign-in failed; why is not
  known. A test sign-in that fails now stops its test and shows the
  service's log: if it happens again, start from that log.
