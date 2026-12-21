# The player guide

`/guide` (`web/src/guide/GuidePage.tsx`), reached from the brand's menu, is
the rules and a tour of the app for players. Its words are the `guide`
messages, in every language; its voice is friendly and chatty, with emojis,
as the game is meant to be.

- **Order:** the rules, then the app in the order a player meets it:
  getting a game going (the lobby, inviting, starting, AI players), the
  table, coming and going (Next Game, leaving, watching, Game Over), and the
  settings. A contents list of links to the sections heads the page; a jump
  leaves the heading clear of the sticky header.
- **The app's own names.** Where the text names a button or panel, such as
  "Create game" or "Last trick", it takes the name from that control's own
  message (`useLabels`), so the guide calls each what the screen does in
  every language and follows a rename. A new control named in the text is
  added there, not typed into the guide's messages.
- **The AI players** are listed by name from `ListAIPlayers`
  (`docs/api.md`), fetched once when the page opens, a name translated as
  the setup screen translates it. Until the list arrives, and for good if
  the call fails, the sentence and the AI panel picture are left out, with
  no toast: the rest of the page does not depend on them.
- **The pictures** (`GuidePictures.tsx`) are drawn by the table's and the
  setup screen's own components from sample data (`TablePills`,
  `SeatPlate`, `PlayingCard`, `Scoreboard`, `NextGameLink`, `AiSeats`), so
  they look as the app does in every theme. Each is `inert` and hidden from
  assistive technology, since the text beside it says what it shows. The
  hand sizes are a bar chart drawn by the page, a `role="img"` named with
  the 26 sizes; the numbers over the bars hide where the bars are too
  narrow for them.
- **Each picture's panel is as wide as the picture,** centred, and the
  chart's is as wide as its bars need with their numbers (34 rem), so
  that no panel stretches empty across a wide card.
- **The keyboard's keys** close "At the table": a panel of rows, each a
  key or keys, drawn as key caps (`<kbd>`), beside what they do: Tab to
  move, Enter or Space to press (a card chosen, then played), a bid typed
  and sent, Esc to close a menu or dialog, and almost any key to end a
  pause (`docs/game-room.md`). It is a description list, real text, not a
  picture. Where the card is narrow, each row's keys sit above its words.
- **Text** is at the body size and colour, and with the lists and
  examples fills the width of its card, inside cards of `--page-width`
  (72 rem). Worked examples are set
  apart with the accent; the suit symbols are red and black as the trump
  pill colours them.
- **What it says is kept by hand.** The names of controls follow the app,
  but what they do, the rules and the settings are described in the
  `guide` messages: a change to any of them changes those messages too, in
  all five languages.
