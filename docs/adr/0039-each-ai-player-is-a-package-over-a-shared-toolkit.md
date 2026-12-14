# 39. Each AI player is a package of its own, over a shared toolkit

Status: accepted, on 2026-12-14

## Context
More AI players are to be built beside Reckoner, each with its own
judgement of a hand. They share the facts a seat knows for certain: the
cards unseen, the seats shown void, the cards each seat holds. Kept in one
package, any player could call another's valuation or chances, and nothing
would show that one player's play had come to depend on another's.

Go forbids two packages importing each other. The framework, which takes a
turn and maps a seat's label to its player, must name every player; every
player needs the shared facts. So the facts cannot be in the framework's
package if each player is a package of its own.

## Decision
- `internal/ai` is the framework: the `Player` interface, the turn
  function, the seed of each decision, and the personalities, difficulties
  and versions. It imports each player and holds none.
- Each player is a package under it, such as `internal/ai/reckoner` and
  `internal/ai/random`. A player imports the engine and the toolkit and
  nothing else of this module. It satisfies `ai.Player` by its methods,
  without importing the framework.
- What every player shares is in `internal/ai/toolkit`, which imports only
  the engine. A fact, or a calculation that judges nothing, enters it when
  a second player needs it, never in advance. Nothing that values a card,
  gives a chance or chooses ever enters it: a player's judgement stays in
  its own package.
- The linter's import rules enforce the direction: one rule for the
  framework, one for the toolkit and one for the players. A player that
  imported the framework, or the toolkit a player, would be an import
  cycle, which the compiler refuses.

## Alternatives rejected
- **The facts in `internal/ai`, each player registering itself when its
  package loads.** The server, the simulator and the tests would each have
  to import every player for that side effect alone. A forgotten import
  would drop a player without an error, and the table of players would be
  global state changed at start-up.
- **The facts and `Player` in `internal/ai`, with the turn function and the
  tables of personalities moved to a new package.** Every caller of the
  turn function in the game service, the API and the simulator would change
  its imports for no change in behaviour.
- **The random player left unexported in `internal/ai`.** It has no
  judgement to hide, but the framework would then hold one player, an
  exception every reader of the layout would need explained.
- **Naming the shared package `facts`.** Too narrow for what it may come to
  hold: calculations that judge nothing, such as which card is winning a
  trick.

## Consequences
- A new player is a new package, added to the framework's table of
  players and to the players' lint rule. It cannot see another player's
  judgement.
- A calculation two players both want is moved to the toolkit only if it
  judges nothing. One that judges is written in each player that wants it.
- An internal test of a player cannot import the framework, since the
  framework imports the player: such a test plays a game through the engine
  alone, or asks the player for each move itself.
