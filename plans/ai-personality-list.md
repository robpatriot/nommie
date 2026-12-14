# One place to add an AI personality

## Goal

Adding an AI personality today means writing its name in about a dozen
places: five entries in `internal/ai/player.go`, two lists in
`.golangci.yml`, a value of the API's enum, two switches in
`internal/api/convert.go`, three places in `internal/simulator/player.go`,
the setup page's menu, the label under a seat, and five message files.
Three players ported from v2 are about to be added, one unit each.

After this unit a personality is added by writing its package under
`internal/ai` and one entry in one table in `internal/ai/player.go`. The
API, the page, the simulator and the lint rules learn of it from that
table. No personality is added here and no player plays differently.

## Acceptance criteria

**The AI package (`internal/ai`)**

1. `ai.Offered()` returns one entry for each personality a host may choose,
   in the order to offer them. Each entry gives the personality's label
   (the stored text, such as `reckoner`), its name as people read it
   (`Reckoner`), and the difficulties it is offered at, strongest first.
   Today that is exactly: `reckoner`, "Reckoner", strong; then `random`,
   "Random", strong, medium and weak.
2. `ai.Offers(personality, difficulty)` is true for exactly the pairs that
   `ai.Offered()` lists.
3. `ai.Default()` is the first entry of `ai.Offered()` at the first of its
   difficulties, with that personality's current version.
4. `ai.Name(personality)` returns the name and true for every label in
   `ai.Personalities()`, and `"", false` for any other text, the empty text
   included.
5. `ai.PlayerOf(personality)` returns a player and true for every label in
   `ai.Personalities()`, and `nil, false` for any other text.
6. Every label in `ai.Personalities()` has a version (`ai.Version`) whose
   major is at least 1, and is in `ai.Offered()` with one difficulty at
   least: no personality exists that a host may not choose.
7. Changing a value returned by `ai.Offered()`, or a slice inside it, does
   not change what a later call returns.

**The API**

8. An AI seat in a game's snapshot, in the lobby's lists and in a finished
   game carries `personality`, now text: the seat's stored label exactly as
   stored; and `name`, the personality's name. A seat whose stored label is
   not a personality (`ai.Name` gives false) carries the label as stored
   and an empty `name`; in a pregame it is also listed in
   `unoffered_ai_seats`, as now.
9. A pregame snapshot carries `offered_ai`: the entries of `ai.Offered()`
   in the same order, each with its label, its name and its difficulties.
   Every viewer gets the same list: the host, another seated player and a
   spectator.
10. `AddAI` and `ChangeAI` take the personality as `personality`.
    With a label and a difficulty that `ai.Offers` accepts they succeed as
    now, and the seat is stamped with the personality's current version.
    Nothing is stored by a request that is refused:
    - an empty label, or a label that is no personality (`ai.Name` gives
      false), is refused with `VALIDATION_ERROR` and the field
      `personality`;
    - a personality at a difficulty it is not offered at is refused with
      `VALIDATION_ERROR` and the field `difficulty`, as now;
    - an unspecified or undefined difficulty is refused as now, before the
      game is read;
    - a request that also has no version, a stale version or a missing
      game is refused for that, whatever its label.
11. The API's definitions no longer hold the enum `AiPersonality`. In
    `AiPlayer`, `AddAIRequest` and `ChangeAIRequest` the field
    `personality` keeps its name and number and becomes a string.
    `scripts/lint` passes, and no longer compares the definitions with
    those on `origin/main`.

**The page**

12. The setup page's menu for an AI seat lists exactly the entries of the
    pregame's `offered_ai`, in order, each shown by its name as criterion
    17 gives it. Given a
    pregame whose list holds an entry the page has never heard of (label
    `zed`, name "Zed", difficulty weak), the menu shows "Zed", and choosing
    it sends `ChangeAI` with `personality` "zed" and the weak
    difficulty.
13. Choosing an entry sends `ChangeAI` with that entry's label and the
    first of its difficulties.
14. "Add AI player" sends `AddAI` with the label and the first difficulty
    of the first entry of `offered_ai`. With an empty list the button is
    disabled.
15. The menu of a seat in `unoffered_ai_seats` shows "No longer available"
    selected and disabled, with the offered entries below it, as now.
16. The line under an AI seat's name on the setup page, and in the scores
    panel at the table and on Game Over, reads the seat's name, as
    criterion 17 gives it, and its version, as "Reckoner 1.0" does now. A
    seat with an empty `name` and no message for its label shows no such
    line. On the setup page a seat in `unoffered_ai_seats` keeps
    the line "No longer available", whether or not it has a name.
17. A personality is shown by the message `setup.ai.names.<label>` of the
    page's language where there is one, and by the `name` the server sent
    where there is not. In the menu and in the line under a seat alike:
    - label `random` in German reads "Zufällig", in Spanish "Aleatorio",
      in French "Aléatoire", in Italian "Casuale" and in English "Random";
    - label `reckoner`, name "Reckoner", reads "Reckoner" in every
      language, and no message file holds it;
    - label `zed`, name "Zed", reads "Zed" in every language.
    The keys `setup.ai.player.reckoner` and `setup.ai.player.random` are
    gone from all five message files; `setup.ai.names.random` is in all
    five, since every language holds every message English has.

**The simulator**

18. Every label in `ai.Personalities()` is a kind a player may be named by
    on the command line, with or without a label of its own (`random`,
    `a=random`). The seat is then played by `ai.PlayerOf` of that label.
19. Only `reckoner` takes settings. Any other kind named with settings
    (`random:X=1`) is an error that says the kind has no settings.
20. A kind that is no personality is an error that names the kind given
    and lists every kind there is.
21. `TestPinnedRecord` in `internal/simulator` passes unchanged: no game and
    no record differs.

**The lint rules**

22. A package added under `internal/ai` is held to the players' import rule
    with no edit to `.golangci.yml`, and the framework may import it with
    no edit. Shown by a check made by hand and recorded in Notes: add a
    scratch package `internal/ai/zzz` and, taking each case below as a
    separate variant of it, confirm that `scripts/lint`
    - passes when it imports only the engine and the toolkit, and when
      `internal/ai/player.go` imports it;
    - fails when it imports `internal/ai`;
    - fails when it imports `internal/ai/reckoner`;
    - fails when it imports `os`;
    and that `internal/ai/toolkit` importing `internal/ai/reckoner` still
    fails. Remove the scratch package afterwards.

**Everything else**

23. Every existing test that is not about the names removed here passes
    unchanged, and `scripts/generate` run twice changes nothing the second
    time.

## Decisions

1. **The API carries a personality as text, and the server says which are
   offered. ADR.** `AiPlayer`, `AddAIRequest` and `ChangeAIRequest` carry
   the stored label as a string. The pregame carries the list of players on
   offer, each with its label, name and difficulties. The page shows what
   it is sent, and holds a personality's name only where a translation of
   it is wanted (decision 4).
   *Reason:* the enum made the API, both converters, the menu, the label
   and five message files each hold every personality's name. The page
   already handles a player it cannot name, and the server already refuses
   a choice that is not offered, so the enum guarded nothing the server
   does not check.
   *Rejected:* keeping the enum and generating the rest from it (the page
   would still need a name for each value, and the table in `internal/ai`
   would be a second list to keep in step with the definitions); a separate
   call that lists the players (one more request and one more thing for the
   page to hold, for a list a pregame snapshot can carry in a few bytes).
   The record notes that record 37's "the API's value
   `AI_PERSONALITY_RECKONER`" no longer exists; the rest of record 37
   stands.

2. **The offered list is in the pregame state, sent to every viewer.**
   *Reason:* everything in a pregame is public, and the setup page is the
   only place a player is chosen.
   *Rejected:* sending it to the host alone (a second shape of pregame for
   no secrecy gained).

3. **The default is the first entry, at its first difficulty.** The table's
   order is the order to offer, the default first, as the list of
   personalities already was. `ai.Default()` reads it, and "Add AI player"
   sends the first entry it was given.
   *Reason:* the default was named twice, in `ai.Default()` and in
   `web/src/live/roomActions.ts`. Now it is named once.
   *Rejected:* an empty label in `AddAI` meaning "the default" (it would
   make the zero value a real request); a separate "default" mark on an
   entry (a second thing to keep true beside the order).

4. **A translation of a name is optional, and the server's name is the
   fallback.** The page looks for the message `setup.ai.names.<label>` and
   shows the server's `name` when there is none. The random player keeps
   its translations, since "Random" describes it more than it names it. A
   proper name, such as Reckoner, has no message and is the same in every
   language.
   *Reason:* a new personality then needs no entry in the page, and one
   whose name is a word of the language can still have it translated.
   *Rejected:* no translation at all (the random player would read
   "Random" in every language); a message for every personality (an entry
   in five files for each, which this unit removes). The messages are in
   a group of their own, `names`, and not in `setup.ai.player`, whose
   other keys (`label`, `unavailable`, `versioned`) a personality's label
   could otherwise collide with.

5. **A seat carries both the label and the name.** The menu needs the label
   to show which entry a seat holds and to send a change. The scores panel
   of a started or finished game needs the name and has no offered list.
   *Rejected:* the name alone as the identity (the stored label and the
   simulator's kind are lower case and stay so); the label alone with the
   page looking the name up (no list to look in outside a pregame).

6. **Difficulty stays an enum.** Its three values are fixed and the page
   translates nothing of them today. Only the personality moves to text.

7. **The comparison of the API with `main` is switched off until
   go-live, and `personality` keeps its name and number.** `scripts/lint`
   ran `buf breaking --against '.git#ref=origin/main'`, which refuses a
   field whose type changes in place. The check exists so that a page
   loaded before a deployment still works after it. Nothing is deployed to
   players yet, so it protects nothing and would force a second name for
   one field. The line and its comment are removed from `scripts/lint`,
   with the check of `origin/main` that served only it; the `breaking`
   section of `buf.yaml` stays, so that restoring the check is restoring
   that line. `docs/setup/deployment-stream.md` records that it is
   restored at go-live.
   *Rejected:* a new field `personality_label` with the old number and
   name reserved (passes the check, and leaves the API with an awkward
   name and reserved fields for good, to protect pages that do not
   exist); an exception for this one change (Buf has none for a single
   field short of ignoring the whole file).

8. **One table in `internal/ai`.** The four tables keyed by label (player,
   order, difficulties, version) become one ordered list with an entry for
   each personality. The label constants `ai.Reckoner` and `ai.Random`
   stay, declared beside the table, because Go code and tests outside the
   package name those two players. A new personality gets a constant only
   if code outside names it. Every entry is offered at one difficulty at
   least: a personality a host may not choose has no use, so the table has
   no way to hold one.
   *Rejected:* each player package exporting its own label and name (the
   framework would still list every package, and a label is the
   framework's business, not the player's).

9. **The simulator's kinds are the table's labels.** A kind without
   settings is any label of `ai.Personalities()`, seated with
   `ai.PlayerOf`. Reckoner alone is named in the simulator, because it
   alone has settings. `simulator.KindRandom` is removed and
   `simulator.KindReckoner` stays.
   *Reason:* the simulator held a constant, a parser case and a seating
   case for each kind.
   *Rejected:* seating a kind by putting its label on the seat (seating
   rotates, and the labels of a simulated game are otherwise all the same).

10. **The lint rules match folders by pattern.** The players' rule applies
    to every folder under `internal/ai` except `toolkit`; the framework's
    rule allows any package under `internal/ai/`. That also lets the
    framework import the toolkit, which nothing forbids.
    Tried with a copy of the configuration outside the repository: the
    present code passes under both patterns, and an import removed from
    the players' allowed list is then reported in both player packages.

11. **A label that is no personality is refused in the game service, for
    the field `personality`.** The interceptor used to refuse an
    unspecified personality as it does every unspecified enum, before the
    game was read. A label is text, so the empty one is now refused where
    an unknown one is: in `gameservice`, inside the transaction, after the
    checks of the version and the game. The API layer names the field:
    `personality` when `ai.Name` does not know the label, `difficulty`
    otherwise.
    *Reason:* one check and one place for every label that is not offered;
    the game service's order (version and game first) is the order every
    other refusal there follows.
    *Rejected:* a separate check for the empty label in the interceptor
    (two refusals of the same fault, in two orders).

12. **The error's text quotes at most the first 32 bytes of a refused
    label.** `gameservice.UnknownAIError`'s text reaches the log, not the
    response, and a label is now the client's text, up to the request
    limit of 64 KiB. No request is refused for its label's length.

13. **No version changes.** No player plays differently, so no
    personality's version is raised.

## Affected

### Binding

**`internal/ai`, exported**

```go
// Offer is a personality a host may choose and the difficulties it is
// offered at.
type Offer struct {
	Personality  string   // the stored label
	Name         string   // as people read it
	Difficulties []string // strongest first
}

func Offered() []Offer
func Name(personality string) (string, bool)
func PlayerOf(personality string) (Player, bool)
```

`Personalities`, `Difficulties`, `Offers`, `Version`, `Default`, `Player`,
`TakeTurn`, `TakeTurnWith`, `Due`, the constants `Reckoner`, `Random`,
`Strong`, `Medium` and `Weak` keep their signatures and meanings.
`Personalities()` returns the labels of `Offered()`, in its order. A
stored label that is no personality is still played by the default
personality.

**The API's definitions**

`proto/nommie/v1/game.proto`:

```proto
// The enum AiPersonality is deleted.

message AiPlayer {
  // The personality's stored label, such as "reckoner". It is what AddAI
  // and ChangeAI take.
  string personality = 1;
  AiDifficulty difficulty = 2;
  HumanPlayer original = 3;
  AiVersion version = 4;
  // The personality's name as people read it. Empty when the label is no
  // longer a personality.
  string name = 5;
}

// AiOffer is an AI player a host may choose.
message AiOffer {
  string personality = 1;
  string name = 2;
  // The difficulties it is offered at, strongest first.
  repeated AiDifficulty difficulties = 3;
}

message PregameState {
  // ... fields 1 to 8 unchanged ...
  // The AI players a host may choose, in the order to offer them. The
  // first, at the first of its difficulties, is the one to add when none
  // is chosen.
  repeated AiOffer offered_ai = 9;
}
```

`proto/nommie/v1/game_service.proto`: in `AddAIRequest` (field 3) and
`ChangeAIRequest` (field 4), `AiPersonality personality` becomes
`string personality`. Nothing else in either message changes.

Existing comments on unchanged fields are kept.

**What must not change**

- The stored labels, the schema and every query: `game_seats` already holds
  the label as text.
- `engine`: nothing in it changes.
- Which requests are refused and with which error code; when a version is
  stamped; that a game does not start while a seat holds a player not
  offered.
- How any player plays, and every simulator record.
- The simulator's command line for `random` and `reckoner`, with and
  without labels and settings, and the form of a record's header.
- The page's wording in every language.

### Suggested shape

**`internal/ai/player.go`**

```go
type personality struct {
	label   string
	name    string
	player  Player
	levels  []string // one at least, strongest first
	version engine.AIVersion
}

// table holds every personality in the order to offer them, the default
// first. It is the one place a personality is added.
var table = []personality{
	{Reckoner, "Reckoner", reckoner.New(reckoner.DefaultSettings()), []string{Strong}, engine.AIVersion{Major: 1}},
	{Random, "Random", random.Player{}, []string{Strong, Medium, Weak}, engine.AIVersion{Major: 1}},
}
```

A small unexported lookup by label serves `Name`, `PlayerOf`, `Version`,
`Offers` and `playerFor`. `Offered` clones each slice. The comments on Reckoner's and the random player's
levels move to their entries.

**`internal/api`**

- `convert.go`: delete `personalityFromWire` and `personalityToWire`.
  `aiFromWire` takes the label as a string.
- `snapshot.go`: `occupantToWire` sets `Personality` from the stored
  label and `Name` from `ai.Name`. The pregame's conversion sets
  `OfferedAi` from `ai.Offered()`, with `difficultyToWire` for each
  difficulty.
- `game.go`: `AddAI` and `ChangeAI` pass `GetPersonality()`, now a string.
- `validate.go`: the interceptor's check of enums no longer sees a
  personality.
- `gameerror.go` maps `gameservice.UnknownAIError` to
  `invalid(err, "difficulty")` today; choose the field as decision 11
  says, and correct the comment there that every personality the API
  names exists.
- `gameservice.UnknownAIError.Error` cuts the label as decision 12 says.
- `gameerrors_integration_test.go`
  (`TestEveryEnumOfEveryRequestIsRefusedWhenUnspecifiedOrUndefined`)
  covers the enums that remain.

**`internal/simulator`**

- `player.go`: `parseBody` treats `reckoner` as now; any other kind found
  in `ai.Personalities()` gives `Player{Kind: kind}` and refuses settings;
  the error for an unknown kind joins `ai.Personalities()`. `seated`
  returns `reckoner.New(*p.Settings)` for a Reckoner with settings and
  `ai.PlayerOf(p.Kind)` for a known kind without, so it no longer returns
  nil for the random player. Remove `KindRandom`; tests that use it use
  `ai.Random`.
- `run.go` near line 460 labels every simulated seat as the random player
  only so that the seat is an AI's; it can stay. Correct its comment: no
  seat is now without a player.
- `cmd/simulator/main.go`: `playerUsage` lists the kinds; build the list
  from `ai.Personalities()`. The examples in the package's comment and the
  checks of `KindReckoner` stay.

**`scripts/lint`**

- Remove the `buf breaking` line, its comment and the check that
  `origin/main` exists. `buf format` and `buf lint` stay.

**`.golangci.yml`** (depguard)

- `ai` rule: replace the two player import paths with the prefix
  `github.com/robpatriot/nommie/internal/ai/`.
- `ai-players` rule: files `**/internal/ai/*/*.go`, less
  `**/internal/ai/toolkit/*.go` and `$test`.
- Update the comment above the rules to match.

**`web`**

- `src/game/Setup.tsx`: build the menu's options from
  `pregame.offeredAi`; an option's value is the label; the seat's current
  value is its `personalityLabel`; `changeAi` carries the label and the
  entry's first difficulty.
- `src/live/roomActions.ts`: `addAi` and `changeAi` carry a label and a
  difficulty given by the caller; delete the comment about the default
  being named twice. "Add AI player" in `Setup.tsx` passes the first
  offer.
- One small function gives a personality's name to show, for the menu and
  the label alike: the message `setup.ai.names.<label>` when the language
  has it (use-intl's `t.has`), else the server's name.
- `src/table/AiLabel.tsx`: use that function; return null when it gives
  nothing.
- `src/i18n/messages/*.json`: remove `setup.ai.player.reckoner`; move
  `setup.ai.player.random` to `setup.ai.names.random`, keeping each
  language's wording.
- `src/test/gameSnapshots.ts` and `src/dev/SetupGallery.tsx`: fixtures
  give a label, a name and an offered list. The gallery's case of an
  unnamed player becomes an empty name.
- Tests that import `AiPersonality`: `src/game/aiSeatMenu.test.tsx`,
  `aiVersion.test.tsx`, `roomActions.test.tsx`, `setup.test.tsx`.

**Go tests that name the enum or the removed pieces** (named so that the
test engineer may change them): `internal/api/reckoner_integration_test.go`,
`internal/api/aiversion_integration_test.go`,
`internal/ai/reckoner_label_test.go`, `internal/ai/version_test.go`,
`internal/simulator/reckoner_kind_test.go`, `label_test.go`,
`seating_test.go`, `simulator_test.go`, `worth_test.go`, and any other test
the compiler shows after the definitions are regenerated.

**Documents**

- `docs/api.md`: "Names" and "AI players offered" (label, name, the
  offered list, the default, and the field each refusal names).
- `docs/game-room.md`: where the menu's entries and the seat's line come
  from (lines near 57 and 244).
- `docs/simulator.md`: a player is any personality's label, or `reckoner`
  with settings (near line 25).
- `docs/architecture.md`: the `ai` row, if its wording no longer fits.
- `docs/adr/`: the record for decision 1.
- `docs/rewrite/decisions.md`: read D-01 and D-30 for anything this
  contradicts and correct it in place.
- `docs/setup/ai-players-stream.md`: "What is built" (the table, `Offered`,
  `Name`, `PlayerOf`, the simulator's kinds); remove the point about the
  default being named in two places from "Points for the next design
  session"; under "What is left", record this unit as done before the
  three v2 players, and add what adding a personality now takes. Record
  there, for the port's design session, that the first ported player is
  named Strategist (v2's Strategic), agreed on 2026-12-14.
- `docs/setup/deployment-stream.md`: restore the comparison of the API
  with `main` in `scripts/lint` at go-live.
- `docs/development.md` and any other document that says `scripts/lint`
  makes that comparison: correct it.
- `docs/setup/handover-to-claude-code.md`: the AI players' status line.

## Open questions

None.

## Tasks

- [ ] Read `docs/architecture.md`, `docs/api.md` and `docs/testing.md`
      ("Who writes the tests").
- [ ] Change the two definition files as under "Binding"; run
      `scripts/generate`.
- [ ] `internal/ai`: the one table, `Offered`, `Name`, `PlayerOf`.
- [ ] `internal/api`: label and name on a seat, the offered list in the
      pregame, the two requests, the field a refusal names and the
      text of the error.
- [ ] `internal/simulator` and `cmd/simulator`: kinds from the table.
- [ ] `.golangci.yml`: the two patterns. `scripts/lint`: the comparison
      with `main` removed.
- [ ] `web`: the menu, the two actions, the name to show, the label, the
      message files, the fixtures and the gallery.
- [ ] Hand the acceptance criteria to the test engineer, naming the tests
      listed under "Suggested shape"; then plant faults one at a time.
- [ ] Make the check of criterion 22 by hand and record it in Notes.
- [ ] Look at the setup page in the gallery or a running stack: the menu,
      "Add AI player", the line under a seat and the scores panel.
- [ ] Documents, and the record in `docs/adr/` for decision 1.
- [ ] `scripts/test`, `scripts/lint`, a second `scripts/generate` that
      changes nothing, `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch.

## Notes
