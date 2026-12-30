# Characters and a leaderboard on the stats page

## Goal

Add two sections about people to the stats page at `/stats`: "Characters",
which names people for how they play, and a short leaderboard, which ranks
them by average final score. The page stays more facts than ranking, so the
leaderboard is short and comes last.

## Acceptance criteria

The terms are those of the package comment of `internal/stats/stats.go`. A
person's seat names a person, even if an AI stood in to the end. An own
round is one with no stand-in's move in that seat. A person's game is one
with more than half its rounds, so at least 14 of 26, own rounds of theirs.

A person **qualifies** with at least 5 person's games. Both sections use this.

**Who comes first in a tie**, wherever it is mentioned below: the person with
more person's games, then the one with the lower user id.

### The leaderboard, as the server works it out

1. Everyone who qualifies is ranked by their average final score over their
   person's games, highest first. A game that is not a person's game of
   theirs changes neither their average, their games nor their wins.
2. The final score is the seat's whole total, with any stand-in's rounds.
3. Each place shows the games and how many of them were won. A shared win is
   a win.
4. A place's position is one more than the number of qualifying people with
   a strictly higher average. Equal averages share a position, and the next
   position is skipped: 1, 2, 2, 4. Averages are compared exactly, not as
   rounded.
5. People with equal averages are listed by the tie rule.
6. The answer holds the first 5 people listed. A caller who qualifies and is
   not among them follows as a sixth place, with their true position.
7. The `leaderboard` message names nobody else outside the first 5, and says
   nothing of how others below them do. This is about that message alone: a
   character or a record may be held by someone at any position.
8. The answer holds how many person's games the caller has, whether or not
   they qualify, and the 5 needed.

### The characters, as the server works them out

9. With fewer than 2 qualifying people, the characters are unset. With 2 or
   more they are set, though any one of them may have no holder.
10. Only qualifying people can be a character. Their figures come from all
    their own rounds, including own rounds in games that are not person's
    games of theirs.
11. The **boldest** has the highest share of tricks bid to cards held: the
    sum of their bids over the sum of the hand sizes. The **most cautious**
    has the lowest. When every qualifying person has exactly the same share,
    neither has a holder.
12. The **zero specialist** has the most zero bids made as a share of all
    their own rounds. A zero bid that was missed does not count towards it.
    When nobody has made one, it has no holder.
13. The person **most devoted to a trump** has the largest share of their
    trump choices on one option, no trumps being an option like the suits.
    Only choices in their own rounds count, and only people with at least 20
    of them are considered. When there are none, it has no holder. A person
    whose highest share is on two options is shown with the first in this
    order: spades, hearts, clubs, diamonds, no trumps.
14. Any other tie for a character goes by the tie rule. Shares are compared
    exactly, not as rounded.
15. The characters are the same whoever asks.

### The page

16. The sections come in this order: how it plays out, records, characters,
    the AI players, the leaderboard. With no finished game neither new
    section is shown, as with the others.
17. Characters shows a tile for each character with a holder: its label, the
    figure in words, then the holder's name set apart from them, as a
    record's holder is. The viewer is shown as "You", recognised by user id
    and not by name.
18. While the characters are unset, the section holds one line saying that
    they appear once more people have finished 5 games. When they are set and
    nobody holds any, the section is left out.
19. The leaderboard is a table with a row for each place in the order sent:
    position, name, average score, and games won with the number of games, as
    "3 of 12". Its four column headings are visible at every width. The
    average always has one decimal place, so 150 shows as "150.0" in
    English. The viewer's row is named "You" and set in bold.
20. A viewer who does not qualify is told how many more games they need. With
    nobody on the board, a line says that it needs 5 games, and the viewer's
    own line still follows.
21. Every new message is in all five languages.
22. Nothing overflows or is cut off at 320 px wide, with the longest names,
    in any of the five languages. Checked in the gallery at `/dev/stats`.

## Decisions

- **Rank by average final score.** Every game has the same number of rounds,
  so scores compare; it does not reward playing more; and it settles sooner
  than a win rate. Rejected: win rate, which swings more over few games;
  totals, which rank by volume; a rating that corrects for opponents, too
  much for a short list of facts.
- **5 games to qualify, for both sections.** One rule is easy to explain, and
  a small group can reach it. It is a judgement, held in one constant.
  Rejected: a minimum in rounds for the characters, a second rule to explain
  for little gain.
- **The first 5, and the caller's own place.** Rejected: the whole list,
  which would show everyone who is last. For the same reason the server
  leaves the others out rather than the page hiding them.
- **Boldness is bids over cards held.** It is fair across hand sizes.
  Rejected: the average bid, which depends on the mix of hands; bids against
  tricks won, which mixes style with skill.
- **The zero specialist is judged over all own rounds.** That asks for both
  bidding zero often and making it, and needs no minimum of its own.
  Rejected: the success rate of zero bids, which favours bidding zero only
  on hopeless hands.
- **One devoted person, with no trumps an option.** Rejected: a winner for
  each trump, five more entries; a comparison with the group's average,
  harder to grasp.
- **20 choices for the trump character.** Only the highest bidder chooses, so
  a cautious bidder has few choices and could reach a high share by chance.
  The page does not mention the 20.
- **2 qualifying people for characters.** With one, the same person would be
  both boldest and most cautious.
- **The lower user id breaks the last tie.** Ids are given in the order people
  registered, so it stands for the longest registered with no new query.
- **Averages to one decimal place.** Whole numbers would often show two equal
  averages at different positions. The AI players' average stays whole.
- **The limits travel in the answer or stay on the server.** The page takes
  the 5 from the answer, so the two cannot drift apart. The 2 people and the
  20 choices stay on the server, and no message states them.

None of these needs a record in `docs/adr/`: each is cheap to change.

## Affected

### Binding

- `proto/nommie/v1/stats.proto`: two new fields of `GetStatsResponse`, and
  their messages. Existing fields do not change.

  ```proto
    // Unset until enough people have finished enough games.
    StatsCharacters characters = 14;
    StatsLeaderboard leaderboard = 15;

  // StatsCharacters names people for how they play, not how well. One nobody
  // holds is unset.
  message StatsCharacters {
    // Tricks bid, of the cards held: the highest share and the lowest.
    StatsCharacter boldest = 1;
    StatsCharacter most_cautious = 2;
    // Zero bids made, of all their rounds.
    StatsCharacter zero_specialist = 3;
    // Choices of one trump, of all their choices.
    StatsCharacter trump_devotee = 4;
  }

  message StatsCharacter {
    int64 user_id = 1;
    string display_name = 2;
    Tally share = 3;
    // Set for the trump devotee alone.
    Trump trump = 4;
  }

  // StatsLeaderboard ranks people by their average final score.
  message StatsLeaderboard {
    // The first places, then the caller's own if it is below them. Nobody
    // else below them is named.
    repeated StatsPlace places = 1;
    // How many games of their own a person needs to be listed.
    int32 games_needed = 2;
    // How many the caller has.
    int32 caller_games = 3;
  }

  message StatsPlace {
    // Shared by equal averages.
    int32 position = 1;
    int64 user_id = 2;
    string display_name = 3;
    Mean score = 4;
    // Of the same games as the score.
    Tally won = 5;
  }
  ```

- `leaderboard` is always set, also with no finished game.
- Every existing figure stays as it is.
- No change to the database, its queries or `internal/storage`.
- `internal/stats` stays pure.

### Suggested shape

- `internal/stats/stats.go` holds the existing figures. A new
  `internal/stats/people.go` could hold the new ones:
  - `Stats` gains `Characters *Characters` and `Leaderboard Leaderboard`.
  - `computation` gains a map from `engine.PlayerID` to a person's totals:
    name, games, won, points, own rounds, tricks bid, cards held, zero bids
    made, and choices by trump.
  - `ownRounds` adds each own round to them; `game` adds the points and the
    win once it knows that the game is a person's game.
  - `Compute` ends by sorting the qualifying people, by the tie rule last.
    A map has no order in Go, so nothing may depend on ranging over it.
  - Fractions compare exactly by cross-multiplying: a/b > c/d when
    a×d > c×b, with b and d positive.
  - Constants: `neededGames = 5`, `neededChoices = 20`, `neededPeople = 2`,
    `topPlaces = 5`.
- The package comment gains the meaning of "qualifies".
- `internal/api/stats.go` translates both, beside `recordToWire`.
- `web/src/stats/StatsPage.tsx` gains `Characters` and `Leaderboard`,
  built from the existing `Section` and `Tile`, with `TrumpName` for the
  trump. `Tile` needs no change. The table can take the look of `.table`,
  whose first column is 40% wide and must be narrower here.
- The average to one decimal place needs a function of its own in
  `web/src/stats/statsModel.ts`, shown with `format.number` so that each
  language has its decimal mark. It drops a trailing zero unless given
  `minimumFractionDigits: 1`. `meanOf` rounds to a whole number.
- The tiles' symbols, in the style of `symbol` and not `star`: 🦁 boldest,
  🐢 most cautious, 🥚 zero specialist, 💘 most devoted to a trump.
- `web/src/test/stats.ts`: `someStats`, `noStats` and `sparseStats` gain the
  new fields. In `someStats` the caller is outside the first 5.
  `web/src/dev/StatsGallery.tsx` gains long names in both sections, a caller
  who does not qualify, and an empty board.
- `web/src/i18n/messages/*.json`: suggested English, under `stats`:
  - `characters.title`: "Characters"
  - `characters.boldest`: "Boldest bidder"
  - `characters.mostCautious`: "Most cautious bidder"
  - `characters.zeroSpecialist`: "Zero specialist"
  - `characters.trumpDevotee`: "Most devoted to a trump"
  - `characters.bids`: "Bids {value}% of cards held", for the first two
  - `characters.zeros`: "Zero bid and made in {value}% of rounds"
  - `characters.trump`: "{value}% of trump choices", after the trump's name
  - None of the figures has a subject, so one wording serves both a name and
    "You". The translations keep to that.
  - `characters.waiting`: "Characters appear once more people have finished
    {games} games each. Who’ll be the bold one? 🎭"
  - `leaderboard.title`: "Leaderboard"
  - `leaderboard.note`: "Ranked by average score, from {games} games up.
    Games an AI player mostly played for you don’t count."
  - `leaderboard.position`: "Place"; `leaderboard.player`: "Player";
    `leaderboard.score`: "Average"; `leaderboard.won`: "Won"
  - `leaderboard.wins`: "{count, number} of {games, number}"
  - `leaderboard.empty`: "Nobody has finished {games} games yet. The top spot
    is wide open! 🏆"
  - `leaderboard.more`: "{count, plural, one {# more game} other {# more
    games}} and you’ll be on the board." It is shown to anyone who does not
    qualify, so it must not promise a place in the first 5; the caller's own
    row makes it true.

## Open questions

None.

## Tasks

- [ ] Change `stats.proto` and run `scripts/generate`.
- [ ] Work out the figures in `internal/stats` and translate them in
      `internal/api/stats.go`.
- [ ] Add the two sections, the messages in five languages, the fixtures and
      the gallery's situations.
- [ ] Have the test engineer write the tests, under "What earns a test" in
      `docs/testing.md`. Suggested: in `internal/stats`, one worked example
      of the leaderboard with a shared position, one of the characters, and
      criterion 7 in full, as it is privacy; in `internal/api`, one that both
      reach the wire; on the page, one for each section and one of a viewer
      who does not qualify.
- [ ] Plant faults in what criterion 7 covers and see the tests catch them.
- [ ] Look at `/dev/stats` at every width and in every language.
- [ ] Remove "Characters and a leaderboard on the stats page" from
      `docs/open-work.md`.
- [ ] Run `scripts/lint` and `scripts/test` for the areas touched, request
      the `code-reviewer`, then run `scripts/vuln` and
      `scripts/generate --check`.

## Notes
