# 20. Rate limits count by network address, in each process's memory

Status: accepted, on 2026-12-13; amended on 2026-12-21

## Context
The limits exist to stop abuse and runaway clients, not to meter use.
There may be several server processes. The version this one replaced
left its streaming endpoint with no limit.

## Decision
- Every limit is keyed by the caller's network address: one for the
  calls of the API, streams included, and a tighter one for the sign-in
  endpoints. An IPv6 caller is counted by its /64.
- The counters are in memory in each process, so a limit is approximate
  once there are several.
- The limit is applied before the session is looked up.
- The caller's address is taken from the proxy's header only when the
  connection comes from a proxy the server has been told to trust.
  Told nothing, it trusts none.
- The limiter is a token bucket written in the repository, and the
  limits are constants in code, except the sign-in burst: the setting
  `SIGN_IN_BURST` replaces it, for a crowd signing in together from one
  address or a test run that does. The other three numbers stay constants.

## Alternatives rejected
- **Counting by session,** which was the first intent. A session must be
  looked up before it can be counted, so the limit could not protect
  that query, and a caller inventing a cookie for each request would
  cause a query each time.
- **A shared, exact limiter.** Another thing to run, for a precision the
  purpose does not need. One could be added later behind an interface.
- **A library.** The standard library has no limiter, and the bucket is
  a few lines beside the table of keys and the forgetting of idle ones,
  which a library would not supply.

## Consequences
- A refused request costs no query.
- Everyone behind one address shares its count, and a mobile network may
  put many phones behind one, so the limit on calls must stay well above
  what a table of players needs.
- A proxy that stands in front and has not been declared makes every
  caller share one limit. The server logs an error when it sees the
  sign of one.
- Changing a limit means changing the code, or, for the sign-in burst, the
  setting, which replaces the burst and leaves the rate as it is. Local
  staging sets it; no public stack does, so a public environment that
  needs a higher burst changes its stack file.
