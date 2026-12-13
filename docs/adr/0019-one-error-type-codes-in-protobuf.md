# 19. One error type, its codes defined in protobuf, and one place that answers

Status: accepted, on 2026-12-13

## Context
A refusal must tell the page what happened precisely enough to say it in
the person's language, and must tie to the server's logs. The version
this one replaced raised errors in two ways, so one code came back with
different statuses. It passed data through English sentences and parsed
it back, its streams used a second error type with no trace id, and
malformed requests and rate limits went round the system altogether. Its
page showed the server's English text almost everywhere.

## Decision
- **One error type on the server:** a code and the named parameters its
  message needs. The code decides the category, and the category the
  transport's status, so no caller chooses a status.
- **Codes are defined once, in protobuf,** and the Go and TypeScript
  enums are generated. A code is defined in the change that first
  returns it.
- **One interceptor produces every error response,** for calls and
  streams alike: rule errors, a missing session, rate limits and panics.
  It logs each error once, with its whole chain of causes. Every error
  carries the trace id.
- **The engine returns rule errors of its own,** since it imports
  nothing generated. One function at the API's boundary gives each its
  code, in a switch the linter checks is complete.
- **The server sends no text for a person to read.** The page builds the
  message from the code and parameters, and its checks fail if any
  code lacks a message in any locale.
- **Nothing of the cause is sent.** It is in the logs, under the trace
  id, which the page shows with every error.
- **An outage is never "signed out".** Only an explicit unauthenticated
  answer ends the session in the browser.

## Alternatives rejected
- **Text written by the server.** It can be in one language only.
- **A status chosen where the error is raised.** The same code then
  answers differently by where it came from.
- **Giving the transport's own refusals the common shape.** Connect
  answers a body it cannot decode, or one too large, before any
  interceptor runs. Changing those answers would mean rewriting its
  responses for each of its wire formats. The page needs a rule for an
  error the server did not write anyway, because a proxy answers for
  itself when no server is up.
- **A `retry_after` on "unavailable".** For a rate limit the server
  knows when the next call is allowed; for an outage any number would
  be invented. The page needs a back-off of its own regardless.

## Consequences
- Each of the page's reactions is written once, by code.
- Adding an error means editing the definitions and a message in every
  locale, and its parameters need care to read naturally in each
  language.
- The server's logs stay in English.
- Some answers hold no code of this kind, and the page handles those by
  the transport's code alone.
