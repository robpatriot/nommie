# 37. The strong AI player is named Reckoner, everywhere

Status: accepted, on 2026-12-13

## Context
The strong AI player was built and measured in the simulator before a host
could seat it. Until then the code, the simulator and the documents called
it after its technique: the player that reasons by rules from what it knows
for certain. Making it selectable puts a name on the wire, in every stored
seat that holds it, and on the setup screen.

A stronger player, such as one that samples the deals of the unseen cards,
is meant to arrive later as the same player a host chooses, not as another
choice beside it. Stored games and the API's enum outlive any one technique.

## Decision
- The player is named Reckoner in every place: the API's value
  `AI_PERSONALITY_RECKONER`, the stored label `reckoner`, the Go type
  `ai.ReckonerPlayer`, the simulator's kind `reckoner`, and the setup
  screen, where the name is not translated.
- The name names a player, never a technique or a version. A stronger way
  of playing arrives under the same name.
- The simulator's old kind `rule` is not kept as an alias. Records are
  local files that a run recreates.

## Alternatives rejected
- **`rule` in the API and in storage.** It names the technique, and becomes
  untrue in every stored seat once the player samples deals.
- **`reckoner` on the wire, with the technique's name kept in the Go code
  and the simulator.** Two names for one player, in the places where they
  are most often read side by side.
- **Accepting `rule` in the simulator as an alias.** A shim for files that
  are recreated by running the simulator again.

## Consequences
- A stronger Reckoner changes how seats already stored play, with no change
  to the API or the data.
- Commands recorded in the documents from runs at earlier commits are
  written with `reckoner` and no longer run as written at those commits;
  the AI and simulator tracks' notes say so.
- A player that must be told apart from Reckoner, such as a candidate in a
  simulator comparison, is named by its settings or a label, not by a new
  kind.
