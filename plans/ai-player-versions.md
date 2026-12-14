# Versions of AI players, shown to players

## Goal

Each AI personality has a version, major.minor, that players see, so that
they can tell when an AI player differs from the one they last played. The
current version of each personality is in the code. A seat keeps a copy,
stamped when the seat is filled and again when the game starts. The setup
page and the scores panel show it.

With it, a game no longer starts while a seat holds an AI player the server
does not offer: until now such a seat was played by the default player
without a word, which changed the host's choice silently.

Nothing in how any player bids, chooses trump or plays changes, so no
version is raised: every personality starts at 1.0.

## Acceptance criteria

The AI package (`internal/ai`):

1. Every personality that `ai.Personalities()` returns has a version, and
   that version is 1.0.
2. Asking for the version of a personality that does not exist reports
   that there is none.
3. `ai.Default()` returns the default player carrying its personality's
   current version.

The game service (`internal/gameservice`), through `ChangeTable`:

4. After `AddAI`, the seat's AI carries the current version of its
   personality, whatever version the action carried (none, or any other).
5. After `ChangeAI`, the seat's AI carries the current version of the new
   personality, whatever version the action carried.
6. After a human leaves a started game, the AI that plays the seat carries
   the current version of the default personality.
7. After `StartGame` succeeds, every AI seat of the started game carries
   the current version of its personality, including a seat whose stored
   version differed before the start. To show it, a test saves a pregame
   whose AI seat carries version 7.3 through storage, then starts the
   game.
8. `StartGame` is refused with `gameservice.AINotOfferedError` when one
   seat or more holds an AI whose personality and difficulty `ai.Offers`
   rejects. The error names no seat. The game stays in the pregame with
   nothing stored: its seats, each seat's AI version included, and the
   game's own version number (the one every action carries) are as
   before.
9. The refusals the engine already makes come first: a caller who is not
   the host gets `engine.NotHostError`, and a game with a free seat or a
   human not ready gets `engine.CannotStartError`, even when a seat holds
   an AI that is not offered.
10. A started game with a seat whose personality is not offered still
    plays: the AI turn is taken as before. (Existing behaviour, to keep.)

Storage (`internal/storage`):

11. A game saved with an AI seat and loaded again gives the same
    `engine.AI`, version included, in the pregame and in a started game,
    for an AI the host added and for one standing in for a human.
12. The schema refuses a seat row with a personality and no version, a
    version and no personality, only one of the two version numbers, a
    major below 1, or a minor below 0.
13. When a human takes back a seat an AI was playing, the seat's row holds
    no version.

The engine (`internal/engine`):

14. `StartGame` copies the version it carries for each seat onto that
    seat's AI and changes nothing else of the seat (personality,
    difficulty). The version carried for a seat a human holds is ignored.
15. `ChangeAI` with the labels and version the seat already has changes
    nothing and gives no event; with the same personality and difficulty
    and another version it changes the seat and gives `AIChanged`.

The API (`internal/api`, `proto/nommie/v1`):

16. A snapshot's `AiPlayer` carries the seat's version, in the pregame and
    in a started game, in every phase and in a finished game.
17. A pregame snapshot lists in `unoffered_ai_seats` each seat that holds
    an AI `ai.Offers` rejects, and no other seat.
18. `StartGame` refused under criterion 8 reaches the client as
    `ERROR_CODE_AI_NOT_OFFERED`, with no parameter.
19. `AddAIRequest` and `ChangeAIRequest` have no field for a version.

The front end (`web/src`):

20. On the setup page, the seat list shows under each AI seat's name its
    personality's name and its version, as "Reckoner 1.0", to the host and
    to everyone else alike. A human's seat and a free seat show no such
    line.
21. A version with a minor of 10 shows as "1.10".
22. On the setup page, a seat listed in `unoffered_ai_seats` shows "No
    longer available" in place of the personality and version. While any
    seat is listed, the host's "Start game" is disabled and the status
    line says that an AI player is no longer available; for anyone but the
    host the status line says the same. A free seat or a human not ready
    still takes precedence in the status line.
23. In the host's AI menu, a seat listed in `unoffered_ai_seats` shows a
    disabled, selected option "No longer available", whether or not the
    page can name its personality; no other seat has that option.
    Choosing Reckoner or Random there changes the seat as before, at the
    strong difficulty, also when the choice is the personality the seat
    already had.
24. The scores panel shows under each AI seat's name its personality's
    name and its version, at the table and on the Game Over page. A seat an
    AI plays for a human who left shows it too. A human's seat shows no
    such line, and neither does an AI seat whose personality the page
    cannot name.
25. The seat plates, the last trick, the round history, the Game Over
    page's player cards, the abandoned game's page and the lobby's lists
    show no version.
26. `ERROR_CODE_AI_NOT_OFFERED` has a message in each of the five
    languages.

Checks:

27. `scripts/generate` run twice leaves no change after the second run.
28. The simulator's pinned record is unchanged (`TestPinnedRecord` passes
    with its hash untouched).

## Decisions

1. **The form is major.minor**, two whole numbers that each count up. 2.10
   follows 2.9. A major change raises the first and sets the second to 0.
   Every personality starts at 1.0, since no player has yet seen a
   version.

2. **The current version is in the code, one for each personality, and a
   seat keeps a copy.** ADR. `internal/ai` holds the versions; difficulty
   has none of its own, since it is a setting of the same player.
   `game_seats` gains `ai_version_major` and `ai_version_minor`, nullable
   `smallint`, set exactly when the personality is. Two integers, because
   text sorts 1.10 before 1.9 and one number makes 2.10 equal 2.1.
   Rejected: a table of versions in the database, a second copy to keep in
   step with every deployment; a separate table of AI seats, since "a seat
   is an AI exactly when it has an AI row" cannot be a `CHECK` and every
   read and write of the seats would touch two tables. No history is kept
   apart from the seats: finished games keep their seat rows.

3. **The game service stamps the version onto the action; the engine
   carries it as a label.** The engine never looks a version up, as it
   never interprets a personality. `AddAI` and `ChangeAI` have their AI's
   version overwritten by the service; `Leave` gets `ai.Default()`, which
   carries one; `StartGame` gains the version for each seat, which the
   engine copies onto the AI seats as it starts the game. Rejected: the
   service rewriting the seats in the state before the engine applies the
   action, which would be the one change to a table that is not an action.

4. **A seat is stamped when it is filled or changed, and again when the
   game starts.** A deployment while a game waits in the pregame then does
   not leave the label stale. A deployment during play leaves it stale for
   the rest of that game; that is accepted.

5. **A stored version is read as it is.** Nothing checks it against the
   code: it says what the seat was stamped with. The schema checks only
   that it is whole (both numbers with the personality, major at least 1,
   minor at least 0), so a forgotten stamp fails loudly.

6. **A game does not start while a seat holds an AI player that is not
   offered.** The test is `ai.Offers`, the one `AddAI` and `ChangeAI`
   already use. The host changes or removes the seat and starts again.
   Rejected: starting anyway and stamping the default player's version,
   which pairs one player's name with another's number; starting anyway
   and keeping the old version, which still has the default player play in
   place of the one chosen. A game already started is different: it cannot
   stop, so the default player plays such a seat, as now.

7. **The refusal has its own error code**, `ERROR_CODE_AI_NOT_OFFERED`,
   not `CANNOT_START`, whose message speaks of free seats and readiness,
   and not `VALIDATION_ERROR`, since the request held nothing wrong. It
   names no seat: the pregame snapshot lists every seat that is not
   offered, so the page marks them all before the host starts, and the
   snapshot is the one source of which they are. Rejected: naming the
   lowest such seat in the error, which is arbitrary when there are
   several and would have a host find them one start at a time.

8. **Players see the version in two places.** On the setup page in the
   seat list, which everyone sees; not in the host's AI menu, which only
   the host sees and whose options are players that could be chosen, for
   which the page has no version. At the table and on Game Over in the
   scores panel, as a second line under the name, so the name and the
   points stay aligned. Not on the seat plates, which are too tight, and
   not through `PlayerName`, which every place that names a seat shares.
   Game Over shows it once, through the scores panel it already holds, and
   not again in its player cards. The lobby's lists do not show it.

9. **The personality is shown with the version.** At the table an AI
   seat's name is a placeholder and nothing names its personality, so a
   bare number would mean nothing.

10. **No test checks that a version was raised** when play changes. Which
    number to raise is asked at the design of each unit that changes play.

## Affected

### Binding

- `internal/storage/migrations/0001_initial.sql`: edited in place. The two
  columns and their checks on `game_seats`, as decision 2 and criterion 12
  say.
- `internal/storage/queries/games.sql`: `ListSeats` and `InsertSeat` read
  and write the two columns. `ListLobbyGames` and `ListFinishedGames` (the
  queries that feed the lobby's lists) do not.
- `internal/engine`: a version type of two whole numbers; `AI` gains it as
  a field; `StartGame` gains the version for each seat. The engine stays
  pure and imports nothing new.
- `internal/ai`: the version of each personality, a way to ask for one
  that reports an unknown personality, and `Default()` carrying its
  version. `Offers`, `Personalities` and how any player plays are
  unchanged.
- `internal/gameservice`: `ChangeTable` stamps as decision 3 says and
  refuses a start as decision 6 says, with a new error type
  `AINotOfferedError`, which holds nothing.
- `proto/nommie/v1/game.proto`: a message `AiVersion` with `int32 major =
  1` and `int32 minor = 2`; `AiPlayer` gains `AiVersion version = 4`;
  `PregameState` gains `repeated Seat unoffered_ai_seats = 8`, described
  with `free_seats` and `not_ready_seats` as something that stops the
  game from starting. A minor of 0 is a real value inside a message that
  is always whole, so neither number is marked optional.
- `proto/nommie/v1/error.proto`: `ERROR_CODE_AI_NOT_OFFERED = 29`, with
  no parameter.
- `web/src/i18n/messages/*.json`, all five: the new error's message, the
  words for "No longer available", the status line's new case, and the
  personalities' names where the scores panel and the seat list read
  them. English wording: "An AI player at this table is no longer
  available. Choose another for each seat marked." for the error; "An AI player
  is no longer available" for the status line.
- Must not change: the lobby stream and its change detection
  (`internal/lobbystream`), the simulator and its records, the lobby and
  finished-games queries, `PlayerName`, and the play of every AI player.

### Suggested shape

- Engine: `type AIVersion struct{ Major, Minor int }` in
  `internal/engine/pregame.go`; `AI.Version AIVersion`;
  `StartGame struct{ Versions [Seats]AIVersion }`. In the `StartGame`
  case, after `startBlock`, copy `pregame.Seats`, and for each seat that
  holds an `AI` set its `Version` from the action.
- AI package, in `player.go`: `var versions = map[string]engine.AIVersion`
  beside `players` and `levels`; `func Version(personality string)
  (engine.AIVersion, bool)`; `Default()` built with it.
- Game service: in the switch of `ChangeTable`, `AddAI` and `ChangeAI`
  set `a.AI.Version` after `offered` passes and assign the action back,
  as `Leave` does now. For `StartGame`: if the state is an
  `engine.Pregame`, fill `Versions` from each AI seat's personality (a
  personality with no version leaves zero), apply with the engine, and
  only if the engine accepted, run `offered` over the AI seats of the
  pregame as it was before the action and refuse with
  `AINotOfferedError` if any fails. Doing the check after the engine keeps criterion 9 without repeating the
  engine's rules.
- Storage, `convert.go`: `seatRow` writes the two columns as `pgtype.Int2`
  valid for an AI; `occupantOf` reads them.
- API: `occupantToWire` sets `Version`; the pregame snapshot fills
  `UnofferedAiSeats` by `ai.Offers` over the view's seats (the package
  already imports `internal/ai`); `gameerror.go` maps
  `AINotOfferedError` beside `UnknownAIError`.
- Front end:
  - one small component, for example `web/src/table/AiLabel.tsx`, that
    takes an `AiPlayer` and renders the muted line, or nothing for a
    personality it cannot name; one function that formats a version as
    `major.minor`.
  - `SeatView` in `web/src/table/tableModel.ts` gains the seat's
    `AiPlayer` or null, read from `game.seats` in `seatViews`;
    `Scoreboard.tsx` renders the line under `PlayerName` inside the row's
    header cell.
  - `Setup.tsx`: `SetupSeat` gains the seat's `AiPlayer` and whether it
    is unoffered; the seat list renders the line or "No longer
    available"; `StatusLine` and `canStart` take
    `pregame.unofferedAiSeats` into account; the menu gains the disabled
    option and loses the fall-back to Reckoner, with its comment.
  - the personalities' names move from `setup.ai.player` to a place both
    pages read, or are read from there by both.
- Documents, in the same change:
  - `docs/api.md`: the "Names" and "AI players offered" entries (the
    version on `AiPlayer`, the unoffered seats, the new refusal).
  - `docs/game-room.md`: the seating and AI seats entries, and the scores
    panel where it is described.
  - `docs/ai-turns.md`, if it says what plays a seat with an unknown
    personality.
  - `docs/rewrite/decisions.md`, wherever it says that an unknown
    personality is played as the default without limiting that to a
    started game.
  - `docs/setup/ai-players-stream.md`: "Versions shown to players" says
    what was built, the two points for the versions under "Points for
    the next design session" are removed, and the list under "What is
    left, in order" marks this unit done.
  - `docs/setup/handover-to-claude-code.md`: the AI players' status
    line, and "The order of work from here" where it names this unit.

## Open questions

None.

## Tasks

- [ ] Schema: the two columns and their checks; the two queries;
      `scripts/generate`.
- [ ] Engine: the version type, the field on `AI`, `StartGame` carrying
      versions and copying them.
- [ ] AI package: the versions, the lookup, `Default()`.
- [ ] Storage: write and read the version.
- [ ] Game service: stamp on add, change and start; refuse a start with
      an unoffered seat; the new error type.
- [ ] Proto: `AiVersion`, the field on `AiPlayer`, `unoffered_ai_seats`,
      the error code; `scripts/generate`.
- [ ] API: the version and the unoffered seats in snapshots; the error's
      mapping.
- [ ] Front end: the line in the scores panel; the line, the unavailable
      state, the status line and the start button on the setup page; the
      menu's unavailable option; messages in five languages.
- [ ] Update the galleries (`web/src/dev/SetupGallery.tsx`,
      `web/src/dev/TableGallery.tsx`) so that their AI seats carry a
      version, and the setup gallery shows an unavailable seat.
- [ ] Existing tests that these changes break, fixed by the
      implementation session where they are fixtures or helpers:
      - `internal/storage/helpers_test.go`: the AI fixtures (`cautious`,
        `reckless`, `standIn`) carry version 1.0, and the helper that
        starts a game passes each AI seat's own version in `StartGame`,
        so that the schema's checks accept what the storage tests save.
        Their personalities are made up and stay so: storage does not
        consult the AI package. Any other storage test that saves an AI
        seat it builds itself gets a version the same way.
      - any other existing test that fails only because an `engine.AI`
        or a seat row now has a version is brought into line without
        changing what it shows.
- [ ] Tests from the acceptance criteria, by the test engineer. Name to
      it, as a test to change, the case in
      `web/src/game/aiSeatMenu.test.tsx` that expects a seat with an
      unspecified personality to show as Reckoner: criterion 23 replaces
      that behaviour.
- [ ] Documents, as listed under "Suggested shape".
- [ ] The decision record for decision 2.
- [ ] `scripts/generate` twice, `scripts/vuln`, the code review.

## Notes
