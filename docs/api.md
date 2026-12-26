# The API

What the definitions in `proto/nommie/v1/` do not say about the calls, the
errors they answer with, and the rate limits. The code is `internal/api`,
`internal/apierror` and `internal/ratelimit`. Sign-in is in
`docs/sign-in.md`, and the streams in `docs/live-updates.md`.

## The compatibility number

`proto/compatibility` holds a whole number that `scripts/generate` writes
into both builds. The page sends its own with every call, and a backend
refuses a lower one with `CLIENT_TOO_OLD`, so the page asks the person to
reload.

- Raise it, by editing the file and running `scripts/generate`, for a change
  that `scripts/check-api-breaks` reports as breaking, and for one that
  keeps the API's shape and changes its meaning, which no check sees.
- It never goes down. Each request's log line names the number it sent, so
  the pages a rise would refuse can be counted beforehand.
- The build id a page also sends is only logged. It refuses nothing.

## Rules the calls share

- **No handler holds a rule or checks who may act.** The engine decides what
  is play. The game service decides what is about the site and not about
  play: a game's name, its deletion, its lock and the limit on live games.
- **An action answers with the game's new version and nothing of its
  state,** and before any AI player has moved. The state, the caller's own
  change included, arrives on the game stream.
- **Refusals come in a fixed order.** First, in
  `internal/api/interceptor.go`: over the rate limit, a compatibility number
  too low, nobody signed in and, for a stream, too many open. Then a missing
  version, an enum left unspecified or a bid with no number. Then the game:
  that it exists, its version, whether it is locked to the caller, and only
  then the rules.
- **Seats are 1 to 4 in the API** and 0 to 3 in the engine, so that an unset
  seat is never a real one.
- **A name is never unique or reserved,** those of AI players included. The
  page tells the people at a table apart. A change of display name moves no
  game's version: a game shows it with the next snapshot it sends.
- **A page token** holds where the page ended, and the next page continues
  strictly after it, so a row added meanwhile shifts nothing.
- **Nothing personal is logged:** no email, no search an admin makes, which
  may be part of one, no network address and no join code. An error holds
  none of them, since errors are logged.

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
- A session that could not be looked up is never answered as signed out: the
  session may well be valid, and the page must not sign the person out.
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

**What a response holds** is one `nommie.v1.ErrorDetail`. Nothing of the
cause is sent: it is in the logs, under the trace id. The page builds the
message a person reads from the code and the parameters.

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
header, and has its line in the request log.

## Rate limits

The counters are in memory in each server process, so a limit is approximate
once there are several. The first two count the requests of one network
address before the session is looked up, so a refused request costs no query.
The limits on open streams are checked once the user is known.

| What | At most |
|---|---|
| Calls of the API | 300 at once, then 50 a second |
| Requests to the sign-in endpoints | 10 at once, or `SIGN_IN_BURST`, then 1 every 6 seconds |
| Open streams of one user | 20 |
| Open streams of one network address, whoever its users are | 100 |

- `SIGN_IN_BURST` is for a crowd behind one address signing in together. Only
  local staging sets it; a public environment that needs it adds it to
  `deploy/stack.public.yaml`.
- A sign-in endpoint over the limit answers 429 with a `Retry-After` header,
  since it is plain HTTP and holds no `ErrorDetail`.
- A stream counts once against the limit on calls, as it opens. One refused
  for too many open is tried again by the page after `retry_after`, so a tab
  too many connects by itself once another closes.

### Whose address

Behind a proxy every connection comes from the proxy, which names the caller
in the `X-Forwarded-For` header. A caller can write that header too, so it is
believed only from the proxies `TRUSTED_PROXIES` names: none when unset,
`private` for any private or loopback address, or address ranges separated by
commas. `internal/ratelimit/proxies.go` says how the header is read.

When a connection that is not trusted carries the header, the server logs an
error, at most once a minute for each limit. Either a proxy stands in front
that the setting does not name, and everyone behind it shares one limit, or
someone forged the header.
