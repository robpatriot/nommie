# 13. The server runs sign-in, and a session is a row behind a cookie

Status: accepted, on 2026-12-13

## Context
People sign in with a Google account. The page is a static app with a
server of its own, and every call and stream must know its user. The
version this one replaced kept two sessions, one in its front end and one
in its back end. They drifted apart, and signing out ended only the
first.

## Decision
The server runs the whole sign-in, as an authorization-code flow with
PKCE: it redirects to the identity provider, handles the callback,
verifies the identity, applies the sign-up rules and creates the session.

- A session is a row in Postgres, found by a random token in an
  `HttpOnly` cookie. The database holds only a hash of the token.
- The browser's code never holds a token, of the provider's or of the
  session. Every call and stream carries the cookie.
- A session ends a set time after its last use and a set time after it
  began, and deleting its row ends it at once.
- Requests from another site are refused by a `SameSite` cookie and a
  check of the request's origin.

## Alternatives rejected
- **A session kept by the front end beside the server's.** Two sessions
  can disagree, and each needs ending.

## Consequences
- There is one session, and signing out ends it.
- Any server process can answer any request, since the session is in the
  database.
- Every call looks the session up, which costs a query, and a database
  that cannot be reached leaves the server unable to say who is calling.
- A sign-in that does not succeed is reported by a redirect with a
  reason, not by a call of the API.
- In development the page's dev server must proxy `/api` to the server,
  so that the cookie belongs to one site.
