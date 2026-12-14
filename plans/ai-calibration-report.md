# A calibration report in the simulator

## Goal

Reckoner values a hand by giving each card a chance of winning a trick.
Nothing in the repository shows where that valuation is wrong: the one
calibration made so far was thrown away. This unit adds a lasting one, a
`worth` subcommand of the simulator. It plays a kept record's games again,
as `bids` does, and sets the chance Reckoner gives each card at the deal
against how often the card then won a trick, by hand size, by whether the
seat chose trump and by kind of card.

The report is a diagnostic. It changes nothing in how any player plays, and
it never decides what is kept: how often a card won includes what the
player chose to do with it.

## Acceptance criteria

Terms used below:

- A **sample** is one card dealt to one seat in one round, where the seat
  is held by a Reckoner. A seat held by the random player gives no sample.
- A sample **won** when its seat played the card to a trick that the seat
  won.
- A sample's **chance** is what `ai.ReckonerPlayer.DealWorth` returns for
  the card (criteria 1 to 4).
- A sample's **suit kind** is `trump` when the card is of the round's trump
  suit, `side` when the round has a trump suit and the card is of another
  suit, and `plain` when the round is played with no trumps.
- A sample's **rank kind** counts the cards of its suit that are higher
  than it and were not dealt to the same hand: `top` for none, `second` for
  one, `third` for two, `low` for three or more. With the ace and queen of
  a suit in one hand, the ace is `top` and the queen `second`.
- A sample's **length** is the number of cards of its suit dealt to the
  hand, the card included, in three bands: `1-2`, `3-4`, `5+`.

**`internal/ai`**

1. `ReckonerPlayer.DealWorth(view engine.PlayingView, chose bool)` returns,
   for a view of a seat in a round in which no card has yet been played,
   one `CardWorth` for each card of `view.Hand`, in the order of
   `view.Hand`, each with the card and a chance from 0 to 1 inclusive.
   This holds for every hand size, every trump including no trumps, both
   values of `chose`, and settings other than the defaults.
2. `DealWorth` returns an error and no values when the view has a completed
   trick, when a card has been played to the trick in progress, or when the
   viewer holds no seat.
3. `DealWorth` called twice with the same view and `chose` returns equal
   results, and does not change the view's hand.
4. Every game still plays as it did: `TestPinnedRecord` in
   `internal/simulator` passes with its hash unchanged.

**`internal/simulator`**

5. `ReplayWorth` on a record of a run returns the same `Report` that `Run`
   returned when it wrote the record, and a `WorthTable` whose `Players`
   are the run's different players in the order first named.
6. For each different player of kind `reckoner`, the counts of the table's
   cells add up to the number of cards dealt to the seats that player held
   over the run, and the cells' `Won` add up to the tricks those seats won.
   The second sum equals the sum of count times tricks over that player's
   cells in the `BidTable` that `Run` returns for the same header.
7. A different player of kind `random` has no cell. A record whose four
   players are all `random` gives a table with no cells.
8. In every cell `Count` is at least 1, `Won` is from 0 to `Count`, and
   `Given` is from 0 to `Count`.
9. Checked against the `BidTable` that `Run` returns for the same header,
   in which each cell counts seats in rounds: for each player of kind
   `reckoner` and each hand size `h`, the `Count` of the cells of
   `Cells()` with that player and hand add up to `h` times the sum of the
   bid table's counts for that player and hand; and the `Count` of those
   whose suit kind is `plain` add up to `h` times the sum of the bid
   table's counts for that player and hand with `Trump` false.
10. The table, cell for cell with `Given` compared exactly, is the same for
    1, 2 and 5 workers.
11. `ReplayWorth` refuses what `Replay` refuses, with the same errors: a
    record played under another commit, Go version or processor type,
    before any game is played; a game whose scores, winners or faults
    differ from the record; a record that `RecordReader` refuses; fewer
    than one worker. When its context is done it begins no further game and
    returns an error.
12. `WorthTable.Cells()` returns every cell with a count, in ascending order
    of player, hand, chose (false first), suit kind (`trump`, `side`,
    `plain`), rank kind (`top`, `second`, `third`, `low`) and length
    (`1-2`, `3-4`, `5+`).
13. `NewWorthTable(header, cells)` returns the table holding the cells
    given, adding together the `Count`, `Won` and `Given` of cells that
    differ in nothing else. It refuses a header that fails the checks made
    before a run, a cell whose `Player` is not an index of the run's
    different players, a `Count` below 1, a `Won` below 0 or above `Count`,
    and a `Given` below 0 or above `Count`.
14. `ParseWorthCuts` reads cuts joined by commas from `hand`, `chose`,
    `suit`, `rank` and `length`. The empty string is no cut. An unknown
    name, an empty item and a name given twice are errors, and the error
    for an unknown name lists the five names.
15. `WorthTable.Print` writes first a line saying what the columns mean,
    then a table whose columns are aligned right: `player`, a column for
    each cut in the order given, then `n`, `given`, `won` and `diff`.
    - A row is one group of one player's samples that share the value of
      every cut. `n` is the count, `given` the mean chance, `won` the share
      that won, `diff` is `won` less `given`. The three are printed to
      three decimal places, `diff` always with its sign. `diff` is worked
      out from the means before they are rounded.
    - Rows are ordered by player, then by each cut in the order given:
      `hand` ascending; `chose` as `yes` then `no`; `suit` as `trump`,
      `side`, `plain`; `rank` as `top`, `second`, `third`, `low`; `length`
      as `1-2`, `3-4`, `5+`.
    - A worked example: a group of 4 samples with chances 1, 0.5, 0.25 and
      0.25, of which 3 won, prints `4`, `0.500`, `0.750`, `+0.250`.
    - With no cut there is one row for each player that has samples.
16. `WorthPrint.Player`, when set, keeps the one player of that name;
    `Print` returns an error that lists the run's players when none is so
    named. `WorthPrint.MinHand` and `MaxHand`, when not both zero, keep the
    samples whose hand size lies from `MinHand` to `MaxHand` inclusive; the
    rows then pool those hand sizes unless `hand` is a cut. Both zero keep
    every hand size. `Print` returns an error when `MinHand` is greater
    than `MaxHand`.
17. `Run`, `Replay`, `Report`, `BidTable` and the record are unchanged: the
    existing tests of `internal/simulator` pass without a change.

**`cmd/simulator`**

18. `simulator worth RECORD` prints to standard output a line
    `<games> games; seed <seed>`, then what `WorthTable.Print` writes for
    the table `ReplayWorth` returns, and nothing to standard error. `-by`
    sets the cuts, `-player` the one player, `-hands MIN-MAX` the range of
    hand sizes, `-workers` the games played at once.
19. `-hands` takes two whole numbers joined by a hyphen, each from 2 to 13,
    the first no greater than the second; anything else is an error that
    names `-hands`. `-hands 10-13 -by chose` gives rows that pool the hand
    sizes 10 to 13.
20. These are errors, with nothing written to standard output: no record
    or more than one named; `-workers` below 1; a `-by` that
    `ParseWorthCuts` refuses, with `-by:` in the message; a `-player` that
    names no player of the record, refused before any game is played again;
    a `-player` that names a player of kind `random`, also before any
    game is played again; a record none of whose players is a Reckoner; a
    record that does not replay. Both errors about `-player` have
    `-player:` in the message, as the first has for `bids`; the wording of
    the others is free.
21. When the record's build or the program's build is modified, the line
    that marks a modified build comes first, as for `bids`. When a player
    made a faulty move in the run, the line `simulator.FaultyRun` comes
    last, as for `bids`.
22. `simulator -h` lists the usage line of `worth` beside those of the
    other commands, and `simulator worth -h` prints its own usage and
    flags.

## Decisions

1. **The chance shown is the valuation under the round's trump, scaled by
   `FollowDiscount` for a seat that did not choose trump.** That is what
   the bidding takes the hand to be worth under another seat's trump. The
   scaling by the bids made earlier (`bidScale`) is left out: it depends on
   the order of bidding, not on the card. The thrown-away calibration
   showed the same chance, so the report's figures can take the place of
   its figures in `docs/setup/ai-players-stream.md`, and a
   later fix to the scaling of a certain winner will show in the report.
   Rejected: the bare valuation for every seat, since that fault would then
   not appear; both in two columns, for a wider table to little purpose.
2. **Kinds of card are three cuts: `suit`, `rank` and `length`,** as
   defined under "Acceptance criteria". One set of length bands, `1-2`,
   `3-4`, `5+`, serves trumps and side suits. It matches the earlier
   findings on side suits (three or four; five or more) and not those on
   trumps (one to three; four or five). Rejected: `1-3`, `4-5`, `6+`, whose
   last band is thin; an exact length with a flag that pools a range, for
   one flag more and longer tables.
3. **One exported method on `ReckonerPlayer`, `DealWorth`, and nothing
   else from `internal/ai`.** The scores of each bid, trump and card stay
   unexported. It takes the view the engine gives a seat once trump is
   chosen, so the simulator hands over nothing it worked out itself except
   whether the seat chose trump, which it reads from the `TrumpChosen`
   event. Rejected: exporting the settings' meaning to the simulator so
   that it applies `FollowDiscount` itself, since the simulator sets
   fields of `ai.Settings` and knows nothing of what one means.
4. **`DealWorth` is refused once a card of the round has been played.**
   `FollowDiscount` and the seat that leads belong to the valuation at the
   deal. A calibration of the valuation during play is a different report
   and is not built.
5. **The chances are gathered only by `worth`, in a replay of its own,
   `ReplayWorth`.** A run and `bids` do no more work than before, their
   output is unchanged, and `Replay` keeps its signature. Rejected:
   gathering them in every run, which adds work to each measurement for a
   table rarely read; a table of the chances in the record, which would
   change the record's format.
6. **No margin of error is printed, only `n`.** The cards of one hand are
   not independent samples, as with the bid table.
7. **A record with no Reckoner is an error for the command, and an empty
   table for `ReplayWorth`.** The command has nothing to print; the
   function has no reason to treat no samples as a failure.
8. **The classification is the simulator's, from `engine.Card` alone.** A
   higher `Rank` beats a lower one of the same suit by the engine's own
   definition, so counting the higher cards a hand lacks implements no
   rule of play.

None of these needs a record in `docs/adr/`: each is cheap to reverse and
confined to the simulator and one method.

## Affected

### Binding

**`internal/ai/reckoner.go`** (or a new file of the package)

```go
// CardWorth is a card and the chance its holder gives it of winning a trick.
type CardWorth struct {
	Card   engine.Card
	Chance float64
}

func (p ReckonerPlayer) DealWorth(view engine.PlayingView, chose bool) ([]CardWorth, error)
```

- The chance is `table.worth` for the viewer's hand, from `tableAtDeal`
  with the view's hand size and trump, with `leading` true when the viewer
  is the seat left of the dealer, as `bids` and `trumps` compute it. For
  `chose` false it is multiplied by the player's `FollowDiscount` and
  capped at 1, as `scaled` does. `bidScale` is not applied.
- `worth` returns its values in the order of `cards.list()`; the result is
  in the order of `view.Hand`, each chance beside its own card.
- No existing function of the package changes behaviour. `bids`, `trumps`
  and `plays` stay unexported. No field is added to `Settings`.
- `internal/ai` imports nothing new that its lint rule (`depguard` in
  `.golangci.yml`) does not already allow.

**`internal/simulator`**, a new file `worth.go`

```go
type SuitKind int   // SuitTrump, SuitSide, SuitPlain, in that order
type RankKind int   // RankTop, RankSecond, RankThird, RankLow, in that order
type LengthBand int // LengthShort (1-2), LengthMedium (3-4), LengthLong (5+)

type WorthCell struct {
	Player int  // an index into the run's different players
	Hand   int  // the cards dealt to each seat in the round
	Chose  bool // the seat chose trump in the round
	Suit   SuitKind
	Rank   RankKind
	Length LengthBand
	Count  int     // samples
	Won    int     // samples that won
	Given  float64 // the sum of the samples' chances
}

type WorthTable struct {
	Players []Player
	// unexported counts
}

func NewWorthTable(h Header, cells []WorthCell) (WorthTable, error)
func (t WorthTable) Cells() []WorthCell

type WorthCut int // ByWorthHand, ByWorthChose, BySuit, ByRank, ByLength
func ParseWorthCuts(s string) ([]WorthCut, error)

type WorthPrint struct {
	Cuts             []WorthCut
	Player           string
	MinHand, MaxHand int
}
func (t WorthTable) Print(w io.Writer, o WorthPrint) error

func ReplayWorth(ctx context.Context, build Build, r *RecordReader, workers int) (Report, WorthTable, error)
```

- Each kind has a `String` method giving the word the table prints:
  `trump`, `side`, `plain`; `top`, `second`, `third`, `low`; `1-2`, `3-4`,
  `5+`. `WorthCut.String` gives the cut's name.
- The first line `Print` writes is exactly:
  `given: the mean chance Reckoner gave a card at the deal of winning a trick, scaled as its bidding scales the hand of a seat that did not choose trump; won: the share that won one.`
- A game's samples are added to the table by one goroutine in the order of
  the games' numbers, and within a game in a fixed order (round, then
  seat, then the order of the seat's hand in its view), so that `Given`, a
  sum of fractions, does not depend on the number of workers.
- The samples are read from the game as it is played, never worked out:
  the hands from `engine.ViewFor` of the state that follows the move whose
  events hold `TrumpChosen`, for each seat a Reckoner holds; the chooser
  and the trump from that event; the card that won a trick from the
  `CardPlayed` events of the trick and the `TrickWon` that ends it.
- `Run`, `Replay`, `Play`, `BidTable`, `Report` and the record's format
  keep their exported signatures and behaviour.

**`cmd/simulator/main.go`**

- `const worthUsage = "simulator worth [-by CUTS] [-player NAME] [-hands MIN-MAX] [-workers W] RECORD"`,
  listed in the main usage after `bidsUsage`, and a `worth` function
  dispatched from `run` as `bids` is.
- Like `bids`, nothing is written to standard output unless the whole
  table can be.
- The package comment gains a paragraph for `worth` beside the one for
  `bids`.

**Documents**

- `docs/simulator.md`: a section "The valuation against tricks" after
  "Bids against tricks", holding what a sample is, the kinds, the columns,
  the command with its flags and one example, and that the report is a
  diagnostic (how often a card won includes what the player chose to do).
  The paragraph that says which sections a measurement needs names it
  beside "Bids against tricks". "Measuring a change cheaply" says a record
  is read by `compare`, `bids` and `worth`.
- `docs/setup/ai-players-stream.md`, as the last step before review: the
  report built, under "What is built" and "What is left, in order"; the
  item of "Known simplifications" on unexported scores narrowed to what is
  still true; "Points for the next design session" naming the unit on the
  valuation as next, with the report's figures at hands of 10 to 13 from
  the two baseline runs of task 9. Under "Known simplifications", the
  five findings of the thrown-away calibration keep their wording and
  have their figures replaced by the report's for the nearest groups, both
  seeds, with the command that gives them; the old figures go, since the
  bands differ and nothing reproduces them. A finding the report no longer
  shows is said to be gone, not deleted silently.
- `docs/setup/handover-to-claude-code.md`: the AI players' status line and
  the date.
- `docs/setup/simulator-stream.md`: one sentence that the `worth` command
  exists.

### Suggested shape

- **`DealWorth`** in `reckoner.go` after `trumps`:

  ```go
  func (p ReckonerPlayer) DealWorth(view engine.PlayingView, chose bool) ([]CardWorth, error) {
  	me, seated := view.Viewer.Seat()
  	if !seated {
  		return nil, errors.New("the viewer holds no seat")
  	}
  	if len(view.Tricks) > 0 || len(view.Plays) > 0 {
  		return nil, errors.New("a card of the round has been played")
  	}
  	hand := cardsOf(view.Hand)
  	worth := tableAtDeal(me, hand, view.HandSize, view.Trump).worth(hand, p.set, view.Dealer.Next() == me)
  	if !chose {
  		worth = scaled(worth, p.set.FollowDiscount)
  	}
  	// worth is in the order of hand.list(); pair each with its card, then
  	// give them in the order of view.Hand.
  }
  ```

  `errors` is already allowed to the package by the lint rule.

- **Gathering, without changing `run`.** `run` in `run.go` is shared by
  `Run` and `Replay` and is typed to bid samples; its internal tests call
  it directly. `ReplayWorth` can leave it alone:
  - `timedPlay(seed, players)` keeps its signature, since internal tests
    call it (`bids_internal_test.go`, `timing_internal_test.go`) and
    criterion 17 forbids changing them. Its body moves to a new function
    that takes one more argument, a follower that may be nil, and
    `timedPlay` calls that with nil. The follower is fed the state and
    events after each move beside `roundBids`. A `roundWorth` follower holds, for the round in progress,
    each Reckoner seat's `[]CardWorth`, the chooser, the trump, the cards
    of the trick in progress by seat, and the set of cards that won.
    - On a move whose events hold `TrumpChosen`: for each seat whose
      `ai.Player` is an `ai.ReckonerPlayer` (a type assertion on the
      players given to `timedPlay`), call `DealWorth` with
      `engine.ViewFor(turn.State, engine.SeatViewer(seat))` asserted to
      `engine.PlayingView`.
    - `TrickStarted` clears the trick; `CardPlayed` notes the seat's card;
      `TrickWon` marks the winner's card as won.
    - `RoundScored` appends a sample for each card and clears the round.
  - `ReplayWorth`'s play function keeps each game's samples in a map by
    game number under a mutex; the function `run` calls for each game in
    order (the one that checks the game against the record) takes them out
    and adds them to the table once the check passes.
  - The checks of the build and of each game are the ones `Replay` makes;
    share them between the two functions, leaving the text of `Replay`'s
    errors as it is.
- **The table** mirrors `BidTable` in `bids.go`: a map from a key (the
  cell without its sums) to `{count, won int; given float64}`, `Cells`
  sorting as `BidTable.Cells` does, `Print` grouping by the cuts' values
  with `text/tabwriter` and `tabwriter.AlignRight`. `compareBool` is
  there already.
- **The rank kind** from the hand alone: the ranks above the card's are
  `engine.Ace - card.Rank` in number; subtract the cards of the suit in
  the hand with a higher rank; 0, 1, 2 map to top, second, third, and
  anything more to low.
- **The command** mirrors `bids` in `cmd/simulator/main.go`: parse the
  flags, open the record, refuse a bad `-player` from an empty table of
  the header's players before replaying, replay, write to a buffer, then
  to standard output. "No Reckoner in the record" and "the player named is
  random" are both known from the header before any game is played.
  `-hands` is parsed in `main.go` with `strings.Cut` and `strconv.Atoi`.

## Open questions

None.

## Tasks

- [ ] 1. `internal/ai`: `CardWorth` and `DealWorth`.
- [ ] 2. `internal/simulator/worth.go`: the kinds, `WorthCell`,
      `WorthTable`, `NewWorthTable`, `Cells`, `ParseWorthCuts`,
      `WorthPrint` and `Print`.
- [ ] 3. `internal/simulator`: the follower that gathers a game's samples,
      and `ReplayWorth`.
- [ ] 4. `cmd/simulator`: the `worth` command, its usage and the package
      comment.
- [ ] 5. Tests from criteria 1 to 17 by the `test-engineer` subagent, for
      `internal/ai` and `internal/simulator`. It tests that `DealWorth`
      returns chances in range for the cards given and never what a chance
      should be: no test judges how a player values or plays a hand.
- [ ] 6. Tests of criteria 18 to 22 in `cmd/simulator`, written by the
      implementation session (package `main`), in a new file
      `worth_test.go` on the pattern of `bids_test.go`.
- [ ] 7. Plant faults one at a time and confirm a test catches each: a
      `won` marked for the wrong seat's card, a rank kind off by one, a
      random seat given samples, samples added out of game order.
- [ ] 8. `docs/simulator.md`.
- [ ] 9. Run the report and record its figures. With records kept outside
      the checkout, play
      `just simulate -games 2400 -seed 1 -o ~/runs/worth-s1.jsonl a=reckoner reckoner reckoner reckoner`
      and the same with `-seed 2`, then for each
      `just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner <record>`.
      Do this before the review, on the uncommitted work: a record played
      by a modified build replays under the same modified program, as long
      as no code changes between the run and the report. Each output then
      begins with the line that marks a modified build, which is expected.
      If the review changes code afterwards, run both again.
- [ ] 10. `docs/setup/ai-players-stream.md`,
      `docs/setup/simulator-stream.md` and the handover's status line.
- [ ] 11. The `code-reviewer` subagent, then `scripts/generate --check`,
      `scripts/test backend --integration` and `scripts/vuln`.

## Notes
