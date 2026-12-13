# 19. One error type, its codes defined in protobuf, and one place that answers

Status: accepted, on 2026-12-13

## Context
A refusal must tell the page what happened precisely enough to say it in
the person's language, and must tie to the server's logs. The version
this one replaced raised errors in two ways, so one code came back with
different statuses. It passed data through English sentences and parsed
it back, and its page showed the server's English text almost
everywhere.

## Decision
- The server has one error type: a code and the named parameters its
  message needs. The code decides the transport's status.
- Codes are defined once, in protobuf, and generated for both sides.
- One interceptor produces every error response, for calls and streams
  alike.
- The server sends no text for a person to read. The page builds the
  message from the code and its parameters.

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
  be invented.

## Consequences
- Adding an error means editing the definitions and a message in every
  locale, and its parameters need care to read naturally in each
  language.
- The server's logs stay in English.
