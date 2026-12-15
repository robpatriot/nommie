# Admin: users, the admin role and the audit log

## Goal

An admin runs the site from the page. Two pages, under one row of tabs:

- **Users,** at `/admin/users`: every account, newest first, with a search
  by name or email, and a button on each to grant or revoke the admin role.
- **Audit log,** at `/admin/audit`: what the admin role has been used for,
  newest first.

"Admin" joins the brand's menu for admins, and an admin's account button
has an amber ring, as in the old Rust version ("v2" below). Anyone else at
an admin address sees a short joke from the game, with a link to the lobby.

The back end is built and does not change: `AdminService`
(`proto/nommie/v1/admin.proto`; `docs/api.md`, "Admin"). Both lists are
paged like the finished games, so the code that fetches and pages the
finished games (`web/src/history`) becomes shared code, used by all three.

## Acceptance criteria

Unless a criterion says otherwise, each is shown by a test that runs the
whole app on the fake server (`renderApp`, `createFakeServer`), signed in,
with handlers of `AdminService` written by the test. "The admin" is the
signed-in user, with `admin` true. Text in quotation marks is the en-GB
wording; the table under "Binding" gives each message's key, and a test
finds text by its key with `t`.

Tests run in React's strict mode, which mounts a page twice, so a request
made on opening may be sent twice, the first abandoned. "A request is sent"
means at least one, and every one sent carries the arguments named. Where a
criterion says no further request is sent, count from after the list first
shows.

### The header

1. With the brand's menu open, an admin has a link "Admin" after "Lobby".
   Anyone else has no such link.
2. The link leads to the address `/admin/users` and closes the menu.
3. At `/admin/users` and at `/admin/audit` the link has
   `aria-current="page"`.
4. At both addresses the header's trail reads "Lobby / Admin", "Lobby"
   being a link to `/`.
5. When the user stream's `account` message makes the signed-in user an
   admin, or an ordinary user, the link comes or goes with no reload.

### The two pages

6. `/admin` leads to `/admin/users`: the address becomes `/admin/users`.
7. Both pages have a navigation named "Admin sections" with the links
   "Users", to `/admin/users`, and "Audit log", to `/admin/audit`. The one
   for the page on screen, and only that one, has `aria-current="page"`.
8. The heading of level 1 is "Users" on the first and "Audit log" on the
   second.
9. An address under `/admin` that is neither, such as `/admin/other`, shows
   the existing "Page not found" page.

### Someone who is not an admin

10. At `/admin/users` and at `/admin/audit`, a user who is not an admin
    sees a heading of level 1, "Admins were led, and you haven’t got one.",
    the line "This page is for admins only.", and a link "Go to the lobby"
    to `/`. The navigation "Admin sections" is absent.
11. No request to `AdminService` is sent for them.
12. The page's picture is hidden from assistive technology: no element with
    the role `img` can be found by its role on that page.
13. When the user stream makes an admin at `/admin/users` an ordinary user,
    this page replaces the users with no reload, and an open confirm dialog
    goes. No further request to `AdminService` is sent however far the
    clock is advanced.
14. When the user stream makes an ordinary user at `/admin/users` an admin,
    the users' page replaces this one with no reload.

### The list of users

15. When `/admin/users` opens, a `SearchUsers` request is sent with an
    empty `query`, `page_size` 20 and an empty `page_token`, with no wait.
    Until it is answered the page shows the loading line (the message
    `loading`).
16. Answered with users, the page lists a row for each in the order sent. A
    row is an `article` whose accessible name is the user's display name,
    which is a heading of level 2 inside it.
17. A row shows the email, "ID {id}", and "Joined {date}". The date is in a
    `time` element whose `datetime` is `Date.toISOString()` of
    `created_at`, and whose text is
    `Intl.DateTimeFormat(<the page's locale>, { dateStyle: "medium" })` of
    it. A user sent with no `created_at` has no `time` element and no
    "Joined".
18. An admin's row has the marker "Admin"; an ordinary user's has not. The
    row of the signed-in user has the marker "you" (the message
    `table.you`); no other row has.
19. An ordinary user's row has the button "Grant admin", and an admin's the
    button "Revoke admin". On the signed-in user's own row the button is
    disabled.

### The search

20. A search box, of role `searchbox`, is named "Search by name or email"
    and is there from the start, before any answer. It takes at most 100
    characters (`maxlength`).
21. 300 ms after the last change to the box, by the app's clock, a
    `SearchUsers` request is sent with the box's text as `query`,
    `page_size` 20 and an empty `page_token`. Several changes less than
    300 ms apart send one request, with the last text.
22. The text is sent with each control character in it made a space, and
    the spaces at its ends removed. When the result is the same as that of
    the latest request, no request is sent.
23. Until 300 ms have passed the rows listed stay. When the request is
    sent, the loading line takes their place until it is answered.
24. Its answer replaces the list. Clearing the box sends the empty query
    again in the same way.
25. An answer to an earlier search that arrives after a later search was
    sent changes nothing. That earlier request, if it was being retried, is
    not sent again.
26. Answered with no users, the page shows "No users match your search."
27. The search is never in the address: after a search the address is still
    `/admin/users` with no query string.

### Granting and revoking

28. Pressing "Grant admin" sends nothing and opens a dialog named
    "Make {name} an admin?", with the body "{email} will be able to see
    everyone’s email, delete any game, and grant or revoke admin." and the
    buttons "Cancel", which has the focus, and "Grant admin".
29. Pressing "Revoke admin" does the same with "Revoke {name}’s admin
    role?", "{email} will become an ordinary user.", "Cancel" and "Revoke
    admin".
30. "Cancel" and Escape close the dialog, send nothing, and put the focus
    on the button that opened it.
31. Confirming sends one `GrantAdmin`, or `RevokeAdmin`, with the row's
    user id, however often the button is pressed. Until it is answered the
    dialog stays open and its confirm button is disabled and reads
    "Granting…", or "Revoking…"; every grant and revoke button of the list
    is disabled.
32. On success the dialog closes, the row shows the user as the answer
    gives them, and the focus is on that row's button, now the opposite
    one. No toast is raised, the other rows stay, and no `SearchUsers`
    request is sent.
33. On a failure the dialog closes, an error toast shows the failure, the
    row is as it was, and the focus is on its button. The call is not sent
    again, however far the clock is advanced. Shown for `USER_NOT_FOUND`
    and for a network failure. `UNAUTHENTICATED` raises no toast: the
    person sees sign-in, as after any call.
34. "Cancel" or Escape while the call is out closes the dialog and puts the
    focus on the search box. The call still runs to its answer: a success
    changes the row and a failure raises the toast, and neither moves the
    focus.
35. If the user's row is not on screen when the dialog closes, whether a
    search is still out, with the loading line in place of the rows, or was
    answered without that user, the focus goes to the search box. It does
    not move again when the search is answered.
    A call still out when the page goes, because the admin left it or lost
    the role (criterion 13), runs to its answer too: a failure raises its
    toast wherever the person then is, and a success shows nothing.

### The audit log

36. When `/admin/audit` opens, a `ListAuditLog` request is sent with
    `page_size` 20 and an empty `page_token`. Until it is answered the page
    shows the loading line.
37. Answered with entries, it shows a list item for each in the order sent.
    Each begins with a sentence:

    | Action | Sentence |
    |---|---|
    | `GRANT_ADMIN` | "{actor} made {target} an admin." |
    | `REVOKE_ADMIN` | "{actor} revoked {target}’s admin role." |
    | `DELETE_GAME` | "{actor} deleted the game “{game}”." |
    | `BOOTSTRAP_ADMIN` | "{target} became an admin on signing in, as there was no other." |
    | Any other, or one above sent without a person, or with an empty game name, that its sentence needs | "A change this page doesn’t know was recorded." |

38. Under the sentence it shows when the change was made, in a `time`
    element as in criterion 17 but formatted with
    `{ dateStyle: "medium", timeStyle: "short" }`; an entry sent with no
    `at` has no `time` element.
39. After it comes "{name}: ID {id}" for each person the entry was sent
    with, the actor first, then the target. An entry whose action is
    `DELETE_GAME`, whichever sentence it shows, adds
    "Game {id}" (the message `lobby.card.game`) and the state the game was
    in: "Not started" for `PREGAME`; "In progress" for `BIDDING`,
    `TRUMP_SELECTION` and `PLAYING`; "Finished" for `FINISHED`; "Abandoned"
    for `ABANDONED`; nothing for any other.
40. Answered with no entries, it shows "Nothing has been recorded yet."
41. The log has no search box. Leaving it for "Users" and coming back sends
    the request again, and the loading line shows until it is answered.

### Further pages

These hold for both lists.

42. A button "Show more" shows exactly when the latest answer carried a
    non-empty `next_page_token`.
43. Pressing it sends one request with `page_size` 20, that token as
    `page_token`, and, for the users, the `query` of the list on screen.
    Until it is answered the button is disabled and reads "Loading…", the
    rows stay, and a second press sends nothing.
44. Its answer's rows are added after those listed, in the order sent.
45. When the button stays, the focus is on it. When it goes, the focus
    moves to the first row added (the `article`, or the list item), or to
    the last row listed if none was added. Focus the person has moved
    elsewhere meanwhile is left where it is.
46. A search sent while a "Show more" is out drops it: its answer adds
    nothing to the new list.

### Failures of the lists

These hold for both lists, for a first page, a search and a "Show more".

47. A request that fails with any error other than `UNAUTHENTICATED` is
    sent again by the back-off with the same arguments until it is
    answered, the place keeping its loading state. No toast is raised and
    no error shows in place. The reconnecting indicator shows once it has
    been failing for `INDICATOR_DELAY_MS`, and clears when it is answered.
48. Leaving the page while a request is being retried stops it: no further
    request is sent however far the clock is advanced, and the indicator
    clears.

### What must not change

49. The finished games behave as before. The existing tests in
    `web/src/history/` and `web/src/lobby/` pass with no change to them.
50. Every new message is in all five message files with en-GB's keys and
    placeholders: the existing `web/src/i18n/messages.test.ts` shows it.

### By eye

51. `/dev/admin`, in development only, shows the admin screens at 320, 480,
    900 and 1280 px, with `?fixture=<id>&width=<px>` and
    `&locale=<locale>` as the other galleries have. Its fixtures: the list
    of users (an admin who is the viewer, another admin, an ordinary user,
    and one with a long name and a long email); the audit log, with one
    entry of each kind and one of an unknown kind; and the page for someone
    who is not an admin. `scripts/lint` passing shows that a production
    build holds no gallery.
52. One pass by hand on local staging (`scripts/staging up`), signed in as
    its admin, `admin@example.test`, and in a second browser profile as
    someone else: the account button's ring shows for the admin and not for
    the other; granting gives the other the ring and the "Admin" item with
    no reload; revoking takes both away and puts the joke in place of an
    open admin page; the audit log lists the changes. Look at both colour
    schemes, and at a focused account button.

## Decisions

1. **Two pages under v2's row of tabs,** not one page with two parts.
   - Why: both lists grow with "Show more", so on one page the lower one
     would be pushed further down with each press. The log is fetched each
     time it is opened, so it is current; on a shared page every grant and
     revoke would have to refresh it.
   - Rejected: one `/admin` page with two cards.

2. **The users show on opening, newest first.** v2 listed nobody until
   something was typed.
   - Why: the newest accounts are often the ones wanted, and it exposes
     nothing an admin could not search for. The server already reads an
     empty query as everyone.

3. **Wrapping rows, not v2's table.** v2's five columns scrolled sideways
   on a phone, with the button out of sight. A row's button drops below its
   text where there is no room beside it. The role is a marker on admins
   alone, and the joining date is new.
   - Cost accepted: the columns no longer line up for scanning.

4. **The log is sentences,** one for each entry, with a line of facts under
   it. The four kinds hold different facts, so a table would be half empty.
   Everyone an entry names has their id on the second line: names change
   and need not be unique, and the log gives people's present names.

5. **Both granting and revoking ask first,** with the app's own
   `ConfirmDialog`, naming the person and their email. v2 asked only before
   revoking, with the browser's box.
   - Why: granting is the riskier of the two, since a new admin can see
     every email, delete any game and revoke the others, and the wrong row
     is easily pressed. Both are rare.

6. **After a grant or a revoke the row takes the user the server
   answered with,** and the search is not run again.
   - Why: running it again would return the admin to the first page and
     lose their place. `docs/rewrite/decisions.md` (D-34) expected a fresh
     search; it is changed to say this.
   - No TanStack Query: none of the signs for it (a cache shared between
     pages, invalidation from more than one place, merged duplicate
     requests, background refreshing) appears. If the implementation finds
     one, it raises it before building round it.

7. **A failed grant or revoke is reported and not retried,** as the room's
   actions are. The admin presses again: a change already made succeeds and
   records nothing.

8. **The lists retry every failure but `UNAUTHENTICATED` and show no
   error,** by the rule of the finished games, so that the app's paged
   lists all behave one way.
   - The server refuses a query with a control character, and a retry would
     never cure that. Criterion 22 keeps one from being sent: a tab can be
     pasted into the box.

9. **The code that fetches and pages the finished games is made general
   and moved out of `web/src/history`,** and the finished games use it.
   - Why: three copies of the retrying, the late answers and the focus
     would drift apart.
   - Rejected: a copy for admin, tidied later.

10. **The search is not kept in the address.** It may be part of an email,
    and an address is kept in the browser's history and in logs. Returning
    to the page starts from everyone.

11. **Someone who is not an admin sees a page that says so,** with a joke
    on following suit: "Admins" was led, as if it were a suit, and they
    hold none. v2 sent them to the lobby without a word.
    - Why: the likeliest visitor is an admin signed in with the wrong
      account, whom a silent jump would leave guessing. The plain line
      under the joke says what is wrong. It gives nothing away: the server
      refuses every call of someone who is not an admin.
    - The picture is drawn from the app's own cards, with no image file.
    - The joke rests on a rule of the game and not on English wordplay, so
      it can be said in each language.

12. **The amber ring returns, in a colour token of its own,** v2's amber in
    both schemes. The gold of a trick's winner stays a separate token: the
    themes may change one and not the other.
    - The account menu says nothing about the role: no "Admin" line is
      added there.
    - In the dark scheme the focus outline is close to the same amber. The
      outline stands 2 px off the button, so a focused admin's button shows
      two rings.

13. **No browser test.** The server's calls are tested against a real
    database, and the page's tests speak the real protocol to the fake
    server. A browser test would need an admin signed in, the one sign-in
    the browser tests' shared limit has room left for
    (`docs/testing.md`), and time on every CI run. Criteria 51 and 52
    stand in for it.

None of these needs a record in `docs/adr/`: each is cheap to reverse or is
plain from the code.

## Affected

### Binding

- **No change to the API, the server or `proto/`.** No generated code
  changes, and no new dependency.
- **Routes,** in `web/src/app/router.tsx`, as children of the root route:
  `/admin`, `/admin/users` and `/admin/audit`.
- **`Api`** (`web/src/api/client.ts`) gains `admin`, the client of
  `AdminService`, and **`FakeHandlers`** (`web/src/test/fakeServer.ts`)
  gains `admin`, its handlers.
- **The shared fetch and paging** keep every behaviour `docs/history.md`
  gives under "The history page" and "Fetching". `web/src/history` and
  `web/src/lobby` keep no copy of their own.
- **The header's** trail and menu change as criteria 1 to 5 say, and the
  account button of an admin has the ring. Nothing else in it changes. The
  button's accessible name is the same for an admin as for anyone.
- **Messages,** en-GB wording, each added to all five files:

  | Key | en-GB |
  |---|---|
  | `header.brand.admin` | Admin |
  | `admin.sections.label` | Admin sections |
  | `admin.sections.users` | Users |
  | `admin.sections.audit` | Audit log |
  | `admin.users.search` | Search by name or email |
  | `admin.users.noMatches` | No users match your search. |
  | `admin.users.id` | ID {id} |
  | `admin.users.joined` | Joined {date} |
  | `admin.users.admin` | Admin |
  | `admin.grant.button` | Grant admin |
  | `admin.grant.title` | Make {name} an admin? |
  | `admin.grant.body` | {email} will be able to see everyone’s email, delete any game, and grant or revoke admin. |
  | `admin.grant.working` | Granting… |
  | `admin.revoke.button` | Revoke admin |
  | `admin.revoke.title` | Revoke {name}’s admin role? |
  | `admin.revoke.body` | {email} will become an ordinary user. |
  | `admin.revoke.working` | Revoking… |
  | `admin.cancel` | Cancel |
  | `admin.audit.empty` | Nothing has been recorded yet. |
  | `admin.audit.granted` | {actor} made {target} an admin. |
  | `admin.audit.revoked` | {actor} revoked {target}’s admin role. |
  | `admin.audit.deleted` | {actor} deleted the game “{game}”. |
  | `admin.audit.bootstrapped` | {target} became an admin on signing in, as there was no other. |
  | `admin.audit.unknown` | A change this page doesn’t know was recorded. |
  | `admin.audit.person` | {name}: ID {id} |
  | `admin.audit.phase.notStarted` | Not started |
  | `admin.audit.phase.inProgress` | In progress |
  | `admin.audit.phase.finished` | Finished |
  | `admin.audit.phase.abandoned` | Abandoned |
  | `admin.only.title` | Admins were led, and you haven’t got one. |
  | `admin.only.body` | This page is for admins only. |

  The trail uses `header.brand.admin`, the headings of level 1 the
  `admin.sections` names, and each dialog's confirm button its `button` and
  `working` messages. "Go to the lobby" is the existing `notFound.lobby`,
  "Show more" and its "Loading…" the existing `history.showMore` and
  `history.loadingMore`, which keep their keys because the history's tests
  name them. `{date}` is a `time` element set into the sentence with
  use-intl's `t.rich` or an equivalent, so each language may place it where
  it belongs; `messages.test.ts` must accept the form chosen. Every
  apostrophe is `’`.
- **The translated joke** uses each language's own word for a suit being
  led, in the terms that language's other messages already use for play.
- **Styles** use only the tokens of `web/src/styles/tokens.css`, and
  nothing changes at a set width of the window. The pages are at most
  `--page-width-medium` wide. Admin's rows take the look of the finished
  games' (`web/src/history/FinishedRow.module.css`).
- **`tokens.css`** gains `--color-admin: light-dark(#fbbf24, #fbbf24)`.
  The ring is the button's 1 px border at 80% of it and a 1 px spread
  shadow at 50% of it, v2's values. Pointing at the button still turns its
  border to the accent.
- **The joke's picture,** hidden from assistive technology: at the left an
  upright card with the rank of an ace and 🔑 for its suit; at the right a
  fan of the seven of clubs, the jack of hearts and the three of spades,
  overlapped, the three on top, dimmed as the table dims a card that may
  not be played. It fits a 320 px window with nothing scrolling sideways.
- **No query, name or email is logged** to the browser's console.

### Suggested shape

Written from reading the code; none of it has been compiled or run.

- **`web/src/live/retried.ts`:** `createRetried(deps: LiveDeps)` returning
  `<T>(call: (signal: AbortSignal) => Promise<T>, stop: AbortSignal) =>
  Promise<T | null>`, the loop of `createFinishedGames`
  (`web/src/history/finishedGames.ts`) with its call made a parameter.
  `Services` holds it as `retried` in place of `finishedGames`, made in
  `createApp`; `finishedGames.ts` goes.
- **`web/src/paging/usePagedList.ts`,** from `useFinishedGames`. It takes a
  `fetchPage(pageToken, signal)` that resolves to `{ items, nextToken }`,
  and a `key` naming the list; it returns `{ items, more, loadingMore,
  showMore, update }`. A new `key` aborts what is out, shows no items until
  its first page, and fetches.
  - The lint rules refuse setting state straight from an effect's body.
    Hold the key beside the items in the state, and give `items` as null
    while the state's key is not the one asked for.
  - `fetchPage` is made anew on each render unless memoised, so it must not
    be what the effect depends on unguarded, or each render fetches again.
  - `update(change: (item: T) => T)` maps the items, for criterion 32.
- **`web/src/paging/ShowMore.tsx`:** the button, its ref and the layout
  effect of `HistoryPage` that places the focus, with a `focusItem(index)`
  from the page. It stays mounted when the button goes and then renders
  nothing, or the effect would go with the button. `HistoryPage` gives the
  "View game" link of the game; admin's lists give the row, with
  `tabIndex={-1}`, since the signed-in user's button is disabled and a
  log entry has no control. On the users' page give it the search as its
  React `key`, so that a press made before a search is forgotten.
- **`web/src/admin/`:**
  - `AdminPage.tsx`: props `title` and `children`. With `useUser().admin`
    false it renders `AdminsOnly` and not its children, so their hooks
    never run; else the tabs and the panel with its heading. The two routes
    each wrap their content in it. Flat routes, not a layout route with
    children: an unknown address under a layout route would show its
    not-found page inside the tabs.
  - `UsersPage.tsx`: holds the box's text, the search in force, the paged
    list and the action in hand. The dialog is the page's and not a row's:
    a search's answer may remove the row while it is open. The delay of
    300 ms runs on `useServices().clock`, not `setTimeout`, so tests drive
    it. `/\p{Cc}/gu` finds the control characters.
  - The focus of criteria 32 and 33 is placed in an effect, after the draw
    that enables the row's button: a disabled button refuses it. Keep one
    button element for a row through the change of role, or find it by the
    user's id after the draw.
  - `UserRow.tsx`, `AuditPage.tsx`, `AuditRow.tsx` and `AdminsOnly.tsx`.
    The rows and `AdminsOnly` take what they show as props and use no
    services, so the gallery can show them.
  - `auditModel.ts`: a pure function from an entry to its message and facts.
  - `AdminsOnly.tsx` draws the fan with `PlayingCard`, which is placed
    absolutely and sized by its `style`: give it a width and a height of
    1.4 times that. The ace of admins is a small component of its own with
    the classes of `PlayingCard.module.css`; its rank is the message
    `cards.rank` with `ace`.
- **Router:** the `/admin` route has a `beforeLoad` that throws
  `redirect({ to: "/admin/users", replace: true })`.
- **Header:** the menu's `Link` goes to `/admin`, which TanStack Router
  marks as current for the addresses under it (`activeOptions` without
  `exact`), and the redirect leads on. The trail tests the two addresses
  one by one, so that `/admin/other` has none. The ring's class joins
  `styles.account` in `buttonClassName`; its rule comes before
  `.account:hover` in `Header.module.css`.
- **`web/src/test/`:** a builder of an `AdminUser` and one of an
  `AuditEntry`, used by the tests and the gallery. `CONNECT_CODES` in
  `fakeServer.ts` lacks `NOT_ADMIN` (permission denied), `USER_NOT_FOUND`
  (not found) and `INVALID_CURSOR` (invalid argument): add them.
- **`web/src/dev/AdminGallery.tsx`,** loaded in `web/src/main.tsx` at
  `/dev/admin`. It holds links, so it needs a router above it, as
  `web/src/dev/HistoryGallery.tsx` has.
- **Tests,** written by the test engineer from the criteria, in
  `web/src/admin/`: `usersPage.test.tsx`, `userSearch.test.tsx`,
  `grantRevoke.test.tsx`, `auditPage.test.tsx`, `adminsOnly.test.tsx` and
  `auditModel.test.ts`; and `web/src/app/adminHeader.test.tsx` for the
  header.

## Open questions

None.

## Tasks

- [ ] The shared fetch and paging, with the finished games moved onto them.
      Run the history's and the lobby's tests, unchanged, before going on.
- [ ] `AdminService` in `Api` and in the fake server, and the builders in
      `web/src/test/`.
- [ ] The messages, in all five files.
- [ ] The routes, `AdminPage` with its tabs, and the page for someone who
      is not an admin.
- [ ] The users' page: the list, the search, then granting and revoking.
- [ ] The audit log.
- [ ] The header: the menu's item, the trail, the ring and its token.
- [ ] The gallery at `/dev/admin`, looked at in each fixture, width and
      language.
- [ ] Tests from the acceptance criteria, by the test engineer
      (`docs/testing.md`, "Who writes the tests"); then plant faults.
- [ ] The pass by hand of criterion 52.
- [ ] Documents:
  - `docs/admin.md`, new: the two pages, the rows, the search, granting and
    revoking, the page for someone who is not an admin, the gallery.
  - `docs/history.md`, "Fetching": the shared code the finished games now
    use.
  - `docs/web-app.md`: the routes and the width under "Pages"; the brand's
    menu, the trail and the ring under "Signed in"; `api.admin`; what
    `Services` holds; the shared paging; the exception under "Toasts",
    which now covers admin's lists; the test helpers.
  - `docs/live-state.md`: where it names the finished games' requests among
    what retries and reports to the indicator, name the paged lists.
  - The comment on `ConnectivitySource` in `web/src/live/connectivity.ts`,
    in the same way.
  - `docs/architecture.md`: `web/src/admin` and `web/src/paging` in the
    front end's table, and `docs/admin.md` among the topic documents.
  - `docs/rewrite/decisions.md`: in D-34, that a grant or a revoke puts the
    server's answer in the row, where it says the search is run again; and
    in D-34 and D-36, that the exception for the finished games' lists
    covers admin's too.
  - `docs/setup/frontend-stream.md`: remove admin from "The steps left",
    add `docs/admin.md` to the list of what is built, and add what was
    learned the hard way and what is left to judge by eye.
  - `docs/setup/handover-to-claude-code.md`: the front end's status line
    and the order of work.
- [ ] Run `scripts/test frontend`, `scripts/lint`,
      `scripts/generate --check` and `scripts/vuln`.
- [ ] Request the `code-reviewer` subagent with this plan's path and the
      branch `admin`, and fix what it finds.

## Notes
