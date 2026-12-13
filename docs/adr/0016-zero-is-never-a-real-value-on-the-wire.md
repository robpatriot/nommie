# 16. Zero is never a real value on the wire

Status: accepted, on 2026-12-13

## Context
In protobuf a field that was not set reads as zero. The version this one
replaced had faults in which a missing seat or id became 0 unnoticed,
and seat 0 was a real seat.

## Decision
The API's definitions follow three rules, so that an unset field cannot
be taken for a choice:

- **Seats are numbered 1 to 4 on the wire,** so 0 can only mean "no
  seat". One function at the boundary translates to the engine's own
  numbering, 0 to 3.
- **Every enum's zero value is "unspecified",** never a real choice.
  A choice such as "use the browser's language" is a named value.
- **A number is marked optional wherever absent differs from zero.** A
  bid of 0 is a real bid and is not "has not bid".

The interceptor refuses any request that holds an unspecified value.

## Alternatives rejected
- **The engine's numbering on the wire,** with seats 0 to 3. A request
  that left the seat out would name the first seat.

## Consequences
- A field left out is refused by name, before any handler runs.
- Seat numbers differ by one between the API and the engine, and every
  seat crosses the boundary through the one translation.
- A new enum starts with an unspecified value, and a new number field
  needs the question asked of it: does absent differ from zero?
