# The web app

How the front end is put together, and the one way each thing is done. The
code is under `web/`. The game room and its table are in
`docs/game-room.md`, and the table's layout in `docs/table-layout.md`; the
streams and the reconnecting indicator are in
`docs/live-state.md`; the API is in `docs/api.md` and sign-in in
`docs/sign-in.md`.

## Running it

Run `just dev`, and open `PUBLIC_URL` (`http://localhost:5173` in the main
checkout). It starts Postgres if it is not running, applies the schema, then
runs the server, the fake identity provider and the front-end dev server in
one terminal, each line labelled with the program that printed it. Ctrl-C
stops all three, and if one of them ends the others are stopped with it.
Postgres is left running. `just run`, `just fakeidp` and `just run-web` run
each one alone. The schema is applied, never reset: after a change to the
schema file run `just db-reset`, which loses the data. The dev server
serves the page and passes everything under `/api` to the Go server at
`LISTEN_ADDR`, so the page and the API share one origin, as they do behind
Caddy. `PUBLIC_URL` must therefore be the dev server's address: sign-in comes
back to it, the session cookie is named after its port, and the server refuses
a change from any other origin. The dev server will not start on another port
if its own is taken.

## Starting the app

`createApp` in `web/src/app/createApp.tsx` is the one way the app starts. It
is handed how calls reach the server (a Connect transport), the page's build
id (`""` for none), the calls that end the session and the person's other
sessions, the browser's languages,
and optionally where the address is kept, the storage for the settings' copy,
the device's colour scheme and the read of the published page's build id.
`main.tsx` hands it the network's; a test hands it the fake server's (see
Testing), with a fake clock, wake-ups, storage and scheme. As it is
created, it asks the server who is signed in, and while someone is it keeps
the user stream open.

Components reach what `createApp` made through `useServices()`: the API's
clients, the session, the settings (`docs/settings.md`, read with
`useSettings()`), the device's colour scheme, the browser's languages, the
toasts, the offer to reload (`useUpdate()`), the app's clock, the connections' state,
the games' registry, the lobby's lists, the games waiting on the person,
`retried`, which makes a call of a paged list until it is answered (see
"Paged lists"), and the sign-out calls (`docs/live-state.md` has the live ones). The app's
clock (`Clock` in `web/src/live/clock.ts`) is the one source of the time,
`now()`, as of its timers: a test hands in a fake.

## Calling the server

- The TypeScript for the API is generated from `proto/` into `web/src/gen` by
  `scripts/generate`, and committed. Never edit it.
- Every call goes through the clients of `createApi` (`web/src/api/client.ts`):
  `api.user`, `api.game`, `api.lobby` and `api.admin`. They use Connect's JSON encoding, which can be
  read in the browser's network tab.
- Every call, unary or stream, is sent with a new trace id in the
  `X-Trace-Id` header: 32 lower-case hex characters, and with the page's
  compatibility number, built in from `web/src/gen/compatibility.ts`, in
  the `X-Nommie-Compatibility` header (`docs/api.md`). A page with a build
  id sends it in the `X-Nommie-Build` header; a development page sends
  none. The sign-in link and `signOut`, plain HTTP, carry neither.
- **Every failure is an `ApiError`**, with a code, the parameters its message
  needs, and a trace id. Nothing else is thrown by a call, and a stream that
  fails part-way fails with one too.

| The failure | Code | Trace id |
|---|---|---|
| The server's own error, with its `ErrorDetail` | the detail's code and parameters; an unspecified code, or one this page does not know, is `UNKNOWN` | the detail's, or the one sent if it has none |
| No `ErrorDetail`, Connect code `unavailable` (a proxy with no server behind it) | `SERVICE_UNAVAILABLE` | the one sent |
| No `ErrorDetail`, Connect code `deadline_exceeded` | `TIMEOUT` | the one sent |
| The browser's `fetch` failed: no answer arrived, or it refused the one that did, such as a redirect | `NETWORK_ERROR` | the one sent |
| Anything else without an `ErrorDetail` | `UNKNOWN` | the one sent |

- `UNAUTHENTICATED` comes only from the server's `ErrorDetail`. A bare
  Connect `unauthenticated`, which a proxy could cause, is `UNKNOWN`.
- **Signed out is handled in one place:** when any call fails with
  `UNAUTHENTICATED`, the client tells the session, and the person sees
  sign-in in place of the page. No other code reacts to it.
- **Too old is handled beside it:** when any call fails with
  `CLIENT_TOO_OLD`, the client tells the session, which becomes `outdated`.
  A stream, a paged list's retries and start-up stop on either code, as
  `reportedToApp` says.
- `SERVICE_UNAVAILABLE`, `TIMEOUT` and `NETWORK_ERROR` never mean signed out.

### Signing in and out

The sign-in endpoints are plain HTTP, not calls of the API
(`web/src/api/auth.ts`). Signing in is a link the browser follows. `signOut()`
posts to `/api/auth/sign-out` with a trace id of its own, and fails with an
`ApiError` too:

| The answer | Code |
|---|---|
| None at all | `NETWORK_ERROR` |
| 429 with a `Retry-After` header | `RATE_LIMITED`, with `retry_after` as the header gives it |
| 502, 503 or 504 | `SERVICE_UNAVAILABLE` |
| Any other that is not a success | `UNKNOWN` |

## Who is signed in

The session (`web/src/session/session.ts`) is `loading`, `signedIn` with the
user, `signedOut`, `failed` with an error, or `outdated`. `outdated` is
final: nothing that ends afterwards, such as a call already in flight,
replaces it. Reading the user:

- calls `GetMe`;
- is `signedOut` if it fails with `UNAUTHENTICATED`;
- stays `loading` and calls again by the back-off, with the reconnecting
  indicator, for as long as it fails with `SERVICE_UNAVAILABLE`, `TIMEOUT`,
  `NETWORK_ERROR` or `RATE_LIMITED` (`docs/live-state.md`);
- is `failed` for any other failure, which waiting would not cure.

What the root shows, at every address:

| Session | Shown |
|---|---|
| `loading` | a loading line |
| `failed` | a page saying the app could not start, with the error's message, its trace id and a button that reads the user again |
| `signedOut` | sign-in, at the same address |
| `signedIn` | the header and the page for the address |
| `outdated` | only a screen asking for a reload: a heading, a paragraph and a "Reload" button. No header, page or toast |

**Outdated,** the user stream is closed and the pages, which close their own
streams as they unmount, are gone, so the app makes no further call. The
page never reloads itself: the button calls the reload `createApp` was
given, the browser's `location.reload()` unless a test gives one, so nothing
is lost unasked and a fault that refused every page cannot loop.

A page is shown only to someone signed in, so a page gets the user from
`useUser()`.

**Signed out,** sign-in shows a card, centred and a little below the top of
the window: the brand's mark and the app's name, a prompt and a sign-in link to
`/api/auth/sign-in?return_to=<path>`, where the path is the current address's
path and query without `sign_in_error`. Signing in therefore returns the
person to where they were. When the address carries `sign_in_error`, a
message for its reason is shown: `cancelled`, `restricted`, `unverified` or
`failed`; any other value is shown as `failed`.

**Signed in,** the header (`web/src/app/Header.tsx`) shows at every
address, the not-found page included. It is sticky, translucent and
blurred, and its row is at most `--page-width` wide. From the left:

- **the brand's button,** the mark and "Nommie", which opens a menu
  holding "Lobby", "Guide", "History" and, for an admin, "Admin", a link to `/admin` marked
  current at every admin page. It comes and goes with the user stream's
  `account` message, with no reload;
- **the trail,** in the game room, "Lobby / Game 12", on the settings
  page, "Lobby / Settings", on the history page, "Lobby / History", on
  the guide, "Lobby / Guide", and
  on the two admin pages, "Lobby / Admin": a
  `nav` named "Breadcrumb" whose "Lobby" is a link;
- **"Next Game",** a link to the first of the games waiting on the
  person, less the one on screen, with how many wait in a badge, "1"
  included; there is none when no other game waits. It follows the user
  stream with no reload;
- **the account button,** a round button of the display name's initials,
  which opens a menu: "Signed in as", the display name, a "Settings" link
  and "Sign out". The name and initials follow the user stream's `account`
  message with no reload. An admin's has an amber ring (`--color-admin`),
  which follows the stream too; its name and menu are the same as anyone's.

The two menus are disclosures, not ARIA menus: a button with
`aria-expanded` and a list reached by Tab (`Disclosure.tsx`). One closes
on choosing an item, a pointer press outside it, and Escape, which returns
the focus to its button; opening one closes the other.

"Sign out" stays in its open menu while it works, reading "Signing out…",
disabled, and calling once however often pressed. Once the session has
ended the person sees sign-in at the same address; if it could not be
ended, an error toast says why and the button can be used again.

"Sign out everywhere else" is on the settings page (`docs/settings.md`). A
session can also end elsewhere: its streams then end, the page opens them
again, and it shows sign-in if the browser's cookie is refused
(`docs/live-state.md`).

The header gives way by the room its row has, at no set width: the trail
goes first, as its box takes only what is left over; then the word
"Nommie", whose box alone shrinks while the rest keep their size; then
"Next Game" shortens to "Next" and to its arrow alone. Each hides by the
strip's method (`docs/game-room.md`): a box one line high wraps what does
not fit out of sight. The trail, which holds a link, is also measured
against its box: where it does not fit it is inert and hidden from screen
readers, so Tab passes it by. The brand's button, the badge and the account
button always show.

## A newer page

A production build writes a build id into `index.html`, in
`<meta name="nommie-build" content="…">`: the first 12 hex characters of the
SHA-256 of the built page with that content empty (`stampBuildId`,
`web/src/build/buildId.ts`). The page names each file by a hash of its
contents, so the id changes exactly when some file of the page does; a
release that changes only the backend leaves it alone.
`scripts/check-prod-build` checks that the built page carries the id of
itself. The development server serves the element empty, and a page with no
id never checks.

`createUpdate` (`web/src/live/update.ts`) offers a reload when the published
page differs:

- **It checks on a wake-up and when a stream reconnects,** and at no other
  time: no timer. A reconnect is a stream's first message on any attempt
  after its first (`docs/live-state.md`). A check fetches `/` uncached and
  reads its id (`readPublishedBuild`, `web/src/api/build.ts`). While one
  read is under way no other starts, and an outdated page reads no more.
- **"Differs", not "is newer":** after a rollback, pages of the withdrawn
  build are offered a reload too.
- **The offer** is a notice in the toasts' corner, after the toasts and
  above the reconnecting indicator (`UpdatePrompt`), with "Reload" and
  "Later". It shows signed in or out, and stays until reloaded, put off, or
  a read finds the page's own id again. The page never reloads itself.
- **"Later" puts off that published id only,** in memory: a different page
  published after it is offered again.
- **A failed read is silent:** no toast, no reconnecting indicator, and the
  next trigger reads again.

A deploy publishes the page last, so the reconnect it causes comes before
the new page exists: a tab kept in front through a deploy is offered the
reload at its next wake-up or reconnect.

## Pages

- Routes are written in code in `web/src/app/router.tsx`, with TanStack
  Router. A route is added there, as a child of the root route. A page is a
  component in `web/src/pages`, or in the folder of its own area when it
  has one, as the game room has in `web/src/game`.
- `/` is the lobby (`docs/lobby.md`).
- `/games/$gameId` is the game room (`docs/game-room.md`).
- `/settings` is the settings page (`docs/settings.md`).
- `/history` is the history page (`docs/history.md`).
- `/guide` is the player guide (`docs/guide.md`).
- `/admin/users` and `/admin/audit` are the admin pages (`docs/admin.md`);
  `/admin` leads to the first. They are flat routes, not children of an
  `/admin` layout, so an unknown address under `/admin` shows the
  not-found page without the admin tabs.
- An address no route has shows a page saying so, with a link to the
  lobby.
- The root lays the header above the page and gives the page at least the
  rest of the window's height, which the game room fills.
- **Every page has one greatest width,** `--page-width` (72 rem) in
  `tokens.css`, the same as the header's row and the table in play, so
  that nothing changes width from one page to the next. The settings
  alone are narrower, `--page-width-narrow` (56 rem), since a column of
  short controls looks sparse any wider. Each page is as
  wide as that where the window allows, whatever its content, and its
  parts are packed at the top, one gap apart, with any space left below.

## Text and languages

- **Every word on screen comes from the message files** in
  `web/src/i18n/messages`, one for each of en-GB, fr-FR, de-DE, es-ES and
  it-IT. en-GB is the reference the others follow.
- The locale is the one the settings name (`docs/settings.md`). With
  "browser", the default, it comes from the browser's languages, taken in
  order of preference: the first that names a locale exactly, or else shares its
  language, decides (`fr-CA` gives fr-FR, even ahead of an exact `de-DE`).
  With no match, en-GB. The page's `lang` is set to it. A change shows with
  no reload.
- Messages use ICU syntax: `{name}`, `{n, plural, …}`, `{x, select, …}`.
  Write apostrophes as `’`: a straight one starts a quotation in ICU.
- An error's message is `errors.<CODE>`, given the error's parameters.
  `ErrorDetails` (`web/src/errors`) is the one way to show an error: the
  message, then the trace id with a button that copies it.
- Three checks keep the files whole:
  - the type check: every key a component uses must be in en-GB, which has
    a message for every code an `ApiError` can have;
  - `web/src/i18n/messages.test.ts`: every locale has exactly en-GB's keys,
    each message parses, and each has the same placeholders and the same
    options in each `plural` and `select`;
  - the lint rule `nommie/no-literal-text` (`web/eslint-rules`), which
    refuses text written directly in a component, and text written
    directly into an attribute a person reads or hears, such as `alt`,
    `title`, `placeholder` and `aria-label`. A string with no letters is
    allowed. Text put together in code and then shown is not seen by the
    rule.
- Development-only tools, in `web/src/dev`, are not translated: the rule
  does not apply there, and their words stay out of the message files.
- A new message is added to all five files in the same change.

## Styles

- Each component has its styles beside it in a CSS Module.
- Every colour, space, size and radius is a custom property in
  `web/src/styles/tokens.css`, and components use only those. A colour gives
  its light and its dark value with `light-dark()`; the root's
  `color-scheme` chooses: the setting's light or dark, else the device's
  (`docs/settings.md`).
- **The setting reaches the colours through the stylesheet.** The root's
  `data-scheme` selects a rule in `tokens.css` that sets `color-scheme`.
  The build, for browsers older than `light-dark()`, compiles every
  `light-dark()` into switches that follow only the `color-scheme` rules in
  the stylesheet and the device's scheme, so an inline `color-scheme` set
  by script would change no colour. `scripts/check-prod-build` fails
  unless the built CSS holds both rules.
- **Three themes**, each with a light and a dark scheme. Standard is the
  `:root` block: pale green-grey with an orange accent in light, deep green
  with a green accent in dark. High Roller (deep red and gold) and Oldtime
  (burgundy and cream) are each one block after it, selected by the root's
  `data-theme` (`docs/settings.md`), and set only the colours they change;
  every other token is Standard's. A new colour goes in the `:root` block,
  and in a theme's block only where that theme needs its own value.
- `web/src/styles/colours.test.ts` reads `tokens.css` as text and checks,
  for every theme in both schemes, that text and muted text stand out from
  the background, surface and muted colours by 4.5 to 1, the focus ring by
  3 to 1, and the text of a button from the accent by 4.5 to 1. A theme's
  block must keep the selector `:root[data-theme="<theme>"]` and write each
  colour as `light-dark()` for the test to read it. Where the accent is
  dark, as in High Roller's and Oldtime's light schemes, a button's text is
  light.
- **The accent as text** (a name, a score, a symbol, a kicker) is
  `--color-accent-strong`, which the same test holds to 4.5 to 1 against
  the page's three grounds. The accent itself stays for fills, borders and
  glows. Standard's light orange is too pale to read, so its strong colour
  is a deeper orange; in every other theme and scheme it equals the accent,
  and each theme sets it, so that none takes Standard's orange.
- **Oldtime's touches**, all under its selector, so that the other themes
  download nothing of them: the large titles in Righteous, in capitals, by
  composing `title` from `web/src/styles/title.module.css` (every heading at
  `--font-size-title` or `--font-size-display`, and the brand's word, does);
  a moving film grain over everything but an open modal dialog, still under
  `prefers-reduced-motion`; and a pentagram over the page's content, under
  the grain, at 8% of the accent and drawn as a mask over it
  (`web/src/styles/oldtime.css`). The game room hides the page's pentagram
  and has its own behind the table (`docs/game-room.md`). The font's files and
  licence are in `web/src/styles/fonts/`. A file the page uses is imported
  from under `web/src`, so that the build puts it in `assets/`: the
  published site has only that folder and `index.html`.
- The card's sizes are not tokens: the table's layout computes them for the
  space it has. The card keeps a white face in both schemes, and the same
  test checks the contrast against both
  ends of its shading: 4.5 to 1 for the ranks, which are text, and 3 to 1
  for the suits' symbols, which are graphics.
- Buttons take their look from `web/src/styles/controls.module.css`:
  `button` filled with the accent, `quiet` an outline on the surface, and
  `danger` filled with the danger colour. The game room's quick actions are
  tiles instead (`docs/game-room.md`).
- **Nothing changes at a set width or height of the window.** A component
  changes by the space it has, and smoothly where it can: sizes scale
  between a least and a most, and what does not fit gives way by the
  space and the words, as the strip above the hand does
  (`docs/game-room.md`). The table's arrangements follow from what fits
  (`docs/table-layout.md`).

## The content policy

Caddy sends a content policy with every page (`deploy/Caddyfile`), and a
browser refuses whatever it does not list. The dev server sends none, so
what the policy blocks shows first on local staging, or in
`scripts/check-prod-build`.

- Scripts, styles, fonts and calls come from the site itself. A picture may
  also be a `data:` address. Anything new, such as a frame, a worker, a sound
  or another site's address, needs a directive of its own.
- No `<style>` element, and no `style` attribute in markup or set as text.
  React's `style` property is allowed: it sets the style from script.
- No script in the page but the one in `web/index.html` that sets the theme
  before the first paint. The policy names it by its hash, so any change to
  it, a space included, changes the hash in `deploy/Caddyfile`:
  `scripts/check-prod-build`, which `scripts/lint` runs, fails and prints the
  new one. A page loaded while a deploy changes the two shows the theme a
  moment late.

## Paged lists

The finished games (`docs/history.md`), the admin's users and the audit
log (`docs/admin.md`) are lists fetched a page at a time, by one shared
code in `web/src/paging` and `web/src/live/retried.ts`.

- `usePagedList(key, fetchPage)` holds the items listed, whether a further
  page exists, `showMore` and `update`, which maps the items in place.
  `key` names the list: a new one stops whatever is out, lists nothing
  until its own first page, and fetches it. `fetchPage(pageToken, signal)`
  is read when a page is asked for, so it may be made anew on each render.
- **Fetched on opening, never refreshed.** Each opening asks afresh and
  shows the loading line meanwhile. Nothing is kept between visits.
- **Every failure but `UNAUTHENTICATED` and `CLIENT_TOO_OLD` is retried**
  by the back-off (`retried`, held in `Services`), with the same arguments,
  until it is answered: the place keeps its loading state, and the
  reconnecting indicator reports the failure (`docs/live-state.md`). Either
  of those two ends it; the session shows sign-in or the reload screen.
- **Leaving stops it.** Unmounting, or a new `key`, aborts the request and
  its retries, and an answer that arrives later is ignored.
- `ShowMore` is the button under a list. While its request is out it is
  disabled and reads "Loading…". When it goes after an answer, the focus
  moves to the first item added, or the last listed when none was, by the
  page's `focusItem(index)`; while it stays, the focus is put back on it.
  Focus the person has moved elsewhere meanwhile is left where it is.

## Toasts

- Toasts appear in one corner of the screen, at the bottom on the right, at
  every size.
- A failed action is reported with `toasts.showError(error)`, except a
  setting's, shown on its card (`docs/settings.md`). An error toast
  shows the error as `ErrorDetails` does, is an alert, and stays until it
  is dismissed.
- Something that happened is said with `toasts.showNotice(notice)`: a key
  of the `notice` messages and its parameters. A notice is announced
  politely (`role="status"`) and goes by itself `NOTICE_MS` (5 s) after it
  appeared, by the app's clock, or sooner when dismissed. A success raises
  none, since what is on screen shows it, except a setting saved
  (`docs/settings.md`): the change shows before it is stored.
- A page that cannot load at all shows its error in the page, with a button
  to try again, and raises no toast. The paged lists (see "Paged lists")
  are the exception: they are retried after every failure and show no
  error, so they heal themselves as the live lists do.
- The offer to reload a newer page ("A newer page") and the reconnecting
  indicator share the corner, below the toasts, the indicator last
  (`docs/live-state.md`). A stream's failure is reported there, not by a
  toast.

## Accessibility

Every part of the app keeps to three rules:

- **Reduced motion is honoured.** Under the system's reduced-motion
  setting, movement is replaced by simple appearance.
- **The keyboard's order is the screen's.** The focus moves through
  controls in the order they are seen.
- **Everything can be done from the keyboard alone,** playing a card and
  bidding included (`docs/game-room.md`).

## Testing

Tests replace only the server, and use the real components, helpers and
connection code (`docs/testing.md` has the general rules).

- `createFakeServer(handlers)` (`web/src/test/fakeServer.ts`) is a server on
  Connect's in-memory transport. A test writes its answers as handlers of
  the generated services; a method without one answers "unimplemented".
  `received` lists every call it got, with the trace id, compatibility
  number and build id it carried. While
  `offline` is true, every call fails as the browser's `fetch` does when no
  answer arrives, and `dropStreams()` fails the streams already open.
  `serverError(code, params)` is an error as the server's code answers it,
  for a handler to throw; `aUser()` makes a user and `someSettings(fields)`
  settings, the page's defaults with whatever a test names. Streams a test drives, and
  the fake clock, are in `docs/live-state.md`.
- `web/src/test/finishedGames.ts` has `noFinishedGames`, a
  `ListFinishedGames` handler that answers no games, which every test
  that opens the lobby needs, and `finishedGameEntry(fields)`, a finished
  game with whatever a test does not name filled in. `web/src/test/admin.ts`
  has `anAdminUser(fields)` and `anAuditEntry(fields)`, likewise, used by the
  admin gallery too.
- `renderApp({ server, path, languages, signOut, storage, scheme, build,
  publishedBuild })` (`web/src/test/renderApp.tsx`) starts the whole app on
  the fake, at an address, in React's strict mode as the page does, and
  returns the sign-out call, the page's reload and the read of the
  published build id as mocks, the fake clock and wake-ups the app was given,
  the storage, and `setScheme(scheme)`, which changes the device's colour
  scheme. Without `storage` it makes an empty in-memory one
  (`web/src/test/memoryStorage.ts`, which also has one that throws on every
  call); the device's scheme is light unless `scheme` says otherwise. The
  page's build id is `TEST_BUILD` unless `build` gives another, and the
  read answers `TEST_BUILD` unless `publishedBuild` says otherwise. `t` gives the en-GB text
  of a message, so that a test finds what is on screen without repeating its
  wording.
- jsdom lays nothing out, so tests have a stand-in `ResizeObserver`
  (`web/src/test/resizeObserver.ts`) that reports 1024 by 700 pixels for
  every element, or the size `setObservedSize` gives before rendering.
- Styles are left out of tests: a CSS file imports as nothing, except the
  tokens imported as text (`tokens.css?raw`).
- Pure functions are tested directly.
