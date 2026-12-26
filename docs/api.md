# The API

How the page talks to the server: the calls, the errors they answer with,
and the rate limits. The definitions are in `proto/`; the code is
`internal/api`, `internal/apierror` and `internal/ratelimit`. Sign-in is in
`docs/sign-in.md`, and the streams in `docs/live-updates.md`.

## Definitions and transport

- The API is defined in protobuf under `proto/nommie/v1/` and served with
  Connect. Actions are unary calls; `WatchGame`, `WatchUser` and
  `WatchLobby` are server streams.
- A call is a `POST` to `/api/<package>.<Service>/<Method>`, such as
  `/api/nommie.v1.UserService/GetMe`. The server accepts the binary and the
  JSON encoding.
- The code generated from the definitions is committed: Go in
  `internal/gen`, TypeScript in `web/src/gen`. `scripts/generate`
  regenerates both.
- `scripts/lint` formats and lints the definitions, and compares them with
  those of the base commit, with the rules in `buf.yaml`
  (`scripts/check-api-breaks`). The base is the merge base of `HEAD` and
  `origin/main` locally, and the commit's first parent in CI, where
  `API_BASE` names it. A change that would break a page already loaded
  fails unless it raises the compatibility number. Buf's version is pinned
  in `.buf-version`, the two Go generator plugins in `go.mod`, and the
  TypeScript one in `web/package.json`.
- **The compatibility number** is a whole number in `proto/compatibility`.
  `scripts/generate` writes it into both builds, as
  `internal/gen/compatibility` and `web/src/gen/compatibility.ts`. The page
  sends its number with every call and stream in the header
  `X-Nommie-Compatibility`; a backend refuses a call whose number is lower
  than its own, or that sends none or a malformed one, with
  `CLIENT_TOO_OLD`, and the page asks the person to reload
  (`docs/web-app.md`). The number never goes down, and one raised excuses
  every break in that change.
- Raise the number, by editing `proto/compatibility` and running
  `scripts/generate`, for a change the lint reports as breaking, or one
  that keeps the API's shape and changes its meaning, which no check sees.
  Each request's log line names the number it sent, so the pages a rise
  would refuse can be counted beforehand.
- **The build id.** A production page also sends its build id
  (`docs/web-app.md`, "A newer page") in the header `X-Nommie-Build`. The
  server only logs it, as `build` on the request's log line, so that the
  builds still in use can be counted; a header that is not 12 lower-case
  hex characters is left out. It refuses no request and changes no answer:
  the compatibility number alone refuses a page.
- A request message may be 64 KiB at most.

## The server's commit

`GET /api/version` is plain HTTP, not a call of the protobuf API. It answers
200 with `Cache-Control: no-store` and the commit the server was built from,
as the image's tag names it:

```
{"commit":"<commit>"}
```

A build of uncommitted work answers `<commit>-dirty-<time>`, and one built
without the image's build, such as `go run`, answers `development`. The
version, a tag's name, is never reported: an image is built once for its
commit, and a rollback names that commit by a new tag. The endpoint needs no session, touches neither the
database nor a rate limit, and is served beside the health checks in
`cmd/server`, so a deploy can be confirmed with `curl`.

## Who may call

Every call needs a signed-in user. `auth.Middleware` works out the user of a
request (`docs/sign-in.md`) and the interceptor refuses a call without one.
`api.LimitCalls` stands in front of both, and passes a request over the rate
limit straight to the interceptor to refuse.

The interceptor refuses in this order: over the rate limit, the cheapest
refusal; then a page too old (`CLIENT_TOO_OLD`), whether or not anyone is
signed in, since a page told to sign in first would only be refused after;
then nobody signed in; then, for a stream, too many open ("Open streams"
below). The sign-in endpoints under `/api/auth/` and
`GET /api/version` are plain HTTP and need no number: a redirect from the
identity provider carries no header of the page's.

Every call of `AdminService` also needs the caller to be an admin; anyone
else is refused with `NOT_ADMIN`. The handler checks the session's user,
which the middleware read from the database for this request, so an admin
whose role was revoked is refused from their next call.

## The calls

`UserService.GetMe` returns the signed-in user and their settings, and
`WatchUser` is the stream of their account and of the games waiting on them
(`docs/live-updates.md`). `SetDisplayName` and `SetSetting` change the
caller's own account. `GameService`
holds every action a person takes on a game, and the stream that follows
one; the comments in `proto/nommie/v1/game_service.proto` say what each
does. `LobbyService.WatchLobby` is the stream of the lobby's lists
(`docs/live-updates.md`), and `ListFinishedGames` the list of the caller's
finished games. `AdminService` holds what an admin uses to run the site:
`SearchUsers`, `GrantAdmin`, `RevokeAdmin`, `ListAuditLog` and
`GetDeployReport` (see "Admin" below).

- **Each call is one action of the engine.** A handler names the action and
  passes it to the game service (`internal/gameservice`), which loads the
  game, asks the engine and stores the answer in one transaction. No handler
  holds a rule or checks who may act.
- **Every action on an existing game carries the version it was based on.**
  The game service refuses it with `VERSION_CONFLICT` if the game has moved
  on, and with `VALIDATION_ERROR` for the field `version` if it carries
  none. `CreateGame`, `EnterGame`, `GetGame` and `WatchGame` carry no version
  to check.
- **An action answers with the game's new version and nothing of its
  state.** `GetGame` returns the state, and `WatchGame` sends it after every
  change, the caller's own included. An action that changed nothing, such
  as marking ready when already ready, answers with the version unchanged.
  `LeaveGame` also says when it deleted the game: the caller was the last
  human playing, whether or not the game had started. Its version is then 0.
  The snapshot says beforehand whether leaving would do so, in
  `leave_deletes_game`, which the engine works out.
- **`GetGame` returns a `GameSnapshot`:** the game as the caller may see it,
  built from the engine's view and nothing else. Anyone signed in may view
  a game that is not locked ("Locked games" below). Only a caller playing a seat is shown a hand, and only their
  own. The choices open to the caller are in the snapshot, set only when it
  is their turn: the bids with the reason any is refused, the trumps, the
  playable cards.
- **An action answers before any AI player has moved.** Where it leaves an
  AI to act, that move follows as a change of its own
  (`docs/ai-turns.md`), and reaches the page on the game stream.
- **A snapshot holds no account of what happened,** only what is now true.
  It carries the completed tricks of the round being played, and the last
  trick of the round before (`docs/live-updates.md`), so a page can show how
  a trick or a round ended from the state alone. Each completed round
  carries what the page would otherwise have to work out by the rules: its
  hand size, the seat that chose its trump, and whether each seat made its
  bid.
- **Seats are numbered 1 to 4 in the API** and 0 to 3 in the engine, so an
  unset seat in a message is never a real one. A list "by seat" holds four
  entries, the first being seat 1's.
- **Names.** A snapshot gives each person at the table their display name,
  read in the same transaction as the game. An AI player's display name is
  its seat's, drawn by the server when the seat was filled from a pool in
  `internal/ai`, avoiding every name the table shows, and kept until the
  seat is emptied; the lobby's lists and the finished games carry it too.
  The snapshot also gives its personality as the stored label (such as
  `reckoner`) and as the name people read (`Reckoner`), its difficulty and
  version, and the person it is playing for if it took over a seat. A seat
  whose label is no longer a personality carries the label as stored and an
  empty name. The version, major.minor, is the
  one the seat was stamped with when it was filled or changed and again
  when the game started; the current version of each personality is in
  `internal/ai`, and a request carries none. The lobby's lists and the
  finished games leave it unset.
- **AI players offered.** The pregame's `offered_ai` lists the AI players a
  host may choose, the same for every viewer: each one's label, its name and
  the difficulties it is offered at, strongest first, in the order to offer
  them. Today that is Reckoner, Strategist, Tactician and Heuristic, each at strong
  only, then the random player at all three. `ListAIPlayers` returns the
  same list outside any game, for the guide. `AddAI` and `ChangeAI` take a label and a difficulty. An empty
  label, or one that is no personality, is refused with `VALIDATION_ERROR`
  for `personality`; a personality at a difficulty it is not offered at,
  for `difficulty`. These are checked after the game's version and the game
  itself. The first entry, at its first difficulty, is the default: what
  "Add AI player" sends, and the player that replaces a human who leaves a
  started game. A seat may hold a
  pairing no longer offered, stored before it was withdrawn: the pregame's
  `unoffered_ai_seats` lists each such seat, and `StartGame` is refused with
  `AI_NOT_OFFERED` while any is listed, after the engine's own refusals. A
  started game cannot stop, so there such a seat is played by the default
  player.
- **A game's name** is trimmed and may have 40 characters at most, counted
  as characters and not bytes; a longer one
  is refused with `VALIDATION_ERROR` for the field `name`. Left empty or blank, the game is
  named after its host: the host's display name followed by `'s game`.
  The rule is the same for `CreateGame` and `RenameGame`.
- **Neither a game's name nor a display name holds a hidden character:** one
  that cannot be seen, such as a control character, a zero-width space or a
  blank letter, or that reorders the text around it. A name with one is
  refused with `NAME_HIDDEN_CHARACTER`. Names in any script are accepted, and
  so are emoji, whose own hidden characters count only outside an emoji. For
  this, symbols such as arrows are taken for emoji. The flags of England,
  Scotland and Wales are written with hidden tags and are refused.
  `internal/nametext` holds the rule.
- **No character of either name carries more than three combining marks,**
  such as accents: a taller stack spills over the lines around it. A name
  with one is refused with `NAME_STACKED_MARKS`. Marks that take a width of
  their own do not count. `internal/nametext` holds this rule too.
- **Renaming a game.** Only the host may rename a game, and only before it
  starts. `RenameGame` checks, in order: that a version was sent, the
  game, that the version is current, the phase (`NOT_IN_PREGAME` after the
  start, for every caller), the caller (`NOT_HOST`), then the name. A new name moves the game's version, so the
  game's streams send it, and marks the change for the lobby; a name
  already the game's, the blank rule applied, changes nothing. The game
  service decides this and not the engine, whose state holds no name.
- **A display name** has its whitespace tidied (the ends removed, each run
  inside made one space) and then has from 1 to 20 characters, counted as
  characters and not bytes; any other is
  refused with `VALIDATION_ERROR` for `display_name`. Two people may hold the same name,
  and none is reserved, those of AI players included: the page tells the
  people at a table apart (`docs/game-room.md`, "Names"). A change of name
  moves no game's version: a game shows it with the next snapshot it sends,
  and the lobby's lists at once.
- **Settings.** `SetSetting` names one setting and sets it outright,
  leaving the others alone, so two tabs that change different settings
  never undo each other; it carries no version, and the last write wins.
  It answers with all the settings. The pause length is whole milliseconds
  from 0 to 10000; any other is refused with `VALIDATION_ERROR` for
  `pause_ms`. A request that names no setting is refused for `setting`. A
  user's settings start as the defaults stored in the schema
  (`user_settings`). Each open page of the person hears of a change on the
  user stream.
- **Locked games.** `CreateGame` with `locked` set makes a game that opens
  only to people with its code (`docs/table-rules.md`, "Locked games").
  `GetGame`, `WatchGame`, `JoinGame` and `TakeAISeat` refuse anyone else with
  `GAME_LOCKED`: the last two after the version is checked and before the
  rules. `EnterGame` gives the code, its white space and case ignored, and
  the server remembers it for that person and game (`game_entries`); a wrong
  one is refused with `WRONG_JOIN_CODE`. For a caller who may view the game
  already it changes nothing, whatever the code. The code is four characters
  without `I`, `O`, `0` and `1`, the first a letter, so that no code in an
  address reads as a number. A snapshot holds it in `join_code` for a viewer
  playing a seat, until the game is finished. `RemovePlayer` on a locked game
  changes the code and forgets that the person gave it. Guesses have no limit
  beyond the one on calls. The game service decides all this and not the
  engine, which knows nothing of locks. An error never holds a code, since
  errors are logged.
- **Deleting a game.** The host may delete a game that is not
  finished; `DeleteGame` then removes everything stored for it. An
  admin may delete any game in any state. The host's rule is applied
  first: anyone it refuses who is not an admin is refused with `NOT_HOST`,
  or with `GAME_OVER` for a finished game, the host included,
  since the phase is checked before the caller. A deletion the host's rule
  refused and the admin role allowed is recorded in the audit log in the
  same transaction; an admin deleting their own running game as its host
  is not. Either way the call needs the game's current version. The game
  service decides all this and not the engine: it is a rule about what
  the site keeps, not about play. The engine says who the host is. A game
  that is gone answers `GAME_NOT_FOUND` to every call.

### What a request must hold

- **No enum may be left unspecified.** Every enum of the API keeps its zero
  value for "unspecified", which is what an unset field reads as. The
  interceptor refuses, before the handler runs, a request in which any enum
  is unspecified or holds a number its definition lacks, at any depth, with
  `VALIDATION_ERROR` and the path of the field, such as `seat` or
  `card.rank`. A message field left out is treated as empty, so a `PlayCard`
  with no card is refused for `card.rank`. A stream's request is checked in
  the same way. The one exception is an enum in a `oneof` that is not the
  member set, which is not looked at; one that is the member set is checked
  as any other. "Use the browser's language" and "use the system's colour
  scheme" are named values, never an unset field.
- **A bid of 0 is a real bid.** `Bid` marks its number optional, and a
  request with none is refused with `VALIDATION_ERROR` for `tricks`.
- **`RemovePlayer` must name a user.** A `user_id` below 1 is refused with
  `VALIDATION_ERROR` for `user_id`.
- **A page of finished games holds 1 to 50.** Any other `page_size` is
  refused with `VALIDATION_ERROR` for `page_size`.

### Finished games

`ListFinishedGames` returns the finished games the caller holds a seat in,
those they left part-way included, a page at a time. Games
only watched are not listed, since watching is not stored.

- **Newest first:** by the time the game ended, then by the higher id. The
  end is the instant of the change that finished the game.
- **Each entry** is the game's id, name and end, and its four seats as they
  were at the end, each with its total and whether it won. A person who left
  part-way is named on the AI player that took their seat.
- **The result is the engine's.** `storage.Save` stores it in
  `game_results` from the event that finishes the game, and the list reads it
  from there. No query adds up scores or decides who won.
- **Paging.** A response carries `next_page_token` when more games follow;
  the next request sends it back as `page_token`. The token holds where the
  page ended, the end and id of its last game, and a page continues strictly
  after it, so a game that finishes meanwhile shifts nothing. The caller
  never reads it or makes one. A token the server cannot read is refused
  with `INVALID_CURSOR`.
- **No stream carries it.** A caller sees a game that has finished since
  it last asked only by asking again.

### Admin

`internal/admin` holds the search, granting and revoking, and the reading of
the audit log and of the last deploy's report. The game service handles an admin's deletion of a game.

- **Searching users.** `SearchUsers` returns the users whose display name or
  email holds the query, without regard to case, newest account first (the
  higher id first). The query's ends are trimmed first; nothing in it is a
  pattern, so `%` and `_` match only themselves. An empty query lists
  everyone. A query of more than 100 characters, counted as characters, or
  one with a control character, is refused with `VALIDATION_ERROR` for
  `query`. Each result is the user, their email and when the account was
  made. No query or email is ever logged: a query may be part of an email.
- **Granting and revoking.** `GrantAdmin` and `RevokeAdmin` set the target's
  flag and answer with the target as a search shows them. One that changes
  nothing succeeds and records nothing. An admin cannot revoke their own
  role (`CANNOT_REVOKE_OWN_ADMIN`). A `user_id` below 1 is refused with
  `VALIDATION_ERROR` for `user_id`, and one no user has with
  `USER_NOT_FOUND{user_id}`. Each is one transaction under the lock that
  sign-in takes before deciding whether an admin exists, and the caller's
  own flag is read again under it: a caller revoked meanwhile is refused
  with `NOT_ADMIN`. With no self-revoke, whoever makes a change remains an
  admin, so the last admin cannot be removed and two admins revoking each
  other cannot both succeed. A change is announced to the target's user
  stream (`docs/live-updates.md`).
- **The audit log.** `admin_audit` holds one entry for each change the
  admin role made: a grant, a revoke, a game deleted as only an admin
  could, and the bootstrap admin made at sign-in (`docs/sign-in.md`). Each
  is written in the transaction of the change, so the log and the data
  cannot disagree; a refused request or one that changed nothing has
  none. `ListAuditLog` returns them newest first. An entry gives its
  action, its instant, the actor and the target as they now are (id,
  display name, admin flag; never an email), and, for a deleted game, the
  game's id, name and phase when it was deleted.
- **The last deploy's report.** `GetDeployReport` returns the one row of
  `deploy_report`, which each deploy replaces as it ends
  (`docs/deployment.md`, "The deploy's report"), or no report when none was
  written: when it finished, who started it, its exit code (0 when it
  succeeded), the tag and the version it deployed, and
  `deploy/scripts/status`'s output. The server splits that output into its
  lines, leaving out empty ones, and each at its first `": "` into a name
  and a value, so the page parses nothing; a line with no `": "` is a name
  alone.
- **Paging.** Both lists take a `page_size` of 1 to 50 (any other is
  refused with `VALIDATION_ERROR` for `page_size`) and page as the finished
  games do, with a token that holds the last id of the page. Both are
  ordered by id, which an identity column gives in the order of creation,
  so a row made between two pages neither repeats nor removes a result. A
  token the server cannot read is refused with `INVALID_CURSOR`.

## Errors

**One type.** Code that knows what went wrong returns an `*apierror.Error`:
a code, and the named parameters its message needs. Everything else wraps
its error in the ordinary way. The code decides the category, and the
category the transport's status, so no caller chooses a status.

**One place.** `api.Interceptor` stands around every call and stream. It
turns whatever a call returned into the response and logs it once, with the
procedure, the code and the whole chain of causes. No handler builds an
error response.
A stream it admits is also logged as it opens, at info level, as `stream
opened` with the procedure and nothing else, so the logs show which process
holds it.

| What happened | Code | Connect code |
|---|---|---|
| Nobody is signed in, or the session has ended | `UNAUTHENTICATED` | `unauthenticated` |
| The caller is over the rate limit, or has too many streams open | `RATE_LIMITED` | `resource_exhausted` |
| The session could not be looked up | `SERVICE_UNAVAILABLE` | `unavailable` |
| The database could not be reached | `SERVICE_UNAVAILABLE` | `unavailable` |
| The call's own deadline passed | `TIMEOUT` | `deadline_exceeded` |
| A panic, or any error that neither is nor wraps an `*apierror.Error` | `INTERNAL` | `internal` |
| The request is malformed | `VALIDATION_ERROR` | `invalid_argument` |
| A name holds a hidden character | `NAME_HIDDEN_CHARACTER` | `invalid_argument` |
| A name has more than three combining marks on one character | `NAME_STACKED_MARKS` | `invalid_argument` |
| A page token the server did not give | `INVALID_CURSOR` | `invalid_argument` |
| No such game | `GAME_NOT_FOUND` | `not_found` |
| No such user | `USER_NOT_FOUND{user_id}` | `not_found` |
| The game moved on since the version sent | `VERSION_CONFLICT` | `aborted` |
| The caller is not who may do this | `NOT_HOST`, `NOT_SEATED`, `NOT_ADMIN` | `permission_denied` |
| The game is locked and the caller may not open it, or the code is wrong | `GAME_LOCKED`, `WRONG_JOIN_CODE` | `permission_denied` |
| The page sent a compatibility number lower than the server's, or none | `CLIENT_TOO_OLD{sent, required}` | `failed_precondition` |
| The rules refuse the action as things stand | the codes below | `failed_precondition` |

- **A unary call has three seconds.** The interceptor sets the deadline,
  and the pool and every statement inherit it through the context, so a
  database that has stopped answering holds no call, and no connection,
  for longer. A stream has no deadline; each read of the database it makes
  has three seconds, and running out of them ends the stream with
  `TIMEOUT`. The look-up of the session comes
  before the interceptor and has three seconds of its own; running out of
  them is a session that could not be looked up.
- **A request has ten seconds to arrive,** headers and body, a unary call's
  or a stream's. The HTTP server's `ReadTimeout` sets it, and the
  connection of one that takes longer is closed. It ends once the body has
  been read, so a stream stays open past it.
- Any other step inside a call that ran out of a time limit of its own is
  not a timeout of the call: it is `INTERNAL`, like any other unnamed
  error.
- **The database could not be reached** when no connection could be made or
  the one in use was lost. `storage.Unreachable` decides, because only that
  package knows the driver's errors; no handler names the fault. An error
  the database returned for a statement it ran is `INTERNAL`: trying again
  will not cure it.
- The page treats `SERVICE_UNAVAILABLE` and `TIMEOUT` alike. The logs keep
  them apart: a database that refused or dropped a connection, and one that
  stopped answering.
- A session that could not be looked up is never answered as signed out: the
  session may well be valid, and the page must not sign the person out.
- A call whose caller went away is answered `canceled`, with no detail.
  Nobody reads it. A stream whose message could not be sent is treated the
  same.
- `RATE_LIMITED` has one parameter, `retry_after`: the whole seconds to
  wait, rounded up, at least 1. For a caller with too many streams open it
  is 10, since when one will end is not known.

**The engine's rule errors.** The engine imports nothing of the API, so it
returns its own errors: one type for each kind of refused move.
`gameError` in `internal/api` gives each its code, in a switch the linter
checks is complete, so a rule error with no code cannot be added unnoticed.
It names the game service's own errors too.

| The engine refuses because | Code and parameters |
|---|---|
| The action does not belong to the game's phase | `PHASE_MISMATCH{expected, actual}` |
| The move is another seat's | `OUT_OF_TURN{to_act}` |
| The bid breaks a bidding rule | `BID_NOT_ALLOWED{reason, bid, min, max}` |
| The caller does not hold the card | `CARD_NOT_IN_HAND{card}` |
| The caller could follow suit and did not | `MUST_FOLLOW_SUIT{suit}` |
| The table changes only before the start | `NOT_IN_PREGAME{phase}` |
| The game is finished | `GAME_OVER` |
| The caller left no seat an AI plays for them | `NO_SEAT_TO_TAKE_BACK` |
| Only the host may | `NOT_HOST` |
| The caller already has a seat | `ALREADY_SEATED{seat}` |
| The caller, or the person named, has no seat | `NOT_SEATED{user_id}` |
| No seat can be taken | `GAME_FULL` |
| An AI's seat is taken only when none is free | `FREE_SEAT_AVAILABLE` |
| The seat holds no AI player | `SEAT_NOT_AI{seat}` |
| The host cannot remove themselves | `CANNOT_REMOVE_SELF` |
| A seat is free or someone is not ready | `CANNOT_START` |

The game service refuses a start while a seat holds an AI player that is no
longer offered with `AI_NOT_OFFERED`, with no parameter: the pregame lists
the seats.

It refuses `CreateGame`, `JoinGame` and `TakeAISeat` with
`TOO_MANY_GAMES{limit}` when the caller is in as many live games as a
person may be (`docs/lobby.md`, "The limit on live games"). Every other
refusal of the request comes first.

The admin service's refusals are named by `adminError` in the same way. An
admin's attempt to revoke their own role is `CANNOT_REVOKE_OWN_ADMIN`, a
rule of the site answered `failed_precondition` as the rules of the game
are.

- A parameter that is a seat holds its number, 1 to 4. One that is a phase,
  a suit or a bid reason holds the name the definitions give it, such as
  `PHASE_PREGAME`. A card is its rank letter then its suit letter: `QS` is the
  queen of spades and `TH` the ten of hearts.
- Three rule errors have no code of their own, because no request can cause
  them. An invalid card or trump cannot be sent, since the API names each
  one; it would be answered `VALIDATION_ERROR`. A game no
  human is playing is closed, and is deleted in the transaction that empties
  it; it would be answered `GAME_NOT_FOUND`.

**What a response holds.** The error's details hold one
`nommie.v1.ErrorDetail`: the code, the parameters and the trace id of the
call. The message is the code's name as the definitions write it, such as
`ERROR_CODE_INTERNAL`. Nothing of the cause is sent: it is in
the logs, under the trace id. The server sends no text for a person to read;
the page builds the message from the code and the parameters.

**A code is defined in the change that first returns it.** Each code's
comment in `proto/nommie/v1/error.proto` lists its parameters.

### Errors the server's code did not write

Some answers never reach the interceptor, and hold no `ErrorDetail`:

- Connect refuses, by itself, a body it cannot decode (`invalid_argument`),
  one over the size limit (`resource_exhausted`), one that did not arrive in
  time (`deadline_exceeded`), and a malformed timeout or an unknown
  compression or content type.
- A stream's request is read inside the call, so the same refusals of it
  pass through the interceptor. They are sent unchanged, with no
  `ErrorDetail`, and logged.
- A path under `/api/` that no call has is a plain 404.
- A proxy in front answers for itself when no server is up.

The page handles such an error by its Connect code alone. Every response the
server sends, these included, carries the trace id in the `X-Trace-Id`
header, and has its line in the request log. The id has the shape of the
trace id in the W3C `traceparent` header, so adopting that standard would
not change the ids.

## Rate limits

Each rate limit counts the requests of one network address. Nothing has to be
looked up to count a request, so a limit is applied before the session is
looked up and a refused request costs no query.

Each rate limit allows a burst and then a steady rate; a caller that stays idle
regains its burst and never more. The counters are in memory in each server
process, so a limit is approximate once there are several: it stops abuse
and runaway clients and does not meter.

| What | Burst | Then |
|---|---|---|
| Calls of the API | 300 | 50 a second |
| The sign-in endpoints | 10, or `SIGN_IN_BURST` | 1 every 6 seconds |

`SIGN_IN_BURST` sets the sign-in endpoints' burst, for a crowd behind one
address signing in together. Unset or empty, the default stands. Only local
staging sets it: a public stack's file does not, so a public environment
that needs a higher burst changes that file. Otherwise it
must be a whole number of 1 or more in decimal digits alone; any other value
stops the server starting, as a malformed setting does.

- The two are counted apart: neither spends the other.
- Everyone behind one address shares its count, signed in or not, so the
  limit on calls is generous: a person playing makes a call every few
  seconds.
- A call over the limit is answered `RATE_LIMITED`, whoever makes it,
  through the interceptor like any other error. Its session is not looked
  up. A signed-out caller within the limit is answered `UNAUTHENTICATED`.
- A sign-in endpoint over the limit answers 429 with a `Retry-After` header
  in whole seconds. These are plain HTTP, so they hold no `ErrorDetail`.
- A refusal says how long to wait until the next request would be allowed,
  and never says no time at all.
- A caller at an IPv4 address is counted under that address. A caller at an
  IPv6 address is counted under the /64 it lies in: a network hands out a
  whole /64, so counting single addresses would let a caller have a fresh
  count at will.
- A request whose connection has no address that can be read is counted
  together with all such requests, and an error is logged that does not
  hold the address. The HTTP server does not let this happen.
- A key that has its whole burst back is forgotten, so memory does not grow
  with every caller ever seen.
- The limits, those on open streams included, are `api.DefaultLimits`, with the sign-in burst replaced by
  `SIGN_IN_BURST` when it is set. A test passes its own.

### Open streams

A stream counts against the limit on calls once, as it opens. How many may
be open at once is limited too:

| Open streams of | At most |
|---|---|
| One user | 20 |
| One network address, whoever its users are | 100 |

- `WatchGame`, `WatchUser` and `WatchLobby` count together. A tab holds two
  streams, and a user's limit leaves room for many tabs and a poor
  connection.
- The counts are taken from the list of open streams each server process
  keeps in memory (`internal/openstreams`), so several processes
  allow proportionally more.
- A stream over either limit is refused with `RATE_LIMITED`, takes no place
  under either, and is not logged as opened. The open ones go on. The page
  tries again after `retry_after`, so a tab too many connects by itself once
  another closes.
- A stream's place is free again once it has ended, however it ended. The
  end of its session ends it (`docs/live-updates.md`, "When a session ends").
- Unary calls neither count nor are refused.
- An address is counted as for the rate limits, from the same reading of
  the request.

### Whose address

Behind a proxy every connection comes from the proxy, which names the real
caller in the `X-Forwarded-For` header. A caller can write that header too,
so it is believed only from a proxy the server trusts. `TRUSTED_PROXIES`
says which those are:

| Value | Trusted |
|---|---|
| Unset or empty | No proxy |
| `private` | A proxy on a private or loopback address |
| Ranges, separated by commas | Exactly those: each an address, or an address and a prefix length such as `203.0.113.0/24` |

Anything else stops the server starting. A range of IPv4 addresses written
inside IPv6, such as `::ffff:10.0.0.0/104`, means the IPv4 range.

- A connection from a trusted proxy is counted under the address the header
  names. The header is read from its end, where the nearest proxy wrote,
  back to the first address that is not itself a trusted proxy; that one is
  the caller. Everything before it is the caller's own writing and is
  ignored. An entry that is not an address ends the reading, and the address
  after it is used. With no usable entry the proxy's own address is used.
  When every entry is a trusted proxy, the first one is used.
- Any other connection is counted under its own address, whatever the
  header says.
- When a request carries the header on a connection that is not trusted,
  the server logs an error, at most once a minute for each of the two
  limits. It means a proxy
  stands in front that `TRUSTED_PROXIES` does not name, so everyone behind
  it shares one limit; or that someone forged the header. The line names the
  setting and never an address.
- An address is personal data. It is a key in memory and is never logged.
