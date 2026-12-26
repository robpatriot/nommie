# The lobby

The page at `/`: the games the person is in, those they may join and those
they may watch, live while it shows, and the games they finished most
recently. The code is in `web/src/lobby`. What the server sends is in
`docs/live-updates.md` ("The lobby stream"); how the page holds the stream
is in `docs/live-state.md`; the finished games are in `docs/history.md`.

## The page

- **From the top:** the hero; the search box; the panel "My games" across
  the full width, its cards side by side where they fit; then "Games to
  join" and "Games to watch", side by side where both fit and stacked
  where not; last, "Recently finished" across the full width. Every panel
  always shows, each a section named by its heading, holding its games in
  the order the server sent them.
- **The hero** has the kicker, the title and the description, three stat
  cards and "Create game". It shares the setup screen's look
  (`web/src/styles/hero.module.css`). The page is at most
  `--page-width` wide. The stat cards are as many across as their
  least width allows (`--hero-stat-width`, which holds the longest label
  word in any language), and the figures of a row sit on one line however
  their labels wrap.
- **The stat cards** count every game, those left out of a list cut short
  included, whatever the search: "Joinable tables", the games to join;
  "Seats available", the free seats across them, a seat an AI player holds
  not counted; "In progress", the started games among "My games" and the
  games to watch. Finished games count in none of them. The server sends
  the totals with the lists.
- **A list cut short:** the server sends the newest 200 games to join and
  the newest 200 to watch at most. When there are more, a line under the
  panel's title says how many show of how many there are, and that a
  friend's game is reached by its invite link. It shows during a search too.
- **Until the first lists arrive** each panel shows the loading line, the
  stat cards "–", and there is no search box. A list sent replaces all
  three. A failure of the stream raises no toast: the reconnecting
  indicator reports it, as for a game.
- An empty list shows its own message in place of cards.
- **"Recently finished"** holds the person's five most recent finished
  games as the history's rows (`docs/history.md`), fetched once as the
  page opens, not by the lobby's stream, and not refreshed while it
  shows. It shows the loading line until they arrive, which the other
  panels do not wait for. When it holds a game, the link "All finished
  games" under it leads to the history page.

## A card

- An `article` named by the game's name, its heading, with "Game 12" above
  it and a badge, "Not started" or "In progress", with "Locked" before it on
  a locked game. Its controls are inside it.
- **Four tiles,** four across where they fit and else two by two: "Players"
  (the seats a person or an AI player holds, "3 / 4"), "Seats open", "Host"
  (the host's name as their seat shows it, with the "you" marker when it is the person,
  or "–" when no seat holds the host; a long name is cut short with an
  ellipsis, the marker never) and "Created".
- **"Created"** reads "just now" under a minute, then "5m ago", "3h ago"
  and "2d ago", each rounded down; a time in the future reads "just now".
  It is a `time` element, worked out from the app's clock, read again each
  minute (`useNow`), so it is right again within a minute with no message
  from the server.
- **The four seats** are listed beneath, named as the table names them
  (`seatNames`, shown by `PlayerName`); a free seat reads "Free seat".
- **A game waiting on the person,** in "My games", is marked by the accent
  down its left edge and the label "Your turn", which follow the user
  stream's list.
- **Its controls,** by list:

| List | The entry | Controls |
|---|---|---|
| My games | a seat holds the person | the link "Go to game" |
| My games | no seat holds the person (an AI plays the seat they left) | "Rejoin" |
| My games | the person is the host, as well as either row above | "Delete" |
| Games to join | a free seat | "Join", the link "Watch" |
| Games to join | only an AI player's seat | "Join", with a note that joining takes an AI player's place, and "Watch" |
| Games to watch | any | the link "Watch" |

An admin who is not the host deletes from the room.

## Search

One box for the whole lobby, shown once the live lists have arrived when
any panel holds a game, the finished games' included. A game, live or finished,
matches when the query, trimmed and without regard to case, is part of its
name, its id in decimal, or the name of a person at its table, the person
an AI player plays for included. The search is made in the browser, so it
finds no game left out of a list cut short. Each list shows only its matches, in
order; a list with games and no match says so, and an empty list keeps its
own message.

## Creating a game

"Create game" opens a modal dialog with a name field, the focus in it, and
the checkbox "Require a join code", off at first, which locks the game. The
name is sent as typed, empty included: its rules are the server's, which
names a blank one after the host, in English whatever the page's language,
so the dialog says only that. The call is made once however often the form
is submitted; while it is out the buttons are disabled and the dialog
cannot be dismissed. On success the page opens the new game. A refusal is
shown inside the dialog, not as a toast, which would lie behind it; the
next submit removes it. Cancel, Escape and the backdrop close it and return
the focus to "Create game".

## The limit on live games

A person may be in 20 live games, those not yet started or in progress
(`gameservice.MaxLiveGames`). In 20, creating a game, joining one and taking
an AI player's seat are each refused with `TOO_MANY_GAMES`, whose message
names the limit: in the dialog when creating, as a toast when joining.

- **What counts is a seat,** not being the host: every live game in which a
  seat is the person's, one they play or one an AI player plays since they
  left a started game. Finished games do not count, nor does a
  seat left before the start.
- **Rejoin is never refused by the limit:** the seat counted all along.
- **The limit is exact.** The count is made with the person's row in `users`
  locked, so of two requests at once the second counts the first one's
  game. The game, if there is one, is always locked before the person, so
  two requests cannot wait on each other.

## Join, Rejoin and Delete

The lobby holds no game's version, which each call needs, and the entries
leave it out so that a move changes no list. So each of these takes the
game from the games' registry, which opens its stream, waits for the first
snapshot (`games.ready`) and runs the room's action on it
(`createLobbyActions`, `lobbyActions.ts`). The snapshot, newer than the
card, decides:

- **Join:** `JoinGame` for a free seat, `TakeAISeat` for an AI player's;
  nothing, and the page goes to the game, when the person is already
  seated; nothing, and the notice that the game is no longer open to join,
  when it is full or started.
- **A locked game** the person may not open yet: "Join" calls nothing, and
  the page goes to the game, which asks for the code (`docs/game-room.md`,
  "A locked game"). Taking a seat is then a press there. The card cannot know
  this beforehand, since the lists say only that a game is locked.
- **Rejoin:** `TakeSeatBack` when the seat can be taken back; otherwise
  nothing, and the page goes to the game.
- **Delete** opens the room's dialog ("Delete this game?") and the game's
  stream at once, so the version is nearly always held when the person
  confirms. Confirming closes the dialog and calls `DeleteGame` as soon as
  a snapshot is held; the person stays in the lobby.

Further:

- **One action at a time,** from the press, or the confirming of a
  deletion, until its call has answered or it has ended without one.
  Meanwhile the button pressed reads "Joining…", "Rejoining…" or
  "Deleting…", and every Join, Rejoin and Delete is disabled, so that two
  presses cannot seat a person at two tables.
- **After a Join or Rejoin** the page goes to the game, and the lobby lets
  go of it only once it is left, so the room takes the stream already
  open.
- **A failure,** such as a Join over the limit on live games, raises the
  room's error toast, and the person stays.
  Nothing is sent again.
- **A game found deleted or missing** while an action waits for its
  snapshot, or while the Delete dialog is open, calls nothing, closes the
  dialog and raises the notice that it was deleted, once: the registry's
  when it had a snapshot to name it by, the lobby's otherwise.
- **Leaving the lobby** abandons an action that waits for its snapshot,
  and the game's stream closes unless the page now showing uses the game.

## Testing

The tests run the whole app on the fake server (`docs/web-app.md`), with a
driven lobby stream, or `emptyLobby` where the lists do not matter, and a
`ListFinishedGames` handler, `noFinishedGames` where the finished games do
not matter.
