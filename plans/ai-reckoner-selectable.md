# Make Reckoner selectable and the default

## Goal

The strong AI player, built so far as "the rule player", becomes a player a
host can seat. It is named Reckoner everywhere: in the API, in storage, in
the Go code, in the simulator and in the documents. It becomes the default
player, which is the one "Add AI player" adds and the one that takes over the
seat of a human who leaves a started game. The setup screen gets a menu on
each AI seat's row, with Reckoner and Random.

How Reckoner bids, chooses trump and plays does not change.

Pull request #124 (`frontend-game-over`) is open and changes the game room's
front end. It blocks nothing. Expect a conflict in
`web/src/i18n/messages/*.json` if it merges first; merge `origin/main` as
`CLAUDE.md` says.

## Acceptance criteria

The AI package (`internal/ai`):

1. `ai.Personalities()` returns exactly `["reckoner", "random"]`, in that
   order.
2. `ai.Offers("reckoner", "strong")` is true. `ai.Offers("reckoner", d)` is
   false for `d` of `"medium"` and `"weak"`. `ai.Offers("random", d)` is true
   for each of the three difficulties. Unknown labels, empty labels and
   swapped labels are refused as before.
3. `ai.Default()` returns personality `"reckoner"`, difficulty `"strong"` and
   a zero `Original`, and `ai.Offers` accepts it.
4. A seat labelled `reckoner` makes, from any state, the same move as
   `ai.TakeTurnWith` gives when that seat is handed
   `ai.NewReckonerPlayer(ai.DefaultSettings())`.
5. A seat whose personality label is not known makes the same move as a seat
   labelled `reckoner` would from the same state.
6. A game of four seats labelled `reckoner` plays to the end with every move
   legal and no fault reported, and replays identically from its seed.

The game service and the API:

7. `AddAI` and `ChangeAI` with `AI_PERSONALITY_RECKONER` and
   `AI_DIFFICULTY_STRONG` succeed, and the next snapshot shows that seat's
   `AiPlayer` with those two values.
8. `AddAI` and `ChangeAI` with `AI_PERSONALITY_RECKONER` and
   `AI_DIFFICULTY_MEDIUM` or `AI_DIFFICULTY_WEAK` are refused with the same
   error as an unknown pairing gets today: invalid argument, field
   `difficulty`. The game's version does not change.
9. `AddAI` and `ChangeAI` with `AI_PERSONALITY_RANDOM` behave as before at
   all three difficulties.
10. When a human leaves a started game, the snapshot shows the seat held by
    an `AiPlayer` with `AI_PERSONALITY_RECKONER`, `AI_DIFFICULTY_STRONG` and
    `original` set to that human.

The simulator:

11. `simulator.ParsePlayer` accepts `reckoner`, `a=reckoner` and
    `reckoner:RuffVoid=0.5`, giving kind `"reckoner"` with settings, as it
    gave for `rule` before.
12. `simulator.ParsePlayer("rule")` fails, and the error names the kinds
    `random` and `reckoner`.
13. A record whose header names a player of kind `"rule"` is refused when it
    is replayed, with an error that names the unknown kind.

The setup screen (`web/src/game/Setup.tsx`), for the host:

14. "Add AI player" calls `AddAI` with `AiPersonality.RECKONER` and
    `AiDifficulty.STRONG`.
15. Each AI seat's row holds one select (role `combobox`) whose accessible
    name is the message `setup.ai.player.label` for that seat's number. It
    has two options, in this order: the messages `setup.ai.player.reckoner`
    and `setup.ai.player.random`.
16. The select's value follows the snapshot: Random for a seat whose
    personality is `RANDOM`, Reckoner for `RECKONER` and for `UNSPECIFIED`.
17. Choosing the other option calls `ChangeAI` once, with the game's id, the
    latest version, that row's seat, the chosen personality and
    `AiDifficulty.STRONG`.
18. While any room action is in hand, every such select is disabled, as the
    row's "Remove" button is.
19. A `ChangeAI` that fails shows the error toast every room action shows,
    and the select returns to the value the snapshot holds.
20. A viewer who is not the host sees no select.
21. There is no control for difficulty anywhere on the screen.

Named checks:

22. `grep -rniE "rule ?player|KindRule|NewRulePlayer|a=rule" --include=*.go
    --include=*.ts --include=*.tsx --include=justfile .` outside `gen/` and
    `node_modules/` finds nothing. The quoted word `"rule"` remains in Go
    only in the tests of criteria 12 and 13, where it is the kind refused.
23. In `docs/` outside `docs/rewrite/v2-reference/`, "rule player" and a
    simulator player written `rule` appear only in the sentence decision 3
    adds to each of two documents.
24. A second `scripts/generate` changes nothing.

## Decisions

1. **The name is Reckoner throughout, and it names a player, never a
   technique or a version. ADR.** The API's value is
   `AI_PERSONALITY_RECKONER`, the stored label is `reckoner`, the Go type is
   `ReckonerPlayer`, and the simulator's kind is `reckoner`. Reason: a
   stronger player, such as one that samples deals, is to arrive under the
   same value, so a name that says "rule" would become untrue in the API and
   in every stored seat; and one word for one thing is easier to follow than
   a screen name, an API name and a code name that differ. Rejected: `rule`
   in the API and storage (names the technique); `reckoner` on the wire with
   `rule` kept in the Go code and the simulator (two names for one player).
2. **No shim for the old simulator kind.** `rule` is an unknown kind, on the
   command line and in a record's header. Records are local files that a run
   recreates. Rejected: accepting `rule` as an alias.
3. **The documents say Reckoner everywhere, past measurements included.**
   Every line-up, table cell and command in `docs/` is rewritten with
   `reckoner`, also where it reports a run made at an earlier commit, and
   prose says "Reckoner" for "the rule player". Because a rewritten command
   no longer runs at the earlier commit it names,
   `docs/setup/ai-players-stream.md` gets one sentence at the top of
   "Measured and removed", and `docs/setup/simulator-stream.md` one sentence
   above "The first bid tables", each saying: at commits before the one that
   renamed it, the simulator wrote this kind `rule`, so a command run at
   such a commit uses that word. Rejected: leaving the old commands as they
   were, which leaves two names in the documents and no clear line between
   a command and a line-up that merely reports one.
4. **Reckoner is offered at strong only.** Medium and weak are not built, so
   a seat labelled as a weaker Reckoner would play at full strength. The
   random player keeps all three levels, since tests and stored games use
   them and its play has no strength to misstate. Rejected: accepting every
   pairing as now.
5. **The page names the player it adds.** "Add AI player" sends
   `RECKONER` and `STRONG`. The API refuses an unspecified enum value, so the
   server cannot be left to choose. The default therefore lives in two
   places: `ai.Default()` for a seat taken over, and the page's add button.
   Rejected: a server default for an unspecified personality, which breaks
   the rule that zero is never a real value on the wire.
6. **A menu on each AI row, of personality only.** "Add AI player" adds the
   default and the row's select changes it through `ChangeAI`, the layout the
   previous version had. No difficulty control is built while one level
   exists. Rejected: the name as plain text with no menu (the random player
   could not be seated from the page); a choice made before adding.
7. **"Reckoner" is not translated.** It is a name, the same in all five
   languages. "Random" is translated.
8. **A personality the API cannot name shows as Reckoner.** A stored label
   that is no longer known reaches the page as `UNSPECIFIED`, and such a seat
   is played by the default player, so the menu shows what plays.
9. **`Personalities()` returns a fixed order, the default first.** It was
   sorted by label, which would put Random first.
10. **The seat's name at the table is unchanged.** The placeholder names by
    seat number stay as they are.

## Affected

### Binding

- `proto/nommie/v1/game.proto`: add `AI_PERSONALITY_RECKONER = 2` to
  `AiPersonality`, with a comment that says only that it is the strong
  player. `AI_PERSONALITY_RANDOM` keeps the number 1. Generated code comes
  from `scripts/generate`, never by hand.
- `internal/ai`:
  - the constant `Reckoner = "reckoner"`;
  - `RulePlayer` becomes `ReckonerPlayer` and `NewRulePlayer` becomes
    `NewReckonerPlayer`; `Settings` and `DefaultSettings` keep their names;
  - `rules.go` and `rules_test.go` become `reckoner.go` and
    `reckoner_test.go` (`git mv`);
  - the registry holds `Reckoner` as
    `NewReckonerPlayer(DefaultSettings())`;
  - `Personalities`, `Offers` and `Default` as the criteria say.
- `internal/api/convert.go`: both directions of the personality conversion
  know Reckoner.
- `internal/simulator`: `KindRule` becomes `KindReckoner = "reckoner"`.
  `cmd/simulator`'s help text and the `justfile`'s example follow.
- `TestPinnedRecord` in `internal/simulator/simulator_test.go` pins the hash
  of a record whose header holds the player's name and kind, so the rename
  changes the hash though no game changes. Replace the pinned value with the
  new one in the rename's own step, before anything else changes, and check
  that the four games' scores in the record are the same as before the
  rename. This is the expected change of the pin; record the old and new
  values in Notes.
- `web/src/live/roomActions.ts`: `RoomAction` gains
  `{ kind: "changeAi"; seat: Seat; personality: AiPersonality }`, which
  calls `ChangeAI` with `AiDifficulty.STRONG`. `addAi` sends `RECKONER`.
- Messages, in all five files of `web/src/i18n/messages/`, under `setup.ai`:

  | Key | en-GB | de-DE | es-ES | fr-FR | it-IT |
  |---|---|---|---|---|---|
  | `player.label` | AI player for seat {n} | KI-Spieler für Platz {n} | Jugador IA del puesto {n} | Joueur IA de la place {n} | Giocatore IA del posto {n} |
  | `player.reckoner` | Reckoner | Reckoner | Reckoner | Reckoner | Reckoner |
  | `player.random` | Random | Zufällig | Aleatorio | Aléatoire | Casuale |

  These are the final strings; they use each file's own word for "seat".
- Must not change: how any player bids, chooses trump or plays; the engine;
  the database schema; the seat names at the table; the error codes.
- Existing tests that state the old behaviour are changed to the new, and
  are named to the test engineer:
  - `internal/ai/ai_test.go`: `TestOffersEveryListedPairing` (no longer true
    of every pairing; replace by criterion 2);
  - `web/src/game/setup.test.tsx`: "adds a random, strong AI player with the
    add button…" and "has no menu of personality or difficulty";
  - `web/src/game/roomActions.test.tsx`: the `addAi` case that carries
    `AiPersonality.RANDOM`.
- A Go test that used `ai.Default()` only to mean "some AI player" and turns
  out to depend on random play names the random player itself
  (`engine.AI{Personality: ai.Random, Difficulty: ai.Strong}`). The one to
  watch is `TestAIDueFollowsTheSeatToActThroughAGame` in
  `internal/gameservice/aidue_test.go`, which needs the AI seats to win and
  lose bids and tricks within 2,000 moves. Change such a test only if it
  fails, and record it in Notes.
- No test judges how Reckoner chooses. Tests cover legality, identical
  replay, the fallback on a fault, and which player a label seats.

### Suggested shape

- `internal/ai/player.go`:

  ```go
  // personalities lists the personalities in the order to offer them, the
  // default first.
  var personalities = [...]string{Reckoner, Random}

  // levels gives the difficulties each personality is offered at.
  var levels = map[string][]string{
      Reckoner: {Strong},
      Random:   {Strong, Medium, Weak},
  }
  ```

  `Offers` looks the personality up in `levels`; `players` stays the map
  from label to player. `playerFor` already falls back to the default's
  player and needs no change.
- `web/src/game/Setup.tsx`: `SetupSeat` gains
  `personality: AiPersonality | null`, read from the occupant. In `AiSeats`,
  each row's head holds a native `<select>` between the name and "Remove",
  with `aria-label={t("player.label", { n: each.seat })}`, controlled by the
  snapshot's value, `disabled={action !== null}`, and an `onChange` that
  runs `changeAi`. Being controlled by the snapshot gives criterion 19 with
  no extra state. Style it with a class in `Setup.module.css` built from the
  tokens the quiet button uses; check `web/src/styles/controls.module.css`
  for a select style first.
- `web/src/dev/SetupGallery.tsx`: show one AI seat of each personality.
- The rename in Go is mechanical: about 35 files, most of them tests of
  `internal/simulator` that write `rule` in player specs. Do it first, alone,
  and run the back-end tests before anything else changes.
- Documents:
  - `docs/game-room.md`: the AI seats paragraph (what the button adds, the
    menu, no difficulty control);
  - `docs/api.md`: that Reckoner is offered at strong only;
  - `docs/simulator.md`: the kind, and the example record's name
    `rule-v-random.jsonl`, which becomes `reckoner-v-random.jsonl`;
  - `docs/walkthrough.md`: the kind, and `rules.go`, now `reckoner.go`;
  - `docs/rewrite/decisions.md`: D-01's line that difficulty is chosen
    independently of personality (Reckoner is strong only until the levels
    exist), and "rule player" in D-30 and D-31;
  - `docs/rewrite/simulator-design.md`, `docs/rewrite/open-items.md`;
  - `docs/setup/ai-players-stream.md`: the rename, decision 3's sentence
    (and the sentence "The code of the probe is only at the commit…" stays),
    "What is built", points 14 and 15 as done, the first of "Points for the
    next design session" and the one on the setup screen removed;
  - `docs/setup/simulator-stream.md` (the rename and decision 3's
    sentence), `docs/setup/frontend-stream.md` (the
    line that `ChangeAI` is not called and that there is no menu), and the
    AI track's status line in `docs/setup/handover-to-claude-code.md`.
- `docs/adr/`: one record for decision 1.

## Open questions

None.

## Tasks

- [ ] Rename in `internal/ai`: type, constructor, files, comments.
- [ ] Rename the simulator's kind in `internal/simulator`, `cmd/simulator`
      and the `justfile`, with every test that writes `rule`.
- [ ] Run the back-end tests; nothing but names has changed so far, and
      only `TestPinnedRecord` fails. Update its pin as "Binding" says.
- [ ] Add the enum value to the proto and run `scripts/generate`.
- [ ] Registry: `Reckoner`, the order of `Personalities`, `Offers` by
      level, `Default`.
- [ ] API conversion in both directions.
- [ ] Front end: the `changeAi` action, `addAi` sending Reckoner, the select
      on each AI row, its style, the messages in five languages, the
      gallery.
- [ ] Tests from the acceptance criteria, by the test engineer, with the
      existing tests named under "Binding".
- [ ] Plant faults one at a time and confirm the tests catch them.
- [ ] Documents, as listed under "Suggested shape".
- [ ] The ADR for decision 1.
- [ ] Checks 22 to 24, `scripts/test backend --integration`, the front-end
      tests and `scripts/vuln`.
- [ ] Code review, and fix what it finds.

## Notes
