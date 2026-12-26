# 20. Rate limits count by network address, in each process's memory

Status: accepted, on 2026-12-13; amended on 2026-12-21,
2026-12-23, 2026-12-24 and 2026-12-26

## Context
The limits exist to stop abuse and runaway clients, not to meter use.
There may be several server processes. A stream is one request that stays
open, so a count of requests does not limit how many are open at once. The
version this one replaced left its streaming endpoint with no limit.

## Decision
- Every rate limit is keyed by the caller's network address: one for the
  calls of the API, streams included, and a tighter one for the sign-in
  endpoints. An IPv6 caller is counted by its /64.
- Open streams are limited apart from the rate of requests, by how many
  are open at once: 20 for each user, whatever their address, and 100 for
  each address, whoever its users are. A stream over either is refused as a
  call over the rate limit is, with a wait of 10 seconds.
- The counters are in memory in each process, so a limit is approximate
  once there are several.
- A rate limit is applied before the session is looked up. The limits on
  open streams come after it, since one of them counts by user.
- The caller's address is taken from the proxy's header only when the
  connection comes from a proxy the server has been told to trust.
  Told nothing, it trusts none.
- The limiter is a token bucket written in the repository, and the
  limits are constants in code, except the sign-in burst: the setting
  `SIGN_IN_BURST` replaces it, for a crowd signing in together from one
  address or a test run that does. The other numbers stay constants.

## Alternatives rejected
- **Counting by session,** which was the first intent. A session must be
  looked up before it can be counted, so the limit could not protect
  that query, and a caller inventing a cookie for each request would
  cause a query each time.
- **A limit on each person's game actions,** beside the one by address. A
  person's session must be looked up first, so it would save no query. The
  limit by address bounds the calls, a person may be in only so many live
  games, and the AI moves those games call for take turns with everyone
  else's.
- **A shared, exact limiter.** Another thing to run, for a precision the
  purpose does not need. One could be added later behind an interface.
- **A library.** The standard library has no limiter, and the bucket is
  a few lines beside the table of keys and the forgetting of idle ones,
  which a library would not supply.
- **One limit on open streams, by user or by address alone.** Each
  covers what the other does not: a user on several addresses, and an
  address with many users.
- **Ending a user's oldest stream to admit a new one.** Its page would open
  it again and end another in turn.

## Consequences
- A request over a rate limit costs no query. A stream refused for too many
  open has cost the look-up of its session.
- A tab holds two streams, and the limit for a user must leave room for
  many tabs and a poor connection, so it must stay well above what a person
  usually has open.
- The page needs nothing of its own for a stream refused: it waits as told
  and tries again, so it connects once another closes.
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
