# 71. Browsers are held to https for the site's own name alone

Status: accepted, on 2026-12-24; amended on 2026-12-26

## Context
`Strict-Transport-Security` (HSTS) has a browser use https alone for a name,
and refuse a bad certificate there with no way past it, until the time the
header gives has passed. It cannot be called back from a browser that does
not visit again. A browser applies it to a host whatever the port.

The site's name is in a DNS zone that serves other names, and a public
environment's `SITE_HOST` may be that zone itself. Local staging, at
`https://localhost:8443`, shares its host with the development server, which
is plain http.

## Decision
- Every public environment sends `max-age=31536000`, one year, on every
  answer of the main site, without `includeSubDomains` and without `preload`.
- Local staging never sends the header. It comes from a file for each
  environment that the Caddyfile imports, `deploy/hsts.public` or
  `deploy/hsts.local`, the second a comment alone.
- Another name that is served in public sends its own.

## Alternatives rejected
- **`includeSubDomains`.** It binds every name below the site's, and those of
  the whole zone where the site's name is the zone.
- **`preload`.** It asks for `includeSubDomains`, and a name takes months to
  leave the browsers' list.
- **A short time first and a year later.** It needs a second change and gains
  little: the site is never served over plain http, and its certificate
  comes by the DNS challenge, which needs no open port.
- **One header in the shared Caddyfile, left out by a match on the host's
  name.** A mistake in the match would send it from local staging.

## Consequences
- A visitor's first visit is not covered: the browser learns the rule from
  it.
- A name that has served the site needs https with a valid certificate for a
  year after its last visit, whatever answers there. While the certificate is
  not valid, a returning visitor cannot get in.
- A new public name must be given the header where it is served.
