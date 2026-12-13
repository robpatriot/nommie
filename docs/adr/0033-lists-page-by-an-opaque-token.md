# 33. A paged list continues from an opaque token

Status: accepted, on 2026-12-13

## Context
A person's finished games are listed a page at a time, newest first, and
games go on finishing while someone pages through them.

## Decision
A page's response carries a token, and the next request sends it back.
The token holds where the page ended, and the next page continues
strictly after that point. The caller never reads a token or makes one.

## Alternatives rejected
- **Page numbers.** A game that finishes while someone pages moves every
  later game down one, so a game is shown twice.
- **The end time and id of the last game as two fields of the request.**
  It would fix the order of the list in the API for good.

## Consequences
- A game finishing meanwhile shifts nothing.
- The server can change what a token holds, and so the order of a list,
  without changing the API.
- A caller cannot jump to a page, only go on from the last.
- Any later paged list follows the same form.
