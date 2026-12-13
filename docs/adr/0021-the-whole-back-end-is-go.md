# 21. The whole back end is written in Go

Status: accepted, on 2026-12-13

## Context
The version this one replaces was written in Rust. Two aims of the
rewrite bear on the language: to write the back end in Go, to a high
standard, with skill in Go a goal in itself; and to use one language for
all of it.

## Decision
Everything behind the API is Go: the server, the game engine, the AI
players and the simulator.

## Alternatives rejected
- **A second language for part of it,** such as the AI players or the
  simulator. They call the engine directly, and a second language would
  need a second engine or a boundary between the two.

## Consequences
- The server, the AI players and the simulator share one engine, as
  ordinary function calls.
- Go has no sum types, so a state that makes no sense is harder to rule
  out than it was in Rust. The engine makes up for it with a small
  package, sealed interfaces for its phases, actions, events and rule
  errors, a lint rule that every switch over one is complete, and
  property tests.
