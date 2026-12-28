# The web app

How the front end is put together, and the one way each thing is done. The
code is under `web/`. The game room is in `docs/game-room.md`, the streams
and the reconnecting indicator in `docs/live-state.md`, the API in
`docs/api.md` and sign-in in `docs/sign-in.md`.

## Running it

In the main checkout, first copy `.env.example` to `.env`. Then run
`just dev`, which starts Postgres, the server, the fake identity provider and
the front-end dev server, and open `PUBLIC_URL` (`http://localhost:5173`
there). `just run`, `just fakeidp` and `just run-web` run each program alone,
to restart one by itself. The schema is applied, never reset: after a change
to the schema file run `just db-reset`, which loses the data.

The dev server passes everything under `/api` to the Go server, so that the
page and the API share one origin, as they do behind Caddy. `PUBLIC_URL` must
therefore be the dev server's address: sign-in comes back to it, the session
cookie is named after its port, and the server refuses a change from any
other origin.

## The one way each thing is done

- **The app starts** through `createApp` (`web/src/app/createApp.tsx`), which
  is handed everything from outside: how calls reach the server, the clock,
  the storage, the device's scheme. A test hands it fakes.
- **Components reach what it made** through `useServices()`, and the user
  through `useUser()`: a page is shown only to someone signed in.
- **Every call goes through the clients of `createApi`,** and every failure
  is an `ApiError` (`web/src/api/apiError.ts`).
- **Every request that is not a stream has a time limit,** through `limited`
  (`web/src/api/limited.ts`): the clients' calls, and each plain `fetch`,
  which must use it too. One that runs out fails as `TIMEOUT`, and the server
  may still have done what was asked: creating a game has no key to recognise
  a repeat by, so a second try may make a second game.
- **Signed out and too old are handled in one place each:** the client tells
  the session, which replaces the page. No other code reacts to
  `UNAUTHENTICATED` or `CLIENT_TOO_OLD`. `SERVICE_UNAVAILABLE`, `TIMEOUT` and
  `NETWORK_ERROR` never mean signed out.
- **The page never reloads itself,** so that nothing is lost unasked and a
  fault that refused every page cannot loop.
- **A route** is added in `web/src/app/router.tsx` as a child of the root
  route. The admin pages are flat routes, not children of an `/admin` layout,
  so that an unknown address under `/admin` shows the not-found page.
- **A page's name** comes from `usePlace` (`web/src/app/place.ts`), by its
  address: a new route needs its name there. The header's trail, the
  window's title and the name a screen reader hears all use it.
- **A list fetched a page at a time** uses `usePagedList` and `ShowMore`
  (`web/src/paging`). It is fetched on opening, never refreshed, and retried
  until answered with no error shown.
- **A menu** is a disclosure (`web/src/app/Disclosure.tsx`), not an ARIA menu.

## A newer page

The page offers a reload when the published page's build id differs from its
own (`web/src/live/update.ts`; ADR 57 has the reasons). A deploy publishes the
page last, so the reconnect it causes comes before the new page exists: a tab
kept in front through a deploy is offered the reload at its next wake-up or
reconnect.

## Text and languages

- **Every word on screen comes from the message files** in
  `web/src/i18n/messages`. en-GB is the reference, and a new message is added
  to all five files in the same change. The type check,
  `web/src/i18n/messages.test.ts` and the lint rule `nommie/no-literal-text`
  keep them whole. The rule does not see text put together in code.
- Messages use ICU syntax. Write apostrophes as `’`: a straight one starts a
  quotation in ICU.
- An error's message is `errors.<CODE>`, given the error's parameters.
- Development-only tools, in `web/src/dev`, are not translated.

## Styles

- Each component has its styles beside it in a CSS Module, and uses only the
  colours, spaces, sizes and radii of `web/src/styles/tokens.css`. The card's
  sizes are not tokens: the table's layout computes them.
- **The colour scheme reaches the colours through the stylesheet.** The
  root's `data-scheme` selects a rule in `tokens.css` that sets
  `color-scheme`. The build, for browsers older than `light-dark()`, compiles
  every `light-dark()` into switches that follow only the `color-scheme` rules
  in the stylesheet and the device's scheme, so an inline `color-scheme` set
  by script would change no colour.
- **Themes.** Standard is the `:root` block. Each other theme is one block
  after it that sets only the colours it changes. A new colour goes in the
  `:root` block, and in a theme's block only where that theme needs its own
  value. `web/src/styles/colours.test.ts` checks contrast in every theme and
  scheme; it reads the file as text, so a theme's block must keep the
  selector `:root[data-theme="<theme>"]` and write each colour as
  `light-dark()`.
- **The accent as text** is `--color-accent-strong`. The accent itself is for
  fills, borders and glows, and is too pale to read in one theme. Each theme
  sets both, so that none takes Standard's.
- What only one theme uses is under its selector, so that the others
  download nothing of it.
- **A file the page uses is imported from under `web/src`,** so that the
  build puts it in `assets/`: the published site has only that folder and
  `index.html`.
- **Every page is at most `--page-width` wide,** as the header and the table
  are, so that nothing changes width from one page to the next. The settings
  are narrower, and sign-in, which has no header, fills the window.
- **Nothing changes at a set width or height of the window.** A component
  changes by the space it has, and smoothly where it can: sizes scale
  between a least and a most, and what does not fit gives way by the space and
  the words.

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

## What is reported where

- A failed action raises an error toast, which stays until dismissed. A
  setting's failure shows on its card, and a dialog's in the dialog, which a
  toast would lie behind.
- A success raises no notice, since what is on screen shows it, except a
  setting saved: the change shows before it is stored.
- A stream's failure, and a paged list's, is reported by the reconnecting
  indicator alone.
- A page that cannot load at all shows its error in the page, with a button
  to try again.
- A page that crashes while rendering is replaced by a card that offers a
  reload (`web/src/app/Crashed.tsx`), and the header stays. The toasts are
  outside the router, so a crash in one is not caught. Nothing tells the
  server of a crash.

## Accessibility

Every part of the app keeps to these rules:

- **Reduced motion is honoured.** Under the system's reduced-motion
  setting, movement is replaced by simple appearance.
- **The keyboard's order is the screen's.** The focus moves through
  controls in the order they are seen.
- **Everything can be done from the keyboard alone,** playing a card and
  bidding included.
- **Moving to another page puts the focus at its start,** unless the page has
  placed it itself (`web/src/app/PageFrame.tsx`). A page that wants the focus
  elsewhere takes it as it mounts, or later if `focusIsFree`
  (`web/src/app/focus.ts`) says no control has it.
- **A dialog gives the focus back to what opened it.** Its owner names that
  control as `opener`. An owner cannot do it itself: the page behind an open
  dialog takes no focus. jsdom does not show this, so
  `web/e2e/dialogFocus.spec.ts` checks it in a browser.
- **A game's room has one live region.** `docs/game-room.md`, "What a screen
  reader hears", says why nothing else there may be one.

## Testing

Tests replace only the server, and use the real components, helpers and
connection code. `renderApp` (`web/src/test/renderApp.tsx`) starts the whole
app on `createFakeServer` (`web/src/test/fakeServer.ts`), and its `t` gives
the en-GB text of a message, so that a test does not repeat its wording.

- jsdom lays nothing out: every element is reported as 1024 by 700 pixels, or
  the size `setObservedSize` gives before rendering.
- Styles are left out of tests: a CSS file imports as nothing, except the
  tokens imported as text (`tokens.css?raw`).
