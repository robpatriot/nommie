# Each AI player in a package of its own, over a shared toolkit

## Goal

Split `internal/ai` into four packages, so that the three v2 players can be
ported as packages of their own beside Reckoner and none can see another's
judgement:

- `internal/ai`: the framework. The `Player` interface, the turn function,
  the seed of each decision, and the personalities, difficulties and
  versions.
- `internal/ai/toolkit`: what every player shares. For now, only the facts a
  seat knows for certain.
- `internal/ai/reckoner`: Reckoner. Its valuation, its chances, its
  combinatorics and its settings.
- `internal/ai/random`: the random player.

Nothing in how any player plays changes: every game plays out exactly as it
did before. No version of a personality is raised.

## Acceptance criteria

1. **Play is unchanged.** `TestPinnedRecord` in
   `internal/simulator/simulator_test.go` passes with its pinned hash
   untouched.
2. **Play is unchanged at size**, by a named check, "the record
   comparison". Before any code is edited, play these four runs with
   `just simulate`, 240 games each, keeping each record with `-o` in a folder
   outside the checkout:
   - `-seed 1 reckoner reckoner reckoner reckoner`
   - `-seed 2 reckoner reckoner reckoner reckoner`
   - `-seed 1 reckoner reckoner random random`
   - `-seed 1 a=reckoner:RuffVoid=0.7,BidPressure=0.8 reckoner random random`

   When the code is finished, play the same four again. For each pair, every
   line after the first is identical byte for byte (the first line is the
   header, whose `build` differs). The summary for review states the result.
3. **The import direction holds**, shown by `go list`:
   - `internal/ai/toolkit` imports, of this module, only `internal/engine`;
   - `internal/ai/reckoner` imports, of this module, only `internal/engine`
     and `internal/ai/toolkit`;
   - `internal/ai/random` imports, of this module, only `internal/engine`;
   - no non-test file outside `internal/ai` imports `internal/ai/toolkit`
     or `internal/ai/random`.
4. **The linter enforces it.** With the lint rules of "Binding" in place,
   each of these, planted one at a time in a non-test file and then removed,
   makes the lint run fail with a finding from `depguard` that names the
   import, and the lint run passes with none planted:
   - `internal/ai/reckoner` importing `time`;
   - `internal/ai/reckoner` importing `crypto/sha256`, which the framework
     may import and a player may not;
   - `internal/ai/toolkit` importing `os`;
   - `internal/ai` importing `os`.

   Each planted import is used, as in `var _ = time.Now`, so that the build
   passes and the finding is the linter's. A player importing the framework,
   and the toolkit importing a player, are not planted: each is an import
   cycle, which the compiler refuses whatever the rules say.
5. **The toolkit holds no judgement.** No function or method of
   `internal/ai/toolkit` returns a chance or takes a setting: every result
   is a set of cards, a count, a seat's facts or a yes or no. This is
   checked by the reviewer reading the package's exported names.
6. **Every test that existed still exists and passes**, in the package its
   subject moved to, with no assertion weakened or dropped. A test is
   changed only in the names it uses and in how it obtains the states of a
   game ("Tests", below), which keeps each test's seeds. One test is split
   in two because its assertions fall in two packages; "Tests" names both
   halves. `scripts/test backend` passes.
7. **`internal/ai` holds no player.** `Settings`, `DefaultSettings`,
   `NewReckonerPlayer`, `ReckonerPlayer`, `CardWorth` and the unexported
   `randomPlayer` are gone from it, with no alias or wrapper left behind.
   The constants `ai.Reckoner` and `ai.Random`, the personalities' labels,
   stay.
8. A seat labelled `reckoner`, and a seat whose label names no personality,
   still play as `reckoner.New(reckoner.DefaultSettings())` does
   (`TestReckonerLabelSeatsTheReckonerPlayer` and
   `TestUnknownLabelPlaysAsReckoner`, updated in names only). A seat
   labelled `random` plays as `random.Player{}` does; criteria 1 and 2 show
   that its games are unchanged.

## Decisions

1. **The shared part is a third package, `internal/ai/toolkit`, and the
   framework imports the players. ADR.**
   Go forbids two packages importing each other. The framework must name
   each player, to map a seat's label to it, and each player needs the
   shared facts; so the facts cannot be in the framework's package. With
   the facts in a third package, a player imports the engine and the
   toolkit and nothing else of this module, satisfies `ai.Player` without
   importing it (Go checks an interface by the methods a type has, not by a
   declaration), and no caller of `ai.TakeTurn`, `ai.Default`, `ai.Offers`
   or `ai.Version` changes.
   Rejected:
   - Facts in `internal/ai`, each player registering itself when its
     package loads. The server, the simulator and the tests would each have
     to import every player for that side effect; a forgotten import drops
     a player without an error, and the table of players becomes global
     state changed at start-up.
   - Facts and `Player` in `internal/ai`, with the turn function and the
     tables of personalities moved to a new package. About thirty files of
     the game service, the API and the simulator would change their imports
     for no change in behaviour.
2. **The package is named `toolkit`, and what enters it is controlled.** It
   may come to hold more than facts, so it is not named for them. The rule
   for entry is unchanged: a fact, or a calculation that judges nothing,
   enters when a second player needs it and never in advance. Nothing that
   values a card, gives a chance or chooses ever enters.
   Rejected: `facts`, as too narrow a name for what the package may hold.
3. **What is in the toolkit now** is only what the list of shared facts
   names and Reckoner already has: the set of cards, and a seat's table
   (its own seat, the trump, the cards unseen, the seats shown void, the
   cards each seat holds, the cards undealt) with the two counts taken from
   it, cards unseen in a suit and cards unseen above a card.
   - **The chances and the combinatorics go with Reckoner**, with the two
     counts that only they use (`opponentCards` and `pool`): treating every
     place an unseen card may be as equally likely is Reckoner's judgement.
   - **"Which card is winning the trick" is not extracted now.** It is a
     loop inside Reckoner's `winsTrick` over `engine.Beats`. It moves to the
     toolkit when the first ported player needs it, by the rule of
     decision 2.
4. **Reckoner's exported names drop the repetition:** `reckoner.Player`,
   `reckoner.New`, `reckoner.Settings`, `reckoner.DefaultSettings`,
   `reckoner.CardWorth`, and the method `DealWorth`. A package's name is
   part of every name used from outside it, so `reckoner.ReckonerPlayer`
   would say it twice.
5. **The random player is a package of its own too,
   `internal/ai/random`**, exporting `random.Player`. Every AI player is
   then a package under `internal/ai` and the framework holds none, which
   is one rule with no exception. Rejected: leaving it in `internal/ai`
   unexported because it has no judgement to hide and is thirty lines; the
   exception would have to be explained to every reader of the layout.
6. **The linter keeps the players apart.** The existing rule limits what
   `internal/ai` may import, so that a move depends only on the view and the
   generator given. Its pattern matches only files directly in
   `internal/ai`, so without a change the two new packages would be
   unrestricted. Each gets a rule of its own, which also stops a player
   importing the framework or another player.
7. **No version is raised.** A version tells players that an AI player
   differs from the one they last met, and this one does not.
8. **Existing tests move with their subject and are not written again.**
   This unit specifies no new behaviour, so there is nothing for the test
   engineer to write from. The tests moved are inside their packages
   (`package ai` today), which the implementation session handles.

## Affected

### Binding

**Packages and their imports**

| Package | Holds | May import, besides the standard packages listed |
|---|---|---|
| `internal/ai` | The framework: `player.go` and `turn.go` | `internal/engine`, `internal/ai/reckoner`, `internal/ai/random` |
| `internal/ai/toolkit` | The card set and the table of facts, from `knowledge.go` | `internal/engine` |
| `internal/ai/reckoner` | Everything else of `knowledge.go`, and `chance.go`, `worth.go`, `settings.go`, `reckoner.go` | `internal/engine`, `internal/ai/toolkit` |
| `internal/ai/random` | `random.go` | `internal/engine` |

**What moves where**

- To `toolkit`, exported: the type `cards` with what `deck`, `cardBit`,
  `cardsOf`, `suitCards`, `higherCards`, `count` and `list` do; the
  constants `suits` and `suitSize`; the type `table` with all its fields,
  `tableAtDeal`, `tableInPlay`, `saw` (which stays unexported), `isVoid`,
  `unseenIn` and `unseenAbove`. What moves is binding; the exported names,
  and whether two of these become one function, are the suggested shape's.
- To `reckoner`, unexported as now: `opponentCards`, `pool`, `voidChance`,
  `holdsAbove`, `holdsTrump`, `canBeat`, `unruffed`, `allShorterThan`; all of
  `chance.go`; all of `worth.go`; all of `reckoner.go`; all of
  `settings.go`.
- The bodies of the functions do not change, beyond the names they call.
  In particular the order of every floating-point operation is kept: a
  reordered sum changes a last digit, and a last digit can change a choice
  between near-equal options.

**Names other code uses**

- `reckoner.Player` (was `ai.ReckonerPlayer`), `reckoner.New` (was
  `ai.NewReckonerPlayer`), `reckoner.Settings`, `reckoner.DefaultSettings`,
  `reckoner.CardWorth`, and `(reckoner.Player).DealWorth` with its
  signature and behaviour unchanged.
- `random.Player` (was the unexported `randomPlayer`), a struct with no
  fields, used as `random.Player{}`. Its three methods are unchanged, so it
  draws from the generator exactly as now.
- `reckoner.Settings` keeps its ten fields, their names, their order and
  their defaults: the simulator writes them to a record's header and reads
  settings from the command line by field name.
- `internal/ai` keeps, unchanged: `Player`, `TakeTurn`, `TakeTurnWith`,
  `Due`, `Turn`, `ErrNotAITurn`, `Personalities`, `Difficulties`, `Offers`,
  `Version`, `Default`, and the constants `Reckoner`, `Random`, `Strong`,
  `Medium`, `Weak`. Its table of players holds
  `reckoner.New(reckoner.DefaultSettings())` for `Reckoner` and
  `random.Player{}` for `Random`.
- The string hashed into each decision's seed, `nommie/ai/decision/v1`,
  does not change.

**Callers changed**, in names only: `internal/simulator/player.go` and
`worth.go`, and the simulator's tests that build a Reckoner or name its
settings. The game service and the API use nothing that moves.

**The lint rules**, in `.golangci.yml`, each `list-mode: strict` and not
applied to tests, as the `ai` rule is now:

- `ai`: as now, with `internal/ai/reckoner` and `internal/ai/random` added
  to what is allowed. A player ported later adds its package here.
- A rule for `internal/ai/toolkit/*.go`: the standard packages it uses, from
  the `ai` rule's list, and `internal/engine`.
- A rule for the players, matching `internal/ai/reckoner/*.go` and
  `internal/ai/random/*.go`: the standard
  packages of the `ai` rule's list less `crypto/sha256`, with
  `internal/engine` and `internal/ai/toolkit`. A player ported later adds
  its files to this rule's pattern.
- The comment on the rules says what they are for: a move depends only on
  the view and the generator, and no player sees the framework or another
  player.

**Must not change:** any game played; the pinned hash; the versions; the
API; the schema; the front end.

### Suggested shape

**`internal/ai/toolkit`**, two files:

```go
// cards.go
const (
	Suits    = 4
	SuitSize = 13
)

type Cards uint64

const Deck Cards = 1<<engine.DeckSize - 1

func Of(list ...engine.Card) Cards // was cardBit and cardsOf
func SuitCards(suit engine.Suit) Cards
func HigherCards(c engine.Card) Cards
func (s Cards) Count() int
func (s Cards) List() []engine.Card

// table.go
type Table struct {
	Me      engine.Seat
	Trump   engine.Trump
	Unseen  Cards
	Void    [engine.Seats][Suits]bool
	Held    [engine.Seats]int
	Undealt int
}

func AtDeal(me engine.Seat, hand Cards, handSize int, trump engine.Trump) Table
func InPlay(view engine.PlayingView, me engine.Seat) Table
func (t Table) IsVoid(seat engine.Seat, suit engine.Suit) bool
func (t Table) UnseenIn(suit engine.Suit) int
func (t Table) UnseenAbove(c engine.Card) int
```

`Void` is exported because Reckoner's tests of `unruffed` mark seats void
on a table at the deal. One `Of` with a variable number of cards serves both
the single card and the list: `toolkit.Of(c)`, `toolkit.Of(view.Hand...)`.

**`internal/ai/reckoner`**: Go allows methods only on a type of the same
package, so the chances and `worth` cannot stay methods of the toolkit's
table. Wrap it:

```go
// table is the facts a seat knows, with Reckoner's chances as methods.
type table struct{ toolkit.Table }
```

An embedded field lends its fields and methods to the wrapper, so
`t.pool(suit)`, `t.worth(...)`, `t.UnseenIn(suit)` and `t.Held` all read as
they do now, and the bodies change only in capital letters. Build one with
`table{toolkit.AtDeal(...)}`.

Files: `player.go` (from `reckoner.go`, with the package comment),
`settings.go`, `worth.go`, `chance.go` (the combinatorics), `table.go` (the
wrapper and the chance methods from `knowledge.go`).

The package comment of `internal/ai` says where the players and the toolkit
are; each new package has its own comment.

**`internal/ai/random`**: one file, `player.go`, holding `random.go` with
the type renamed and a package comment. Inside the package, and in the
framework, the standard package `math/rand/v2` is still named `rand`; the
two names do not collide. The framework's internal tests that use
`randomPlayer{}` (`turn_test.go`, if any remain after the moves) use
`random.Player{}`: `random` does not import `internal/ai`, so there is no
cycle.

**Tests.** An internal test of `toolkit` or `reckoner` cannot import
`internal/ai`: `ai` imports `reckoner`, and a test inside a package counts
as that package, so the import would be a cycle. Three tests obtain the
states of a whole game through the unexported `takeTurn`
(`gameStates` in `knowledge_test.go`):

- For the toolkit's and Reckoner's tests that only need positions of play
  (`TestTableInPlayMatchesTheGame`, `tablesInPlay`,
  `TestWorthInPlayIsOneChancePerCard`): a helper in each package that plays
  a game through the engine alone, choosing at each state one of
  `engine.LegalActions` with a generator made once for the game from the
  game's seed, `rand.New(rand.NewPCG(uint64(seed[0]), 0))`. That is the
  random player's variety of positions. Each test keeps the seeds it has.
- For `TestReckonerPlayerOffersExactlyTheLegalChoices`: a helper that asks
  the Reckoner itself for each move and applies it with `engine.Apply`. The
  generator for a move is
  `rand.New(rand.NewPCG(uint64(seed[0]), uint64(n)))`, where `n` counts the
  moves made so far in the game. A move the engine refuses fails the test,
  which is the present assertion that no turn faults. The seeds stay 21, 22
  and 23, and the assertion that the same seed gives the same game stays.
- `TestTableInPlayMatchesTheGame` is split. Its name and the facts that
  `checkTable` asserts stay in `toolkit`. The chances that `checkTable`
  asserts (`voidChance`, `holdsTrump`, `holdsAbove`, `canBeat`) become
  `TestChancesInPlayMatchTheGame` in `reckoner`, on the same seeds, 11 and
  12, with the same assertions.

Where each test file goes:

| File now | Goes to |
|---|---|
| `knowledge_test.go` | Split: the card-set tests, `TestTableAtDeal`, `TestUnseenAboveCountsOnlyUnseenCards`, `TestTableInPlayMatchesTheGame` and the facts asserted by `checkTable` to `toolkit`; `TestWorkedExampleAtTheDeal`, `TestNoCardsHeldCannotBeat`, the `unruffed` tests and the chances asserted by `checkTable` (as `TestChancesInPlayMatchTheGame`) to `reckoner` |
| `chance_test.go`, `worth_test.go`, `reckoner_test.go` | `reckoner`, internal |
| `settings_test.go`, `dealworth_test.go` | `reckoner`, external (`reckoner_test`); they may import `internal/ai` if they need the turn function |
| `ai_test.go`, `turn_test.go`, `taketurnwith_test.go`, `version_test.go`, `reckoner_label_test.go` | Stay in `internal/ai`, with names updated |

`TestWorkedExampleAtTheDeal` asserts one fact (`unseenAbove`) among
chances; it goes to `reckoner` whole.

## Open questions

None.

## Tasks

- [ ] List the open pull requests and report them.
- [ ] Play the four baseline runs of criterion 2, before any edit, and keep
      the records outside the checkout.
- [ ] Create `internal/ai/toolkit` with the card set and the table, and
      move their tests.
- [ ] Create `internal/ai/reckoner` with the chances, the combinatorics, the
      valuation, the settings and the player, and move their tests.
- [ ] Create `internal/ai/random` with the random player.
- [ ] Reduce `internal/ai` to the framework; point its table of players at
      `reckoner.New` and `random.Player{}`; update its tests' names.
- [ ] Update the simulator and its tests to the new names, with the
      comments that say `ai.Settings` or `ai.DefaultSettings`.
- [ ] Change the lint rules, and make the four plantings of criterion 4.
- [ ] Run `scripts/test backend`; confirm the pinned hash is untouched.
- [ ] Play the four runs again and compare (criterion 2).
- [ ] Check criterion 3 with `go list`.
- [ ] Write the record in `docs/adr/` for decision 1.
- [ ] Documents:
  - `docs/architecture.md`: the map of packages gains `ai/toolkit`,
    `ai/reckoner` and `ai/random`, and the line for `ai` says what is left in it.
  - `docs/walkthrough.md`, step 11: where Reckoner is now, and the test
    command, which becomes `./internal/ai/...` to cover the four packages.
  - `docs/simulator.md`: the sentence on the lint rule, and every name that
    moved (`ai.Settings`, `ai.ReckonerPlayer.DealWorth` and any other).
  - `docs/rewrite/simulator-design.md`: the names that moved
    (`NewReckonerPlayer`, `Settings`).
  - `docs/adr/0037-the-strong-ai-player-is-named-reckoner.md` is left as
    written: a merged record is not edited.
  - `docs/rewrite/decisions.md`, D-30: it says the shared part replaced
    "one toolkit of every calculation the players need", which now reads
    against the package's name. Reword it so that it says where each shared
    thing is: the framework in `internal/ai`, and the facts in the package
    `internal/ai/toolkit`, which holds only what D-30 allows and is not the
    toolkit of every calculation that was replaced.
  - `docs/setup/ai-players-stream.md`: "What is built" (the four
    packages, the files, the new names), "What is left, in order" (this
    step done; the entry said the facts stay in `internal/ai`), and
    "Learned the hard way" (that an internal test of a player cannot import
    `internal/ai`).
  - `docs/setup/handover-to-claude-code.md`: the status line of the AI
    players and the order of work.
- [ ] Run `scripts/generate` twice to confirm it changes nothing, and
      `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch.

## Notes
