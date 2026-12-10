# Back end: the rest of step 6

Step 6 is the API and sign-in, planned as nine pull requests. The first six
and the first two parts of the seventh are merged; what they built is
described in `docs/api.md`, `docs/live-updates.md`, `docs/ai-turns.md` and
`docs/sign-in.md`. This file holds what is left.

Read before working here: the decisions D-07 to D-11, D-18 to D-21, D-24 to
D-29, D-32 and D-41, and the open item O-38. In each pull request,
go through the matching sections of
`docs/rewrite/v2-reference/v2-test-scenarios.md` (D-41).

Propose each pull request's approach before building it, and raise its open
points then.

## Seventh pull request, third part: finished games (D-26)

Next. Nothing is built. Part of the approach is agreed and the rest is
drafted. Do not plan it afresh: confirm what is agreed and raise the open
points.

Agreed:
- One unary call, `ListFinishedGames`, in `LobbyService`
  (`proto/nommie/v1/lobby.proto`). It returns a page at a time, newest
  first: ordered by the time a game ended, then by id to break ties.
  The lobby asks for five and the history page for more.
- It lists finished games in which the user holds a seat row, which
  includes games they left part-way. Abandoned games are left out, and
  so are games the user only watched.
- Each entry: the game's id, name and end time; the four seats
  (`Occupant`), each with its final score and whether it won; and the
  response carries what fetches the next page.
- **The engine decides the winner, and no query or service code may**
  (D-12, D-15): a win is a rule (the highest total; ties share it).
  Summing round scores in SQL would be fast enough, so speed is not the
  reason for any choice below.

Open, to settle one at a time, in this order, each before building:
1. **Where the result lives (O-38).** An earlier session agreed
   columns on `game_seats`; that was questioned and reopened before
   anything was built. Three options:
   - **A. Two columns on `game_seats`**, `final_score` and `won`, both
     nullable with a check that they are set or empty together. The
     smallest change, but it mixes seating with results, leaves the
     columns empty for every unfinished game, and is safe only because
     `writeSeats` (`internal/storage/save.go`), which deletes and
     rewrites seat rows when who sits where changes, never runs after a
     game has finished. The waiting marker already had to be carried
     across that rewrite by hand.
   - **B. A new table, `game_results`** (game id, seat, score, won):
     four rows inserted when the game finishes. It follows
     `round_scores`, where a row exists only once its value is final:
     nothing is nullable and the rewrite cannot touch it. The list
     query gains a join. Recommended.
   - **C. Store nothing.** The query reads the round rows, and Go adds
     them up and asks the engine who won, which needs the engine to
     expose its winner rule as a plain function. Up to 104 rows a game,
     about 5,000 for a page of 50. Under C, the removal of unread event
     details set aside below may drop the totals and winners from
     `GameFinished` too, since nothing would read them.

   Under A or B the result is written once, by the storage writer, from
   the engine's `GameFinished` event (`internal/engine/apply.go`), which
   already carries `Totals` and `Winners`. The loader does not read it,
   because the engine works the totals out from the round scores. The
   replay test (`derived_test.go`) is extended to check it, as D-15
   requires for derived data. Whichever is chosen, record it in D-15
   and D-26 and delete O-38 with this part.
2. **The page cursor.** Three options:
   - **An opaque `page_token` string**, holding the end time and id,
     encoded. The client only echoes back what it received and cannot
     build a cursor of its own, and the server can change what is
     inside without changing the API. One the server cannot read is
     refused with `INVALID_CURSOR`, which D-20 lists among the admin
     codes; a code is defined by the first change that returns it,
     which would be this one. Recommended.
   - **Two explicit fields**, `ended_before` and `before_id`, taken
     from the last game received. Simple to see, but both become part
     of the API for good, and changing the order later changes the API.
   - **Page numbers** (an offset). The simplest, but a game finishing
     while someone pages shifts every page by one, so a game is seen
     twice, and the database skips all earlier rows each time.
3. **Page size.** Proposed: 1 to 50, anything outside refused as
   `VALIDATION_ERROR`. Not yet discussed.
4. **Keeping the lobby's five current.** The lobby stream does not
   carry finished games. Proposed: the page asks again when a game
   drops out of "my games". That is front-end work only, to be noted in
   `frontend-stream.md` for step 7's eighth step, not built here. Not yet
   discussed.

Drafted build, assuming B and the opaque token; adjust it to what is
settled:
- Schema, edited in place in `0001_initial.sql`: the results table (or
  the columns), and an index on `game_seats (user_id)`. The only index
  there now is the partial one for waiting games.
- Writer, in `internal/storage/save.go`: on `GameFinished`, write the
  four results from the event's totals and winners.
- Query, `storage.FinishedGames`: one statement joining seats, games
  and results, keeping finished games, ordered `ended_at DESC, id DESC`,
  continuing after the last game of the previous page.
- The call in `lobby.proto`, then `scripts/generate`, then the handler.
- Storage tests: newest first, with ties on end time broken by id (the
  tests choose their own instants); paging that neither repeats nor skips
  a game; games left part-way included; abandoned and watched games
  left out. API tests: the call end to end, and a bad cursor and an
  out-of-range size each refused.
- Documents: `docs/api.md` describes the call; D-15 and D-26 record the
  result; O-38 is deleted; this file marks the part done.

## Eighth pull request: settings and admin

Settings and the display name (D-27); user search, granting and revoking
admin, the audit log, and an admin's deletion of a game (D-11, D-24). The
settings and the admin audit tables come with it.

- Revoking admin takes `storage.LockAdmins` before applying the last-admin
  rule, as sign-in does before deciding anything from whether an admin
  exists.
- A snapshot's display names are read with the game. A change of display
  name does not move a game's version, so nothing tells an open page.
  Decide here whether it should.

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
