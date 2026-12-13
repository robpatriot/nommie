# Record the moves an AI made for a human who had left

## Goal

A human who leaves a started game keeps their seat, and an AI plays it
until they take it back. This plan calls that AI the **stand-in**, and a
bid, a choice of trump or a card it plays for the seat a **stand-in move**.

The stored game does not say which moves were stand-in moves: a bid and a
play record the seat, and the seat's row holds only who is in it now. Once a
human has returned, nothing shows that they were ever away. This unit stores
that fact as it happens, because it cannot be recovered afterwards.

Nothing reads the new rows yet. The unit only writes them.

## Acceptance criteria

"The game's stand-in rows" means its rows in the three new tables named
under Binding. Each criterion is shown by reading those tables with SQL
after changes made through `storage.Save`, unless it says otherwise.

1. **A stand-in's bid is recorded.** After a save of a bid made while the
   bidding seat is held by a stand-in, `stand_in_bids` holds one row with
   the game, the round and the seat of that bid.
2. **A stand-in's card is recorded.** After a save of a card played while
   the playing seat is held by a stand-in, `stand_in_plays` holds one row
   with the game, the round, the trick and the seat of that play.
3. **A stand-in's choice of trump is recorded.** After a save of a choice of
   trump made while the choosing seat is held by a stand-in,
   `stand_in_trumps` holds one row with the game, the round and the seat
   that chose.
4. **No other move is recorded.** A move by a human adds no stand-in row. A
   move by an AI the host added before the game started adds none either. A
   whole game played to its end in which nobody leaves has no stand-in rows.
5. **A return stops the recording and keeps what was recorded.** After a
   human takes their seat back, their own moves add no stand-in rows, and
   the rows written while they were away are still there, unchanged.
6. **Each seat is recorded on its own.** With two humans away at once, the
   stand-in moves of each seat are recorded under that seat. When one of
   them returns and the other stays away, recording stops for the first
   seat only.
7. **The rows are exactly the stand-in moves.** For a game played to its end
   over a few fixed seeds, with humans leaving and returning at points the
   test chooses (in bidding, in trump selection and in the middle of a
   trick among them), the game's stand-in rows are exactly the moves that
   were made while the moving seat was held by a stand-in: none missing and
   none extra, in each of the three tables. The test keeps its own record
   from the state before each move, in which a seat is held by a stand-in
   when its occupant is an `engine.AI` whose `Original.Player` is not zero.
8. **The loader does not read them.** A game with stand-in rows loads
   (`storage.Load`) as the same game after every stand-in row of it has
   been deleted with SQL.
9. **The database refuses a row with no move.** An insert into
   `stand_in_bids` for a game, round and seat with no row in `bids` is
   refused with a foreign key violation (code 23503). The same holds for
   `stand_in_plays` against `plays`, and for `stand_in_trumps` naming a
   round with no row in `rounds`. A second row for the same bid, the same
   play or the same round is refused with a unique violation (23505).
10. **Deleting a game deletes its stand-in rows.** After
    `storage.DeleteGame` of a game that has rows in all three tables, none
    remain for it, and the stand-in rows of another game are untouched.
11. **It holds through the game service.** In a game made and started
    through `gameservice.Service`, a human leaves with `ChangeTable`
    (`engine.Leave`), and the stand-in's next move is made with `AIMove`.
    That move has its stand-in row, committed. After the human returns with
    `ChangeTable` (`engine.TakeSeatBack`) and moves with `Move`, that move
    has none.
12. **A change that fails stores no stand-in row.** The existing check in
    `internal/gameservice/failure_test.go` that a failed change leaves
    every stored row as it was also covers the three new tables.
13. **Generated code is current.** A second run of `scripts/generate`
    changes nothing.

## Decisions

None of these is marked ADR: no record is to be written for this unit.

1. **The fact is stored now, though nothing reads it.** A leave followed by
   a return leaves no trace in the stored game, so games played before the
   fact is stored could never be given it. Likely readers are the history
   page and any later statistics. Rejected: waiting until a reader exists,
   which loses the fact for every game played in the meantime.
2. **Tables of their own, not a column on `bids` and `plays`.** Leaving a
   started game is rare. A flag would be false on nearly every row of the
   two tables with the most rows. A table that gains a row only when a
   stand-in moves holds the same fact and leaves the common case untouched.
   Rejected: a boolean column on each move.
3. **A row for each stand-in move, not a row for each absence.** A row for
   an absence must say where in the game it began and ended, and each way
   of saying so fails:
   - by time: two changes can carry the same instant, and two server
     processes need not agree on the time, so a move cannot be ordered
     safely against a leave;
   - by the game's version: moves do not store a version, so every move
     would need a new column;
   - by position in the game (round, trick, place in the trick): a reader
     would have to know the order of bids, trump and plays to compare,
     which puts a rule of the game into queries.
   A row for each move needs no interpretation: a join answers exactly. A
   long absence writes some tens of rows, which is nothing at this rarity.
4. **Each row names the seat and no user.** The seat is what identifies the
   move: a bid is unique by game, round and seat, and a play by game,
   round, trick and seat. Once a game has started a seat stays its
   human's, and the seat's row in `game_seats` keeps that human's id while
   the stand-in plays, so the seat answers "for whom", for any number of
   humans away. Rejected: a user id on each row. It would repeat what the
   seat's row says, and two copies can disagree. If a seat can one day pass
   to another person, that change adds the column and fills it from
   `game_seats` before any seat has changed hands.
5. **The choice of trump is recorded too, with its seat.** A human can
   return between their stand-in's winning bid and the choice of trump, or
   leave between their own bid and it, so the bid's row does not settle who
   chose. The row carries the seat that chose, as the engine's
   `TrumpChosen` event states it: working out the chooser from the bids
   would apply a rule of the game in a query.
6. **Storage takes the fact from the state before the change.** `Save`
   already takes a move's round, trick and position from that state. Who
   held the moving seat is state too: the seat's occupant there is an
   `engine.AI` with an `Original`. A leave and a move are separate
   changes, so the seating before a move is the seating at the move.
   Rejected: a field on the engine's `BidMade`, `TrumpChosen` and
   `CardPlayed` events. Who sits where is not part of what happened in a
   move, and the engine needs no change.
7. **Only a stand-in's moves are recorded.** A move by an AI the host added
   writes no row: that seat's row already says an AI holds it, and it
   cannot change hands after the start.
8. **Nothing reads the rows.** The loader, the engine, the API and the page
   are unchanged. The engine replays a game by seat and needs nothing more.

## Affected

### Binding

- **The schema**, `internal/storage/migrations/0001_initial.sql`, edited in
  place. Three new tables, with these names and columns and no others:
  - `stand_in_bids (game_id, round, seat)`: primary key all three, and a
    foreign key on all three to `bids (game_id, round, seat)`, deleted with
    the bid.
  - `stand_in_plays (game_id, round, trick, seat)`: primary key all four,
    and a foreign key on all four to `plays (game_id, round, trick, seat)`,
    deleted with the play.
  - `stand_in_trumps (game_id, round, seat)`: primary key
    `(game_id, round)`, and a foreign key on it to
    `rounds (game_id, number)`, deleted with the round. `seat` is checked
    to be between 0 and 3.
  - The statement that undoes the schema drops the three tables.
  - `bids`, `plays`, `rounds` and every other existing table keep their
    columns and constraints as they are.
- **`storage.Save`** writes the stand-in row in the transaction of the move
  it marks, after the row of the move. Its signature does not change. A
  move by a human or by an AI the host added sends no additional query.
- **Queries** are written in `internal/storage/queries/play.sql` and the
  code in `internal/storage/db` is generated by `scripts/generate`, never
  edited by hand.
- **Must not change:** `internal/engine` (its events, states and actions);
  `storage.Load` and the batch in `internal/storage/fetch.go`; the
  protobuf API and everything under `web/`; `internal/gameservice` and
  `internal/aiturns` other than their tests.
- **Documents** change as the tasks list. Permanent documents and code
  comments cite no decision and no open item.

### Suggested shape

The schema, placed after `plays`:

```sql
-- A move an AI made for a human who had left the game and kept their
-- seat. A row is written with the move and never changed: a human's move
-- has none, and nor has a move of an AI the host added. The human is the
-- one on the seat's row. Nothing here is read to load a game.
CREATE TABLE stand_in_bids (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    seat    smallint NOT NULL,
    PRIMARY KEY (game_id, round, seat),
    FOREIGN KEY (game_id, round, seat)
        REFERENCES bids (game_id, round, seat) ON DELETE CASCADE
);

CREATE TABLE stand_in_plays (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    trick   smallint NOT NULL,
    seat    smallint NOT NULL,
    PRIMARY KEY (game_id, round, trick, seat),
    FOREIGN KEY (game_id, round, trick, seat)
        REFERENCES plays (game_id, round, trick, seat) ON DELETE CASCADE
);

-- The seat is the one the engine states chose the trump.
CREATE TABLE stand_in_trumps (
    game_id bigint   NOT NULL,
    round   smallint NOT NULL,
    seat    smallint NOT NULL CHECK (seat BETWEEN 0 AND 3),
    PRIMARY KEY (game_id, round),
    FOREIGN KEY (game_id, round)
        REFERENCES rounds (game_id, number) ON DELETE CASCADE
);
```

Queries in `internal/storage/queries/play.sql`: `InsertStandInBid`,
`InsertStandInPlay` and `InsertStandInTrump`, each a plain insert.

In `internal/storage/save.go`, a method on `writer`:

```go
// standIn reports whether seat was held, before the change, by an AI
// playing for a human who had left.
func (w *writer) standIn(seat engine.Seat) bool {
	game, ok := started(w.before)
	if !ok {
		return false
	}
	ai, ok := game.Seats[seat].(engine.AI)
	return ok && ai.Original.Player != 0
}
```

The `BidMade` and `CardPlayed` cases of `writer.write` insert the move as
now and then, if `w.standIn(e.Seat)`, the stand-in row with the same round,
trick and seat. `writeTrump` does the same after `SetTrump` has succeeded,
with `e.Seat`.

Tests, by the test engineer from the acceptance criteria:

- Criteria 1 to 10 in new files in `internal/storage` (package
  `storage_test`, integration). The helpers in
  `internal/storage/helpers_test.go` start a table and apply actions;
  `engine.Leave{StandIn: ...}` and `engine.TakeSeatBack{}` go through the
  same path. `requireRefused` in `constraints_test.go` shows a refused
  insert.
- Criterion 11 in a new file in `internal/gameservice`.
- Criterion 12 by adding the three tables to `storedRows` in
  `internal/gameservice/failure_test.go`. That is a change to an existing
  test, so the file is named to the test engineer.
- `gameTables` in `internal/storage/versions_test.go` is left alone: its
  test requires rows in every table it lists, and its games have no
  stand-in. Criterion 10 has a test of its own.

## Open questions

None.

## Tasks

- [ ] Add the three tables to
      `internal/storage/migrations/0001_initial.sql`, and to the statement
      that drops the tables.
- [ ] Add the three insert queries to `internal/storage/queries/play.sql`
      and run `scripts/generate`.
- [ ] Write the stand-in rows from `storage.Save`.
- [ ] Have the test engineer write the tests of criteria 1 to 12, naming
      `internal/gameservice/failure_test.go` to it for criterion 12. Check
      its diff, then plant faults one at a time and confirm the tests catch
      them: no row written, a row written for every AI's move, a row
      written for a human's move, the wrong seat on the trump's row.
- [ ] `docs/architecture.md`, under "Storage holds facts": add that a move
      an AI made for a human who had left is marked in a table of its own,
      and that the loader does not read it.
- [ ] `docs/rewrite/open-items.md`: delete the item on recording when an AI
      played a seat for a human, and correct the status line (the count of
      items, the list of smaller points and the date).
- [ ] `docs/rewrite/decisions.md`, under "Leaving, rejoining and
      watching": remove the line that begins "**Open:**" and points at that
      item, and write nothing in its place. `open-items.md` asks for a
      decided item's outcome to be recorded in `decisions.md`, but that
      file keeps only what is not yet built, and this unit builds the
      outcome: the schema's comments and `docs/architecture.md` state it.
- [ ] `docs/setup/backend-stream.md`: remove the entry under "Not yet
      placed", and the heading with it, since it is the only entry. Add
      nothing: that file holds what is left to do.
- [ ] `docs/setup/handover-to-claude-code.md`: its date, and the back end's
      status line only if this unit changes what it says.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch, and fix what it finds.
- [ ] Run a second `scripts/generate` and confirm it changes nothing, then
      `scripts/test backend --integration` and `scripts/vuln`.

## Notes
