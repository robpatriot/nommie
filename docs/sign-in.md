# Sign-in and sessions

How a person signs in, how a request knows its user, and how to sign in
without Google in development. The code is `internal/auth`.

## The flow

The backend runs the whole sign-in, as an OpenID Connect authorization-code
flow with PKCE. The browser never sees a token from the identity provider.

1. The browser navigates to `GET /api/auth/sign-in`, optionally with
   `return_to`, the page to come back to. The server stores the attempt in a
   short-lived cookie and redirects to the identity provider.
2. The provider redirects back to `GET /api/auth/callback/google`. The server checks
   that the answer belongs to the attempt, exchanges the code, verifies the
   identity token, applies the sign-up rules, creates a session, sets the
   session cookie and redirects to the return address.
3. `POST /api/auth/sign-out` deletes the session and clears the cookie. It
   answers 204 whether or not anyone was signed in, and 503, keeping the
   cookie, when the session could not be deleted.

These, and the two of "Signing out everywhere else", are plain HTTP
endpoints, not calls of the API: the browser navigates to the first two, and
all but the first set or clear a cookie or decide which sessions stand. Each
call to the identity provider has ten seconds, and the database work of each
endpoint has three. A callback that runs out of either fails with `failed`;
any other endpoint that runs out answers 503.

Each network address may make only so many requests to them: over the limit
they answer 429. `docs/api.md` gives the limit and says whose address is
counted.

An attempt lasts ten minutes and is used once. It lives in a cookie and not
in the database, so any instance can answer the callback and nothing needs
cleaning up. A second attempt in the same browser replaces the first.

The return address must be a path on this site. Anything else gives `/`:
another site, a path under `/api/`, or a path with a `.` or `..` segment,
which a browser would resolve to somewhere else.

## When sign-in does not succeed

The callback redirects to `/?sign_in_error=<reason>`, never to the return
address. The reasons:

| Reason | Meaning |
|---|---|
| `cancelled` | The person declined at the identity provider. |
| `restricted` | They have no account and the allowlist does not let them create one. |
| `unverified` | The provider has not verified their email. This is checked before the allowlist. |
| `failed` | Anything else: no matching attempt, a token that does not verify, the provider or the database unreachable. Trying again may work. |

No session is created and no account is created or changed in any of them.

## Who may sign in

- A person is found by the provider's id for their account (the subject),
  never by email. Their stored email follows the provider's at each sign-in.
- Emails are compared and stored trimmed and in lower case.
- `ALLOWED_EMAILS` gates the creation of an account and nothing else. Its
  entries are exact emails or `*@domain`, separated by commas; a domain
  entry does not cover its subdomains. Unset or
  blank, anyone with a verified email may sign up. A malformed entry, an
  empty one included, stops the server starting. Someone who already has an
  account signs in whatever the list says.
- `ADMIN_EMAIL` names the bootstrap admin. While no user is an admin, the
  person who signs in with that email becomes one, whether or not they had
  an account and whether or not the allowlist allows them. Once any admin
  exists the setting does nothing; if the last admin is removed it takes
  effect again. The check and the grant happen in one transaction under a
  lock, so two instances cannot both grant. The grant is recorded in the
  admin audit log, with no actor, in the same transaction
  (`docs/api.md`, "Admin").
- A new user's display name is the name from the provider with the spaces
  at its ends removed, those inside collapsed and any hidden character
  (`docs/api.md`) removed. It is cut to 20 characters, and a space the cut
  leaves at the end is removed. When the provider gives no name, or nothing
  is left of it, the name is "Player", in every language and with no number
  to tell two apart. It is never made from the email, which only admins
  see. Later sign-ins never change it, nor a name the person has since
  chosen (`docs/api.md`).

## Sessions

- The cookie `nommie_session` holds a random token. On an https site the
  cookie is named `__Host-nommie_session`: the prefix makes a browser accept
  it only from this exact host over an encrypted connection, so that no
  other site can plant one. The cookie of a sign-in attempt,
  `nommie_sign_in`, is prefixed in the same way. The database holds only
  the token's SHA-256, so a copy of the `sessions` table signs nobody in.
- On a plain-http site, which is only ever this machine, both names end
  with the site's port instead: `nommie_session_5173`. A browser keeps one
  set of cookies for a host whatever the port, so two servers on
  `localhost` would otherwise replace each other's sessions. An https
  site's names never carry a port.
- The cookie is `HttpOnly` and `SameSite=Lax`, and `Secure` when `PUBLIC_URL`
  is https. Its path is `/` and it lasts 90 days.
- A session ends 14 days after it was last used, and 90 days after it began
  however much it is used. At exactly that instant it has ended. Deleting
  its row ends it at once.
- An open stream is not a use of its session: a tab that makes no call and
  opens no stream for 14 days is signed out.
- **A session's open streams end with it.** Signing out, signing in again
  and signing out everywhere else announce the end to every server process
  as they delete the row; a session that runs out has its streams ended
  within five minutes (`docs/live-updates.md`, "When a session ends").
- A session's last use is recorded at most once an hour, so most calls write
  nothing.
- Signing in again from a browser that holds a session ends that session.
  Each sign-in also removes every session that has ended, after it has
  succeeded.

## Signing out everywhere else

The settings page signs a person out of every browser but the one they are
using, with two calls in this order:

1. `POST /api/auth/renew-session` begins a second session for the person and
   sets the session cookie to it. The new session ends at the latest when the
   old one would, 90 days after that began, and the cookie lasts until then,
   so renewing never makes a session last longer. The old session goes on.
2. `POST /api/auth/sign-out-elsewhere` deletes every session of the person
   but the one whose cookie it carries, and leaves the cookie alone.

- The new session is what signs out a copy of the browser's old cookie.
- They are two calls so that the browser holds the new session before the
  old one ends. The old one's streams end with it and are opened again at
  once; opened with the old cookie they would be refused, and the page would
  show sign-in. If the second call fails, the person has one session too
  many until they try again.
- Each answers 204; 401, changing nothing, when there is no session or it
  has ended; and 503, setting no cookie and changing nothing, when the
  session could not be looked up or the database's work failed.
- Both lock the person's user row, so a session being renewed while its
  owner signs out elsewhere is either deleted with the rest or refused.
- A request sent with the old cookie that reaches the server after both
  calls is refused, and its tab shows sign-in until it is reloaded.

Only the person can do this. An admin has no such control: the allowlist
governs only the creation of an account, so whoever was signed out could
sign in again at once.

## Knowing the user of a request

Everything under `/api/` passes through `auth.Middleware`, which does two
things.

- It refuses, with 403, a request from another site that could change
  something: any method other than `GET`, `HEAD` and `OPTIONS` whose
  `Sec-Fetch-Site` or `Origin` header shows another origin. `PUBLIC_URL` is
  always trusted. A request with neither header is not from a browser and is
  let through.
- It looks up the session and records the outcome for `auth.UserFrom` and
  `auth.SessionFrom`. It
  refuses nobody for being signed out. The look-up has three seconds; a
  database that has not answered by then is a session that could not be
  looked up.

`auth.UserFrom(ctx)` returns the user, `auth.ErrSignedOut`, or another error
when the session could not be looked up. That last case is "unavailable",
never "signed out": the session may well be valid.

## Settings

| Setting | Meaning |
|---|---|
| `PUBLIC_URL` | The origin people reach the site at, with no path, query or fragment. It is kept in the form a browser writes an origin: lower case, no trailing slash, no port that is the scheme's own. Plain http only on this machine. |
| `OIDC_ISSUER_URL` | The identity provider. `https://accounts.google.com` in production. Plain http only when `PUBLIC_URL` is on this machine. |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET_FILE` | The site's credentials at the provider: the id, and a file that holds the secret. The secret is never a setting's value. |
| `ALLOWED_EMAILS`, `ADMIN_EMAIL` | Optional; described above. |

The provider must be told the redirect address `PUBLIC_URL` followed by
`/api/auth/callback/google`. The path is named for the provider: a second
provider would have an address of its own, which keeps one provider's
answer from being taken for another's.

The server contacts the provider on the first sign-in, not at start-up, so
that the provider being down does not stop people who are signed in from
playing.

## Signing in without Google

`internal/fakeidp` is a small identity provider that vouches for whoever it
is told to. The server runs its ordinary sign-in against it and holds no code
for it; a lint rule keeps it out of the server.

**In development,** `just dev` runs it with the rest, with the settings of
`.env.example`; `just fakeidp` runs it alone. It is started only when
`OIDC_ISSUER_URL` is plain http on this machine. Its sign-in page asks for an email: one not seen before is
a new person, and the same email is the same person every time. It listens
on this machine only and refuses any other address, because it will sign in
anyone, the admin included.

**On local staging** it runs as a service of the stack, at
`http://fakeidp.localhost:8091` (`docs/deployment.md`). There its container's
address is not loopback, so it runs with `-beyond-loopback`, which allows
listening on any address, and `-issuer`, the address it is reached at when
that is not `http://` followed by its listening address. A program signs in
as below, against `https://localhost:8443` without verifying the
certificate.

**Several clients.** `-client-id`, `-client-secret` and `-redirect-url`
name the provider's first client, with development's values as defaults.
`-client <id>,<secret>,<return address>`, which may be repeated, adds
another; the value is split at its first two commas. Local staging so
serves Grafana beside the site (`docs/monitoring.md`). A code is redeemed
only by the client it was issued to, and the identity token's `aud` is that
client's id. In tests, `fakeidp.New` takes one client or more.

**Real Google in development** needs no change to the code, only to `.env`:
`OIDC_ISSUER_URL=https://accounts.google.com`, which also stops `just dev`
starting the fake provider; `GOOGLE_CLIENT_ID` set to a Google client's id;
and `GOOGLE_CLIENT_SECRET_FILE` naming a file that holds its secret,
outside the repository or ignored by git. Never put a real secret in
`deploy/dev-secrets/`, which is committed. The client is told the redirect
address `http://localhost:5173/api/auth/callback/google`.

**A program signs in** with two requests and a cookie jar, with no browser.
The callback comes back to `PUBLIC_URL`, which in development is the front
end's dev server, so it must be running as well as the server and the
provider, as under `just dev`:

```
jar=$(mktemp)
url=$(curl -s -c "$jar" -o /dev/null -w '%{redirect_url}' http://localhost:5173/api/auth/sign-in)
curl -s -b "$jar" -c "$jar" -L -o /dev/null --data-urlencode email=player1@example.test "$url"
```

The jar then holds the session cookie. The form's other fields are `name`,
`subject` (to choose the provider's id, for instance to change a person's
email), `unverified=1` and `decision=deny`.

**In tests,** create a provider for each test with `fakeidp.New` and script
it with `SignInNext`: the next sign-in is answered as that person with no
form, optionally with a fault such as a wrong nonce or a bad signature.
