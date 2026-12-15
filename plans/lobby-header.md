# The lobby and the header

## Goal

Replace the home page with the lobby, and the header with one the later
pages hang off. The lobby shows the three live lists of `WatchLobby`, lets a
person create, join, rejoin and delete a game from it, and searches the
lists. The header gains the brand's menu, the trail, the "Next Game" button
with its count, and the account menu. A lobby entry gains the time its game
was created, which needs a small change to the back end. The setup screen
and the Game Over page become wider.

This is the first of the six parts of the front end's eighth step
(`docs/setup/frontend-stream.md`). The lobby's five finished games, the
settings, admin and guide pages, and the themes are later parts and are not
built here.

v2's look is the starting point. Its lobby is `components/LobbyClient.tsx`,
`GameList.tsx`, `CreateGameModal.tsx`, `PageHero.tsx`, `StatCard.tsx`,
`Header.tsx`, `header-breadcrumbs.tsx` and `ResumeGameButton.tsx` under
`../nommie-v2/apps/frontend`, with its words in `messages/en-GB/lobby.json`
and `nav.json`. Read them for the look: sizes, weights, radii, the order of
parts. Copy no code, and use this app's tokens, not v2's values. Every
departure from v2 is listed under "Decisions"; make no other.

## Acceptance criteria

Front-end criteria are shown by tests that run the whole app on the fake
server (`docs/web-app.md`, "Testing"), unless a criterion names another
check. "The person" is the signed-in user. Words in quotation marks are the
en-GB text; a test finds them through the message key.

### The lobby entry's creation time (back end)

1. Each `LobbyGame` in a `lists` message of `WatchLobby` carries
   `created_at`, equal to the `created_at` stored on the game's row, in all
   three lists.
2. `storage.LobbyGames` returns each game's creation time.
3. Two reads that differ only in a game's creation time give lists with
   different tokens; a read repeated unchanged gives the same token.
4. A move in a game changes no lobby token, as before.

### The lobby page

5. `/` shows the lobby to someone signed in. While it shows, one
   `WatchLobby` stream is open; at any other address none is. Leaving the
   lobby closes it, and returning opens a new one with an empty
   `last_token`.
6. A `lists` message replaces all three lists. A heartbeat whose token is
   not the one held closes the stream and opens another at once, sent the
   token held. A stream reopened after a failure is sent the token held.
7. Until the first `lists` message arrives each of the three panels shows
   the loading line, the three stat cards show "–", and there is no search
   box.
8. A failure of the lobby's stream raises no toast and shows the
   reconnecting indicator after `INDICATOR_DELAY_MS`, as a game's does.
9. The page has, in this order: the hero; the search box; the panel "My
   games"; the panels "Games to join" and "Games to watch". Each panel is a
   section named by its heading, and holds its games in the order the
   server sent them.
10. An empty list shows its message in place of cards: "You’re not in any
    games. Join one or create your own.", "No games available to join.
    Create one to get started!", "No games currently in progress."
11. The hero shows the kicker "Game Lobby", the title "Seat your table and
    deal the next hand.", the description "Select a table, claim a seat,
    and begin the bidding once everyone is ready.", three stat cards and
    the "Create game" button. There is no "Refresh list" button.
12. The stat cards, counted from the lists as received and not as searched:
    - "Joinable tables": the number of games to join;
    - "Seats available": the free seats across the games to join, a seat an
      AI player holds not counted;
    - "In progress": the started games among "My games" and "Games to
      watch" together.

### A card

13. A card is an `article` whose accessible name is the game's name, which
    is its heading. Its controls are inside it, so a test finds a game's
    "Join" within the article of that name. Above the heading it shows
    "Game {id}", which is not a heading, and beside it a badge reading "Not
    started" or "In progress" by the entry's `started`.
14. A card has four tiles, in this order:
    - "Players": "{n} / 4", n being the seats that hold a person or an AI
      player;
    - "Seats open": 4 less that n;
    - "Host": the display name of the seat's person whose id is
      `host_user_id`, with the "you" marker when that is the person, and
      "–" when no seat holds that id;
    - "Created": "just now" under a minute, then "{n}m ago" under an hour,
      "{n}h ago" under a day, and "{n}d ago", each n rounded down. A time
      in the future reads "just now".
15. The "Created" tile is a `time` element whose `datetime` is the instant
    in ISO 8601. It is worked out from the app's clock, and is right again
    within a minute of the clock passing a change of its words, with no
    message from the server.
16. Under the tiles a card lists its four seats in seat order. An occupied
    seat is named as the table names it (`seatNames`, shown by
    `PlayerName`): a person by display name, with the "you" marker on the
    person's own; an AI player by its seat's placeholder name or "AI for
    {name}", with the "AI" marker; repeated names numbered. A free seat
    reads "Free seat".
17. A card in "My games" whose id is in the user stream's list of waiting
    games shows the label "Your turn" and is marked as waiting (a class a
    test cannot see; the label is the test's evidence). A card whose id is
    not in that list shows no such label. The label comes and goes as the
    user stream's list changes, with no message on the lobby's stream.
18. A card's controls, by list:

    | List | The entry | Controls |
    |---|---|---|
    | My games | a seat holds the person | the link "Go to game" |
    | My games | no seat holds the person (an AI plays the seat they left) | the button "Rejoin" |
    | My games | `host_user_id` is the person, as well as either row above | the button "Delete" |
    | Games to join | `join` is a free seat | the button "Join", the link "Watch" |
    | Games to join | `join` is an AI player's seat | the button "Join", the note "No seat is free. Joining takes the place of an AI player.", the link "Watch" |
    | Games to watch | any | the link "Watch" |

    "Go to game" and "Watch" are links to `/games/{id}` and call nothing.

### Search

19. The search box shows when any list holds a game. Its accessible name is
    "Search games" and its placeholder "Search by game, player or ID".
20. With a query, each list shows only the games that match, in their
    order. A game matches when the query, trimmed and compared without
    regard to case, is part of: the game's name; its id written in decimal;
    or the display name of a person at its table, the person an AI player
    is playing for included. An empty or blank query shows every game.
21. A list that holds games, none of which match, shows "No games match
    your search". A list that holds no games shows its own empty message,
    query or not.

### Creating a game

22. "Create game" opens a modal dialog titled "Name your game", with the
    kicker "New table", the description "Give the table a name so your
    group knows where to sit.", a text field "Game name (optional)" with no
    placeholder, the helper "Left blank, the game is named after its
    host.", and the buttons "Cancel" and "Create game". The focus starts in
    the field.
23. Submitting calls `CreateGame` once with the name exactly as typed,
    empty included, however often the form is submitted while the call is
    out. While it is out the submit button reads "Creating…" and is
    disabled, "Cancel" is disabled, and Escape and a press on the backdrop
    do nothing.
24. On success the page goes to `/games/{id}` of the new game.
25. On a failure other than `UNAUTHENTICATED` the dialog stays open with
    the name as typed, shows the error inside the dialog as `ErrorDetails`
    does, in an element with `role="alert"`, and raises no toast; both
    buttons work again. The next submit removes the error shown.
26. "Cancel", Escape and a press on the backdrop close the dialog, calling
    nothing, and return the focus to the "Create game" button. A dialog
    opened again has an empty field and shows no error.

### Join, Rejoin and Delete

These three act on a game whose version the lobby does not hold. The lobby
takes the game from the games' registry, which opens its `WatchGame`
stream, and acts on the first snapshot.

27. Pressing "Join" opens the game's stream. On its first snapshot:
    - a game not yet started whose `join` is a free seat: `JoinGame` is
      called with the snapshot's version;
    - one whose `join` is an AI player's seat: `TakeAISeat` is called with
      the snapshot's version;
    - one in which the viewer already holds a seat: nothing is called, and
      the page goes to the game;
    - anything else (full, or started): nothing is called, the notice
      "“{name}” is no longer open to join." is raised, by the snapshot's
      name, and the person stays in the lobby.
28. Pressing "Rejoin" opens the game's stream. On its first snapshot: when
    `can_take_seat_back` is set, `TakeSeatBack` is called with the
    snapshot's version; otherwise nothing is called and the page goes to
    the game.
29. When the call of 27 or 28 succeeds the page goes to `/games/{id}`, and
    the game room shows the game without a second `WatchGame` stream having
    been opened for it.
30. When the call fails with anything but `UNAUTHENTICATED`, an error toast
    is raised, the person stays in the lobby and the buttons work again.
    Nothing is sent again.
31. An action is in hand from the press of "Join" or "Rejoin", or from the
    confirming of a deletion, until its call has answered or it has ended
    without one. While one is in hand the button pressed reads "Joining…",
    "Rejoining…" or "Deleting…", and every "Join", "Rejoin" and "Delete"
    button of the lobby is disabled. The links, the search box and "Create
    game" are not. While the Delete dialog is open and unconfirmed nothing
    is in hand: the card's button still reads "Delete" and no button is
    disabled.
32. Pressing "Delete" opens the game's stream and, at once, the dialog the
    game room uses to confirm a deletion ("Delete this game?", "Keep it",
    "Delete game"), with the focus on "Keep it".
33. "Keep it", Escape and the backdrop close the dialog, call nothing,
    close the game's stream and return the focus to the card's "Delete"
    button.
34. Confirming closes the dialog. With a snapshot already held,
    `DeleteGame` is called at once with its version; with none yet, as
    soon as the first arrives. The deletion is in hand from the confirming,
    as criterion 31 says.
35. After a deletion that succeeded the person is still in the lobby, no
    notice or toast is raised, and the game's stream is closed. After one
    that failed, criterion 30 holds.
36. If the game is found to be missing or deleted while any of the three
    actions waits for its snapshot, or while the Delete dialog is open,
    nothing is called, an open dialog closes, and the notice "“{name}” was
    deleted." is raised exactly once, by the card's name.
37. Leaving the lobby while an action waits for its snapshot abandons it:
    no call is made for it afterwards, and the game's stream is closed
    unless the page now showing uses that game.
38. A stream opened for an action that fails to connect is retried as any
    game's stream is, with the reconnecting indicator; the action waits.

### The header

39. The header shows to someone signed in, at every address, the
    not-found page included. It holds, from the left: the brand's button,
    the trail when there is one, then at the right the "Next Game" link
    when there is one, and the account button.
40. The brand's button has the accessible name "Nommie navigation menu" and
    `aria-expanded`. Pressing it opens a list holding the link "Lobby" to
    `/`; pressing it again closes the list. At `/` the "Lobby" link has
    `aria-current="page"`, and at any other address it has not.
41. An open menu, the brand's or the account's, closes on choosing an item,
    on a pointer press outside it, and on Escape, which also returns the
    focus to its button. Opening one closes the other.
42. At `/games/{id}` with an id the game room accepts, the header holds a
    `nav` named "Breadcrumb" with the link "Lobby" to `/` and "Game {id}",
    marked `aria-current="page"`. At any other address there is no such
    `nav`.
43. The account button has the accessible name "Account menu, {display
    name}" and shows the person's initials: for a display name of two or
    more words, the first character of each of the first two; for one
    word, its first two characters; in upper case. A character is a whole
    code point.
44. The account menu holds the label "Signed in as", the display name, and
    the button "Sign out". It holds no link to settings.
45. "Sign out" behaves as the header's button did: it calls `signOut`
    once however often pressed, reads "Signing out…" and is disabled
    meanwhile; on success the person sees sign-in at the same address; on
    failure an error toast says why, the person stays signed in and the
    button works again.
46. The "Next Game" link shows when the user stream's list of waiting
    games, less the game whose room is on screen, holds at least one game.
    It links to the first of those. Its accessible name is "Next game, {n}
    waiting", n being how many they are, and it shows n in a badge, 1
    included.
47. With no waiting game but the one on screen, or none at all, or before
    the user stream's first list, there is no "Next Game" link.
48. The link and its count follow the user stream: a new list changes them
    with no reload, at the lobby and in a game room alike.
49. After signing out and signing in as another person on the same page,
    the link and the lobby's "Your turn" labels show nothing of the first
    person's list until the second person's arrives.

### Other pages

50. The not-found page's link reads "Go to the lobby" and goes to `/`. The
    game room's link for a game that is missing or cannot be shown reads
    the same.
51. The en-GB messages do not contain the words "home page", shown by a
    test that searches that file's messages. The other four locales are
    not searched: their two links are translated from "Go to the lobby",
    and are left to review.
52. The lobby, the setup screen and the header's inner row are capped at 72
    rem, the Game Over and abandoned games' pages at 56 rem, and the pages
    of text (sign-in, not found, the start failure, the loading line, the
    room's own lines) at 40 rem as now; the table in play has no cap. Shown
    by the tokens in `web/src/styles/tokens.css` and their use, and looked
    at by eye (task 12).

### Words, and the browser tests

53. Every new message is in all five locales; `web/src/i18n/messages.test.ts`
    and the lint rule pass. The messages of the deleted home page are gone
    from all five.
54. `scripts/test e2e --browser` passes with the browser tests changed as
    "Binding" says: a person is signed in once their account button shows,
    the host creates the game through the lobby's dialog, and the guest
    takes a seat with the "Join" button of the game's card in the lobby.
    The whole-game test still finds no game stream reopened.

## Decisions

None is marked "ADR". The one that shapes the API, the creation time, is
cheap to reverse and plain from the definition; the rest are behaviour and
look, which the topic documents describe.

1. **Join, Rejoin and Delete act from the card,** as in v2. Reason: joining
   is what a lobby is for, and v2 had all three. Rejected: cards that only
   link to the room (two presses and a page change to join); Join and
   Rejoin alone, with Delete left to the room.
2. **The lobby gets the version through the game's own stream,** opened on
   the press through the games' registry, and runs the room's action on
   the first snapshot. Reason: each call needs the game's version, and the
   registry already has the actions, their toasts and the notice of a
   deletion. Rejected: the version in the lobby entry, since every move
   would then change the lists, which the lobby stream was built to avoid.
3. **The lobby acts on the snapshot, not the card,** since the snapshot is
   newer: which call joins, whether a seat can be taken back, and whether
   the game can still be joined all come from it.
4. **One lobby action at a time.** While one is in hand every Join, Rejoin
   and Delete button is disabled. Reason: two presses on two cards could
   seat a person at two tables before either page opened.
5. **Delete opens the game's stream as its dialog opens,** so the version
   is nearly always held by the time the person confirms. Confirming
   closes the dialog, as in the room, so a failure's toast is not behind a
   modal dialog.
6. **Delete shows to the host alone on a card.** An admin who is not the
   host deletes from the room, as now. v2 did the same.
7. **A card keeps v2's tiles:** Players, Seats open, and in place of v2's
   "Updated", Host and Created. The four seats' names are a line beneath.
   Rejected: the names in place of the tiles.
8. **A lobby entry carries the game's creation time.** Reason: people find
   a game by how lately it was made ("join my game, I’ve just created
   it"). The time never changes, so a move still changes no list.
   Rejected: v2's "Updated", which every move would change.
9. **The badge has two values,** "Not started" and "In progress": an entry
   holds no phase. v2's "In game" tag is dropped, since "My games" is a
   list of its own.
10. **A game waiting on the person has v2's accent border and the label
    "Your turn",** which v2 defined and never showed. Reason: a border
    alone is colour only.
11. **One search box for the whole lobby,** matching the game's name, its
    id and the names of the people at its table. v2 had a box for each
    list, by name or id. Reason: three boxes are clutter, a person looking
    for a game does not know which list holds it, and names are the
    commonest search. Rejected: a box for each list; no search until the
    lists are long.
12. **The hero is v2's, less "Refresh list":** the lists are live.
13. **Creating a game is v2's dialog,** and the form of the old home page
    is removed with its "Welcome" heading.
    - The dialog does not quote the name a blank field gives. The server
      makes that name, in English whatever the page's language, so the
      page says only that the game is named after its host, and the field
      has no placeholder.
    - The name is sent as typed: its rules are the server's.
    - A refusal is shown inside the dialog, not as a toast: a toast would
      lie behind the modal dialog, where it cannot be read or dismissed.
    - The dialog cannot be dismissed while the call is out, as in v2.
14. **The lists are laid out with "My games" first, across the full
    width,** its cards side by side where they fit; "Games to join" and
    "Games to watch" sit beneath, side by side where both fit and stacked
    where not. Every list always shows. Rejected: three equal columns,
    each too narrow for four tiles across.
15. **The lists are not kept when the lobby is left.** A return shows the
    loading line until the new stream's first message, which the server
    sends at once. Rejected: showing the lists last held, on which a
    person could press a card for a game that has gone.
16. **The brand is v2's menu from the start,** holding "Lobby" alone. The
    later parts add "Admin" and "Guide". The extra press is accepted until
    then. Rejected: a plain link until a second item exists.
17. **The account menu is v2's,** under a round button of initials, with
    the display name where v2 had the email, which the page is never sent.
    It holds "Sign out"; the settings part adds its link. The initials
    come from the display name. v2's amber ring round an admin's initials
    is left to the admin part.
18. **The trail is v2's:** "Lobby / Game 12" in the game room. v2's tagline,
    shown where there was no trail, is not carried over: v2 showed it to a
    signed-in person only by an oversight of its trail, and the lobby's
    hero says what the app is.
19. **The menus are disclosures, not ARIA menus:** a button with
    `aria-expanded` and a list of links and buttons, reached by Tab.
    Reason: the `menu` role promises arrow-key handling that nothing here
    needs. Escape closes a menu, which v2's did not: a keyboard user had
    no way out but to tab past it.
20. **"Next Game" is v2's button with a count in a badge,** always shown
    with the button, "1" included, so the button keeps its shape. The
    label shortens by the room the header has, in v2's three steps ("▶
    Next Game", "▶ Next", "▶"), and the badge stays. Rejected: the count
    in the words, which is the first thing cut; a count only above one,
    which changes the button's width between one game and two.
21. **The header is sticky, translucent and blurred, as v2's.** Its inner
    row is capped at 72 rem, as v2's was, over the table too.
22. **Page widths.** Every page but the table in play keeps a cap, since
    text and panels spread too far without one. The lobby and the setup
    screen take v2's 1152 px (72 rem), the Game Over page v2's 896 px (56
    rem), and the pages of text stay at 640 px (40 rem). Rejected: no cap
    at all; the lobby alone made wider.
23. **The lobby stays at `/`.** v2's was at `/lobby`; nothing is gained by
    a second address.
24. **The browser tests join through the lobby.** Reason: it puts the
    lobby's stream and its Join through Caddy and both backends in a real
    browser, at the cost of a few lines.

## Affected

### Binding

**The API**

- `proto/nommie/v1/lobby.proto`: `LobbyGame` gains
  `google.protobuf.Timestamp created_at = 7;`, commented as when the game
  was created, which never changes. Nothing else in the definitions
  changes. `scripts/generate` regenerates both `gen` folders.
- `storage.ListedGame` gains the creation time, read by `ListLobbyGames`
  from `games.created_at`. The schema does not change.
- The lobby's digest of a game (`internal/lobbystream`) includes the
  creation time, so that a token names everything an entry shows.

**The front end's services**

- `Api` (`web/src/api/client.ts`) gains `lobby`, the client of
  `LobbyService`. The fake server (`web/src/test/fakeServer.ts`) takes
  `lobby` handlers, and `web/src/test/drivenStreams.ts` exports the type of
  a driven lobby stream.
- The list of waiting games is reachable by components through
  `useServices()`. It is empty before the first list and whenever nobody is
  signed in. `createApp` still opens the user stream once when someone
  signs in and closes it when they are not.
- The lobby's lists are a live object in `web/src/live`, created outside
  React, over `startLiveStream`, with `UNAUTHENTICATED` its only final
  failure. Components subscribe to it; none opens the stream. It is open
  only while the lobby page is mounted, and React's development double
  mount opens one stream, not two.
- `Clock` (`web/src/live/clock.ts`) gains `now()`, in milliseconds since
  the Unix epoch. The lobby reads the time from it and nowhere else. The
  fake clock (`web/src/test/fakeClock.ts`) already has a `now()`, which
  counts from 0: it starts instead at a fixed instant the tests can read,
  exported beside it, and still moves with `advance`. Its one present
  use, in `web/src/live/liveGame.test.ts`, compares gaps alone.
- Join, Rejoin and Delete go through the games' registry and its
  `RoomActions`. `roomActions.ts` gains no new kind of action, and the
  lobby makes no call of `GameService` itself except `CreateGame`.
- The game room is not changed in behaviour. It is not told that a join
  came from the lobby: nothing passes through the address or the history's
  state.

**The pages**

- `/` is the lobby. `web/src/pages/HomePage.tsx`, its styles and
  `web/src/pages/homePage.test.tsx` are deleted, with the `home` messages.
- The lobby's code is in a folder of its own, `web/src/lobby`.
- `ConfirmDialog` and its styles move from `web/src/game` to
  `web/src/dialog`; the room's imports change and nothing else of it.
- The create dialog and the Delete dialog use `ModalDialog`.
- Nothing changes at a set width or height of the window: the lists'
  columns, the tiles' two-by-two or four across, what the header shows and
  the "Next Game" label's three steps all follow from the room each has
  (`docs/web-app.md`, "Styles"). The header gives way in this order as its
  room shrinks: the trail goes first, then the word "Nommie" beside the
  brand's mark, then "Next Game" shortens to "▶ Next" and to "▶". The
  brand's button, the badge and the account button always show.
- Every colour, space, size and radius is a token. New tokens:
  `--page-width-wide: 72rem` and `--page-width-medium: 56rem`. A new
  colour pairing that carries text is added to
  `web/src/styles/colours.test.ts`.
- Movement honours reduced motion: v2's lift of a card on hover is left
  out under it.
- The Notice type (`web/src/toast/toasts.ts`) gains
  `{ key: "notJoinable"; name: string }`.

**Messages (en-GB; the other four locales follow)**

- Removed: `home.*`, `notFound.home`, `game.home`.
- `notFound.lobby` and `game.lobby`: "Go to the lobby".
- `header`: `signOut` and `signingOut` stay. Added: `brand.menu` "Nommie
  navigation menu", `brand.lobby` "Lobby", `trail.label` "Breadcrumb",
  `trail.game` "Game {id}", `account.menu` "Account menu, {name}",
  `account.signedInAs` "Signed in as", `nextGame.long` "Next Game",
  `nextGame.short` "Next", `nextGame.spoken` "Next game, {count} waiting".
- `lobby`: the words quoted in the acceptance criteria, under keys the
  implementer names. The id in "Game {id}" and the figures of the tiles
  are formatted as plain digits, with no grouping.
- `notice.notJoinable`: "“{name}” is no longer open to join."
- The Delete dialog uses the `room.delete` messages as they are.

**The browser tests (`web/e2e`)**

- `signIn` (`players.ts`) waits for the account button, by its accessible
  name with the person's name, in place of the "Welcome" heading.
- `setTable` (`room.ts`): the host presses "Create game", then the
  dialog's field is filled with a name made from the host's own, which
  is unique to the run ("{host's name} table"), then the dialog's "Create
  game" is pressed, and the host reaches the game's address. The guest, at
  `/`, presses "Join" inside the `article` of that name, and reaches the
  same address. The rest is unchanged.
- `networkFaults.spec.ts` and `wholeGame.spec.ts` change only as those two
  helpers require.

**Must not change**

- The lobby stream's behaviour on the server but for the new field.
- The user stream, the game stream, `startLiveStream` and the timings.
- The room's actions, dialogs and notices, and what the registry does
  when a game is deleted.
- The table, the setup screen and the Game Over page, but for their caps.

### Suggested shape

**Back end**

- `internal/storage/queries/games.sql`: add `g.created_at` to
  `ListLobbyGames`. `internal/storage/lobby.go`: `ListedGame.Created
  time.Time`, set from the row.
- `internal/lobbystream/lobbystream.go`, `digest`: write
  `game.Created.UnixMicro()` after the id.
- `internal/api/lobby.go`, `entriesToWire`: `CreatedAt:
  timestamppb.New(game.Created)`.
- Fixtures that build a `storage.ListedGame` by hand
  (`internal/lobbystream/lobbystream_test.go`,
  `internal/gameservice/lobby_test.go`) gain the field where a test needs
  it.

**Live objects (`web/src/live`)**

- `liveUser.ts`: split the store from the stream, so the store outlives a
  sign-out. These replace the file's present `WaitingGames` and
  `LiveUser`; the list's token becomes a private variable:

  ```ts
  export interface WaitingGames {
    /** The ids, the one to go to next first. Empty until the first list. */
    readonly get: () => readonly bigint[];
    readonly subscribe: (listener: () => void) => () => void;
  }
  export interface LiveUser extends WaitingGames {
    /** Opens the stream, if it is not open. */
    readonly open: () => void;
    /** Closes the stream and forgets the list and its token. */
    readonly close: () => void;
  }
  ```

  `createApp` makes one, calls `open` and `close` from the session's
  listener as now, and puts it in `Services` as `waiting`. `get` must
  return the same array until the list changes, as `useSyncExternalStore`
  requires.
- `liveLobby.ts`: `watchLobby(api, deps)` on the pattern of `watchUser`,
  holding `LobbyLists | null`. `lobby.ts`: a holder on the pattern of
  `createGames`, with `take()` and `release()` counting users and closing
  in a microtask, so the double mount keeps one stream; `get()` is null
  while nothing holds it. `Services.lobby`. A hook `useLobby()` in
  `web/src/lobby` takes it while mounted, as `useDisplayed` does a game.
- `games.ts`: one addition to `Games`:

  ```ts
  /**
   * Resolves with the first snapshot of a game being used, or with null
   * once it is found to be deleted or missing.
   */
  readonly ready: (gameId: bigint) => Promise<GameSnapshot | null>;
  ```

- `lobbyActions.ts`: `createLobbyActions(games, toasts)`, a plain object
  outside React, so that strict mode runs nothing twice:

  ```ts
  export type LobbyAction =
    | { readonly kind: "join" | "rejoin" | "delete"; readonly gameId: bigint };
  export interface LobbyActions {
    /** The action in hand, or null. */
    readonly get: () => LobbyAction | null;
    readonly subscribe: (listener: () => void) => () => void;
    /** Resolves true when the page should go to the game. */
    readonly join: (gameId: bigint, name: string) => Promise<boolean>;
    readonly rejoin: (gameId: bigint, name: string) => Promise<boolean>;
    /**
     * Takes the game, so its snapshot is fetched while the dialog shows.
     * Nothing is in hand until `confirmDelete`.
     */
    readonly prepareDelete: (gameId: bigint, name: string) => void;
    readonly cancelDelete: () => void;
    readonly confirmDelete: () => Promise<void>;
    /** Abandons whatever waits for a snapshot. */
    readonly cancel: () => void;
  }
  ```

  Each takes the game, awaits `games.ready`, chooses the `RoomAction` from
  the snapshot, calls `games.run`, and releases the game. For Join and
  Rejoin the component navigates on `true` and the release comes after the
  navigation has resolved, so the room takes the game first and the stream
  is kept (criterion 29). The registry raises "was deleted" itself for a
  game deleted after a snapshot was held; the lobby raises it only when
  `ready` resolves null with no snapshot ever held, which keeps criterion
  36 to one notice. The lobby page calls `cancel` when it unmounts.

**Components**

- `web/src/lobby/`: `LobbyPage.tsx` (the hero, the search, the three
  panels), `GameList.tsx` (a panel), `GameCard.tsx`, `CreateGameDialog.tsx`,
  `lobbyModel.ts` (pure: the stats, the match of a query, which controls an
  entry has, the relative time's unit and number), `useNow.ts` (the app
  clock's time, read again each minute with the clock's `setTimeout`), a
  CSS Module beside each component.
- The hero, the kicker and the stat cards look as the setup screen's do
  (`web/src/game/Setup.module.css`). Share the rules through a module in
  `web/src/styles` that both `composes` from, sooner than a second copy.
- `web/src/app/Header.tsx` becomes the row; beside it `BrandMenu.tsx`,
  `AccountMenu.tsx`, `Trail.tsx`, `NextGame.tsx`, and one `Disclosure`
  component, or a hook kept in one component as `ConfirmedButton` is
  (`docs/setup/frontend-stream.md`, "Learned the hard way", on
  `react-hooks/refs`), that owns open and closed, the outside press and
  Escape. `initials.ts` is pure.
- The header learns the game on screen from the router's match of the
  game route (`useMatch` with `shouldThrow: false`, or `useParams({
  strict: false })`), and parses the id with the room's `parseGameId`,
  exported from where both can reach it.
- "Next Game" is a `Link` with the button's look. The three label steps
  can be the three texts in one grid cell with the widest that fits shown,
  or the method of the strip above the hand (`HandStrip`,
  `docs/game-room.md`, "Playing a card").
- The page's cap: `.page` in `web/src/app/page.module.css` stays at
  `--page-width`; the lobby, `Setup.module.css` and `GameOver.module.css`
  name their own tokens.

**Tests**

- New, by the test engineer, from the acceptance criteria:
  `web/src/lobby/*.test.tsx` for the page, the cards, search, create and
  the three actions; `web/src/app/header.test.tsx`; pure tests for
  `lobbyModel.ts` and `initials.ts`; `web/src/live/liveLobby.test.ts`; Go
  tests for criteria 1 to 4 beside the existing lobby tests
  (`internal/api/lobby_integration_test.go`,
  `internal/lobbystream/lobbystream_test.go`, and the storage package's
  tests of `LobbyGames`, wherever they are).
- Existing tests to name to the test engineer, because they wait for the
  "Welcome" heading as the sign that the app has loaded, press the
  header's sign-out button directly, or test what is removed:
  - `web/src/app/app.test.tsx`: every use of `home.welcome`,
    `header.signOut`, `header.signingOut` and `notFound.home`. The tests
    of the header's name and sign-out move to the header's tests; "goes
    home by the header's name" becomes the brand menu's "Lobby".
  - `web/src/game/moves.test.tsx`: its one use of `header.signOut`.
  - Any room test that reads `game.home` or `notFound.home`.
- **A trap:** a test that opens the app at `/` now opens `WatchLobby`. With
  no handler the fake answers "unimplemented", the stream retries, and the
  reconnecting indicator shows after 2 s of the fake clock, which breaks
  the indicator's own tests in `app.test.tsx`. Give every such test a
  driven lobby stream; a helper that sends empty lists at once is worth
  adding to `web/src/test`.

**Documents**

- New: `docs/lobby.md`, the lobby page as built (the lists, a card, the
  search, creating, the three actions), listed in `docs/architecture.md`
  with `web/src/lobby` and `web/src/dialog` in its map.
- `docs/web-app.md`: "Starting the app" (the services), "Who is signed in"
  (the header), "Pages" (the lobby at `/`, the widths).
- `docs/live-state.md`: the lobby's live object, the waiting games as a
  service, the lobby's actions and `ready`.
- `docs/live-updates.md` ("The lobby stream", what an entry is) and the
  comment in `lobby.proto`: the creation time.
- `docs/game-room.md`: where `ConfirmDialog` is, the browser test's way
  in, the pages' caps.
- `docs/rewrite/decisions.md`: D-28 gains the creation time among what an
  entry shows, and loses what this unit builds, as do D-25's line on the
  player's own list and D-29; D-28's row for the recently finished games
  and D-26 stay, being the history part's.
- `docs/setup/frontend-stream.md` and the status line and order of work in
  `docs/setup/handover-to-claude-code.md` (task 14).

## Open questions

None.

## Tasks

- [ ] 1. Back end: the definition, `scripts/generate`, the query, the
      loader, the digest and the wire conversion. Have the test engineer
      write the tests of criteria 1 to 4.
- [ ] 2. `Api.lobby`, the fake server's `lobby` handlers, the driven lobby
      stream's type, and the test helper that answers `WatchLobby` with
      empty lists.
- [ ] 3. `Clock.now()`, in the browser's clock and the fake.
- [ ] 4. The waiting games as a service; the lobby's live object and its
      holder; `Games.ready`; the lobby's actions.
- [ ] 5. Move `ConfirmDialog` to `web/src/dialog`.
- [ ] 6. The header: the row, the brand's menu, the trail, "Next Game", the
      account menu with sign-out, and how it gives way.
- [ ] 7. The lobby page: the hero and stats, the search, the three panels,
      the cards with their tiles, names, badge, "Your turn" and controls,
      and the create dialog. Route `/` to it; delete the home page.
- [ ] 8. Join, Rejoin and Delete on the cards, with the Delete dialog and
      the notices.
- [ ] 9. The messages, in all five locales; "home page" gone from every
      one.
- [ ] 10. The widths: the two new tokens, and the lobby, the setup screen,
      the Game Over and abandoned pages and the header's inner row on
      them.
- [ ] 11. Tests: the test engineer writes the front end's from the
      acceptance criteria and changes the existing tests named above;
      plant faults as `docs/testing.md` says.
- [ ] 12. Look by eye, with `just dev`, in both colour schemes and at
      window widths of 320, 480, 900, 1280 and 1920 px: the lobby with
      empty lists and with several games in each, in en-GB and de-DE; the
      header at each width, at the lobby and in a game, with and without
      "Next Game"; `/dev/setup` and `/dev/gameover` at their new caps.
      Report anything that looks wrong in the summary for review. Do not
      change a look to cure it without asking: each departure from v2 is
      agreed first.
- [ ] 13. The browser tests: `signIn` and `setTable`. Run
      `scripts/test e2e --browser`.
- [ ] 14. The documents listed above. In
      `docs/setup/frontend-stream.md`: remove the first part from "The
      steps left" and renumber; remove the Game Over width from "Open in
      any step"; and record for the later parts what this one leaves
      them, each under the part it belongs to:
      - settings: its link goes in the account menu;
      - the history: the lobby's five finished games go on the lobby
        page;
      - admin: "Admin" goes in the brand's menu, for an admin alone, and
        v2's amber ring round an admin's initials is to be raised;
      - the guide: "Guide" goes in the brand's menu;
      - open in any step: the sticky header over the table, to judge on a
        real phone; whatever task 12 found and left.
- [ ] 15. `scripts/generate` run a second time changes nothing;
      `scripts/vuln`; `scripts/test`; the `code-reviewer` subagent.

## Notes
