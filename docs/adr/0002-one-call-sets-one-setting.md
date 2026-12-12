# 2. One call sets one setting

Status: accepted, on 2026-12-11

## Context

A person may have several tabs open, each holding a copy of their settings,
and may change a setting in any of them. A change must not undo a change
made in another tab that the first had not yet heard of.

## Decision

`UserService.SetSetting` takes a request whose `oneof` names exactly one
setting and its new value, and sets it outright. It carries no version: the
last write wins. It answers with all the settings, for the page that made
the change; other pages learn of it from the user stream. The check of a
request lets an enum be unset when it is a member of a `oneof` that is not
the member set; the handler checks which member, if any, is set.

## Alternatives rejected

- One call that replaces all the settings: a tab holding old values would
  overwrite another tab's change.
- One call for each setting: seven calls that differ only in a type.
- `optional` fields in one message: they allow several settings at once,
  and need the same change to the request check anyway.
- Each enum setting wrapped in a message of its own, to pass the request
  check: the check searches an absent message too.

## Consequences

Two tabs that change different settings never interfere. A new setting is
one more member of the `oneof`. The request check holds one exception to
its rule that no enum may be left unspecified.
