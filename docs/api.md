# The API

How the page talks to the server: the calls, the errors they answer with,
and the rate limits. The definitions are in `proto/`; the code is
`internal/api`, `internal/apierror` and `internal/ratelimit`. Sign-in is in
`docs/sign-in.md`.

## Definitions and transport

- The API is defined in protobuf under `proto/nommie/v1/` and served with
  Connect. Actions are unary calls.
- A call is a `POST` to `/api/<package>.<Service>/<Method>`, such as
  `/api/nommie.v1.UserService/GetMe`. The server accepts the binary and the
  JSON encoding.
- The Go code generated from the definitions is committed in
  `internal/gen`. `scripts/generate` regenerates it. No TypeScript is
  generated yet.
- `scripts/lint` lints the definitions and compares them with those on the
  main branch: a change that would break a page loaded before it, in either
  encoding, fails. Buf's version is pinned in `.buf-version`, and the two
  generator plugins in `go.mod`.
- A request message may be 64 KiB at most.

## Who may call

Every call needs a signed-in user. `auth.Middleware` works out the user of a
request (`docs/sign-in.md`) and the interceptor refuses a call without one.
`api.LimitCalls` stands in front of both, and passes a request over the rate
limit straight to the interceptor to refuse.

## Errors

**One type.** Code that knows what went wrong returns an `*apierror.Error`:
a code, and the named parameters its message needs. Everything else wraps
its error in the ordinary way. The code decides the category, and the
category the transport's status, so no caller chooses a status.

**One place.** `api.Interceptor` stands around every call and stream. It
turns whatever a call returned into the response and logs it once, with the
procedure, the code and the whole chain of causes. No handler builds an
error response.

| What happened | Code | Connect code |
|---|---|---|
| Nobody is signed in, or the session has ended | `UNAUTHENTICATED` | `unauthenticated` |
| The caller is over the rate limit | `RATE_LIMITED` | `resource_exhausted` |
| The session could not be looked up | `SERVICE_UNAVAILABLE` | `unavailable` |
| The call's own deadline passed | `TIMEOUT` | `deadline_exceeded` |
| A panic, or any error that neither is nor wraps an `*apierror.Error` | `INTERNAL` | `internal` |

- A step inside a call that ran out of a time limit of its own is not a
  timeout of the call: it is `INTERNAL`, like any other unnamed error.
- A session that could not be looked up is never answered as signed out: the
  session may well be valid, and the page must not sign the person out.
- A call whose caller went away is answered `canceled`, with no detail.
  Nobody reads it.
- `RATE_LIMITED` has one parameter, `retry_after`: the whole seconds to
  wait, rounded up, at least 1.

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
  one over the size limit (`resource_exhausted`), and a malformed timeout or
  an unknown compression or content type.
- A path under `/api/` that no call has is a plain 404.
- A proxy in front answers for itself when no server is up.

The page handles such an error by its Connect code alone. Every response the
server sends, these included, carries the trace id in the `X-Trace-Id`
header, and has its line in the request log.

## Rate limits

Every limit counts the requests of one network address. Nothing has to be
looked up to count a request, so a limit is applied before the session is
looked up and a refused request costs no query.

Each limit allows a burst and then a steady rate; a caller that stays idle
regains its burst and never more. The counters are in memory in each server
process, so a limit is approximate once there are several: it stops abuse
and runaway clients and does not meter.

| What | Burst | Then |
|---|---|---|
| Calls of the API | 300 | 50 a second |
| The sign-in endpoints | 10 | 1 every 6 seconds |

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
- The limits are `api.DefaultLimits`. A test passes its own.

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
