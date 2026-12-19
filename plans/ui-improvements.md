# UI improvements: layout faults and small polish

## Goal

Fix the faults a review of the running app found, and make a set of small
improvements to look and workflow. Nothing here changes the API, the
server or the rules of play. The faults: the Light and Dark setting does
nothing in a production build; pages spread their parts down the window's
height and some fall short of their width; the guide leaves a wide empty
strip on the right; the lobby's stat tiles overflow on a phone; and a few
smaller layout slips. The improvements: a sign-in page with some presence,
History in the brand's menu, a clearer name for the score sheet's button,
less repetition on the setup screen, a destructive look for "Delete game",
and a trick area in the light scheme that is not plain grey.

## Acceptance criteria

"Screenshot check" means: run `just dev`, sign in through the fake
identity provider, and capture the named page with Playwright (headless
Chromium) at 1440 × 900 ("desktop"), 1440 × 1500 ("tall desktop") and
390 × 844 with `isMobile` ("phone"), and 320 × 640 with `isMobile`
("narrow phone"), in the dark scheme unless named. The
dev galleries (`/dev/table`, `/dev/setup`, `/dev/admin`, `/dev/history`,
`/dev/gameover`) may be used where they show the same component.

### Faults

1. **The Light and Dark setting works in a production build, in every
   browser.** With the device in the dark scheme and the setting on Light,
   a production build's body background is `--color-background`'s light
   value (`#e9f2f0` in Standard), and the other way round; with System it
   follows the device. Every theme is covered, since all use
   `light-dark()`. Shown three ways:
   - `settings/settings.test.tsx` reads the root's `data-scheme` where it
     reads the inline `color-scheme` today: `light` or `dark` for those
     settings, absent for System and absent once signed out (its existing
     signed-out cases), and the root's inline `color-scheme` empty
     throughout.
   - `settings/headScript.test.ts` reads `data-scheme` from its fake
     root's `dataset` in place of `style.colorScheme`: `light` or `dark`
     from the stored entry, absent for none or any other value. The fake
     root keeps its `style` field, and the test shows it stays empty.
   - `settings/settingsPage.test.tsx` changes only its cleanup, which
     removes `data-scheme` in place of the inline style.
   - `scripts/check-prod-build` fails unless the built CSS holds a rule
     whose selector is the root with `data-scheme` light and that sets
     `color-scheme: light`, and the same for dark. Its message names the
     cause: the setting reaches the colours only through those rules.
   - By hand, without staging: in Playwright with `colorScheme: "dark"`,
     `setContent` a page holding the built CSS, set `data-scheme="light"`
     on the root, and read the body's computed `background-color`: it is
     `rgb(233, 242, 240)`. Before the fix, with the inline style, it reads
     `rgb(10, 18, 16)`. Then the same with `colorScheme: "light"` and
     `data-scheme="dark"`.
2. **No page spreads its parts down the window.** On a tall desktop, the
   space between the parts of every page that is not the table in play
   (lobby, setup, Game Over, settings, history, guide, both admin pages,
   not found, the start failure, the reload screen, the loading line) is
   the page's gap and nothing more, and empty space falls below the last
   part. Sign-in is the one page with space above its card (criterion 11);
   inside the card the same holds. In particular (screenshot check):
   - the lobby's hero has no empty band under "Create game", and the
     "My games" panel ends its usual padding below its card or its empty
     message;
   - the admin pages' tabs are pills one line high, and the users' search
     field is one line high;
   - the history page's empty message is a box of its own padding, not a
     box that reaches the bottom of the window;
   - the not-found page's heading, text and link sit one gap apart.
3. **Every page has its full width up to its greatest.** At desktop, the
   admin pages, the history page and the not-found page are as wide as
   their width token (`--page-width-medium` or `--page-width`, less the
   page's side padding) whatever their content, and both admin tabs show
   the page at the same width. At phone, each is the window's width less
   the side padding.
4. **The guide's panels have no empty strip on the right.** At desktop,
   the guide's text, lists, examples, "Nommie in a nutshell" box, the
   rounds chart and the pictures' boxes reach the right-hand padding of
   their section; the pictures stay centred in their boxes. The guide's
   lead paragraph under its title does the same.
5. **The stat tiles fit their labels.** At narrow phone and phone, in
   en-GB and de-DE, no label of the stat tiles in the lobby's hero or the
   setup screen's hero (both from `styles/hero.module.css`) runs past its
   tile's border. The lobby cards' own tiles (`GameCard.module.css`) are
   not part of this criterion. The tiles may wrap two and one.
6. **A row of stat tiles lines up.** In the lobby's hero and the setup
   screen's hero, the tiles' figures in one row sit on one line across the row, whether or
   not a label wraps (for example "In progress" on one line beside "Seats
   available" on two).
7. **The score sheet's button sits in its caption's line.** In the side
   column, the button beside "Scores" does not cross the rule above the
   first row of the scores, at desktop and phone.
8. **The host's tile on a lobby card shows its marker whole.** With the
   host the viewer and the card's four tiles across, the "You" marker is
   shown whole (the name may be cut short with an ellipsis, the marker
   never), and with a long name too.
9. **The seat plates' pills show in the dark scheme.** On the table in
   the dark scheme, the "AI", "Bid" and "Won" pills of a seat plate have a
   visible background, as they do in the light scheme. A "Won" pill
   tinted for a bid made or missed keeps its tint.
10. **The not-found page's link looks like the app.** "Go to the lobby"
    has the look of a quiet button from `controls.module.css`, not the
    browser's default link colours, in both schemes.

### Improvements

11. **Sign-in is a centred card.** Signed out, the page shows a surface
    panel at most `--page-width` wide, centred horizontally, whose top is
    `clamp(var(--space-8), 15vh, 12rem)` below the window's top. In it, in
    order: the brand's mark and "Nommie" as a title, a `sign_in_error`
    message when there is one (where it is today, above the prompt), the
    sign-in prompt, and the "Sign in" button. The words and the link's
    address are unchanged. At phone the panel is the window's width less
    the page's side padding.
12. **History is in the brand's menu.** The brand's menu holds "Lobby",
    "Guide", "History" and, for an admin, "Admin", in that order.
    "History" links to `/history` and is marked current there.
13. **The score sheet's button says what it opens.** The message
    `table.history.button` (used by `table/Scoreboard.tsx`) takes, in each
    of the five locales, the same text as that locale's
    `table.history.title` ("Score sheet" in en-GB). No key is added or
    renamed. The guide's sentence that names the button follows, as
    `guide/GuidePage.tsx` passes `table.history.button` as `{history}`.
14. **The setup screen's seats say each thing once.** A seat card on the
    setup screen no longer has the "Human player", "AI player" or "Your
    seat" pills: the "You" and "AI" markers by the name already say them.
    The "Host" and "Open seat" pills stay. The messages
    `setup.seats.ai`, `setup.seats.human` and `setup.seats.yours` are
    removed from all five locales if nothing else uses them.
15. **"Delete game" looks destructive everywhere.** On the table's
    buttons (`game/TableActions.tsx`), the setup screen (`game/Setup.tsx`)
    and Game Over (`game/GameOver.tsx`), "Delete game" has the lobby
    card's "Delete" look today: the quiet button with a
    `--color-danger` border, text unchanged. The look is one shared class
    `danger` in `styles/controls.module.css`, which the lobby card's
    `.delete` composes in place of its own border rule; its
    `margin-left: auto` stays in `GameCard.module.css`. The lobby card
    looks as it does now. "Leave" keeps its look.
16. **The trick area in the light scheme is tinted, not grey.** In the
    light scheme, the table's trick area is a light tint of the theme's
    felt colour (green in Standard, red in High Roller, burgundy in
    Oldtime) instead of 25% black over white; the dark scheme is
    unchanged. The value lives in `table/Table.module.css`, not in
    `tokens.css`, so `web/src/styles/colours.test.ts` is unchanged and
    still passes. By screenshot check in the light scheme of each theme,
    the trick's labels (stacked table) and the pills in the area's corners
    read clearly against it; the area's tint is at most 15% of the felt
    colour, lighter than today's grey, so no text on it loses contrast.

### Checks

17. `scripts/test frontend --unit`, `scripts/lint`, `scripts/check-prod-build`,
    `scripts/generate` (a second run changes nothing) and `scripts/vuln`
    pass.

## Decisions

- **The scheme is chosen in the stylesheet, by a `data-scheme` attribute
  on the root, as the theme is by `data-theme`.** The app and the head
  script set `data-scheme` to `light` or `dark`, or remove it for System,
  and set no inline `color-scheme`. `tokens.css` keeps
  `:root { color-scheme: light dark }` and adds
  `:root[data-scheme="light"] { color-scheme: light }` and the same for
  dark. Reason: Vite's default target reaches browsers older than
  `light-dark()` (2024), so Lightning CSS replaces every `light-dark()`
  with variables, in the one stylesheet every browser gets. It switches
  them from the `color-scheme` rules it can see in the CSS and from the
  device's scheme, never from a style set by script, so today the setting
  changes the scrollbar and no colour, in the newest browsers too. Rules
  in the stylesheet are compiled with the right switches (checked with
  the build's Lightning CSS 1.33.0), and the attribute rules outweigh the
  device's by specificity. The setting then works whatever the target.
  - Rejected: raising `build.cssTarget` to the first releases with
    `light-dark()` (Chrome 123, Firefox 120, Safari 17.5) so the function
    ships as written. It leaves every older browser with no colours at
    all, and makes the setting's working hang on a build option.
  - Rejected: setting Lightning CSS's own variables from script. It ties
    the app to a minifier's internal names.
  - Rejected: writing every colour twice, under scheme selectors. It
    doubles every theme's block and breaks the colour test's reading of
    `light-dark()`.
  - The build target is unchanged. Not an ADR.
- **A page's grid packs its rows at the top** (`align-content: start`),
  rather than the root giving a page only its content's height. The root
  must keep giving the page the rest of the window, because the game room
  fills it.
- **A page's width is `width: min(100%, <its token>)`** (or the same with
  `box-sizing` and padding taken into account), because a grid item with
  `margin: 0 auto` shrinks to its content and `max-width` alone never
  makes it reach the token.
- **The guide's content fills its section**, rather than narrowing the
  guide's page to the text's 40 rem. The guide is a page of panels like
  settings, whose rows fill their panels; a 56 rem page with 40 rem
  content inside reads as a fault. Its lines are long at the widest, which
  the panels' padding softens.
- **Stat tiles line up by subgrid.** The row of tiles is a grid whose
  tiles span its three rows (`grid-template-rows: subgrid`), so a label
  that wraps lowers every figure in the row by the same amount. The tiles
  wrap to fewer across where their labels would not fit.
- **The "Delete game" danger look is one shared class**, moved from
  `GameCard.module.css` into `controls.module.css`, so that the four
  places cannot drift. It keeps today's look, border only: red text on
  every theme's surface is not covered by the colour test.
- **No new browser test.** Tests load no CSS, and a new layout test in
  `e2e --browser` would cost the `staging` job's time budget. The layout
  criteria are screenshot checks; criterion 1 is guarded by
  `scripts/check-prod-build`, which CI runs.

## Affected

### Binding

- The root's `data-scheme` attribute, values `light` and `dark`, set by
  `applyLook` in `web/src/app/createApp.tsx`, by the head script in
  `web/index.html` (from `nommie.colour_scheme`, as now) and by
  `applyGalleryLook` in `web/src/dev/galleryLook.ts` (from `&scheme=`,
  as now); removed for System, when signed out, and in a gallery whose
  address names no scheme, so a gallery still follows the device. No inline `color-scheme` is set anywhere.
  The stored setting and `localStorage` entry are unchanged.
- `web/src/styles/tokens.css`: the two `data-scheme` rules beside the
  `:root` block's `color-scheme`. The colour tokens are unchanged.
- `web/vite.config.ts` is unchanged.
- `scripts/check-prod-build`: the new failure of criterion 1, with a
  message that names the cause. It reads the CSS of the build it already
  makes in memory.
- Every page container listed under criterion 2 packs its rows at the
  top, and every one of them with a width token reaches it (criterion 3).
  The game room's table in play is unchanged.
- The brand's menu, the score sheet's button, the setup screen's seat
  cards and the room's buttons change as criteria 12 to 15 say, and
  nothing else in them.
- The message files: en-GB, fr-FR, de-DE, es-ES and it-IT change together.
- The colour test (`web/src/styles/colours.test.ts`) keeps passing,
  unchanged. No colour token is added.
- Documents: `docs/settings.md` (the colour scheme as the root's
  `data-scheme`, in the setting's entry, the head script and signing
  out), `docs/web-app.md` (under "Styles", the root's `data-scheme`
  choosing, and why the scheme is set in the stylesheet; the
  brand's menu, under "Who is signed in"; the sign-in page),
  `docs/game-room.md` (the score sheet's button, "Delete game", and the
  galleries' `&scheme=` entry, which `galleryLook.ts` now clears as
  `data-scheme`),
  `docs/lobby.md` and `docs/guide.md` where they describe what changed,
  and `docs/setup/frontend-stream.md` (remove the open points this unit
  settles: the host tile's squeezed marker. The setup stat cards'
  two-and-one wrapping at 320 px is not settled here and stays).

### Suggested shape

- `web/src/app/page.module.css`, `admin/AdminPage.module.css`,
  `history/HistoryPage.module.css`, `guide/GuidePage.module.css`,
  `lobby/LobbyPage.module.css`, `settings/SettingsPage.module.css`,
  `game/Setup.module.css`, `game/GameOver.module.css`: add
  `align-content: start` and `width: min(100%, var(--page-width…))` to
  each `.page`. `box-sizing: border-box` is already global
  (`styles/global.css`), so the padding sits inside that width.
- `guide/GuidePage.module.css`: drop `max-width: var(--page-width)` from
  `.lead`, `.text`, `.list`, `.example`, `.nutshell`, `.picture` and the
  rounds chart.
- `styles/hero.module.css`: the stats' row as a grid of tiles with
  `grid-template-rows: subgrid` and `grid-row: span 3`; columns
  `repeat(auto-fit, minmax(<least>, 1fr))` with a least width that holds
  the longest label word at the label's size (try `--stat-width`, and
  `overflow-wrap: break-word` on the label as the last resort).
- `table/Scoreboard.module.css`: the caption as a flex row with the
  button at its end, in place of the button's absolute position.
- `lobby/GameCard.module.css`: the host tile's `dd` as a flex row with
  the name `min-width: 0; overflow: hidden; text-overflow: ellipsis` and
  the marker `flex: none`.
- `table/SeatPlate.module.css`: the pills' background from
  `--color-marker` in place of 20% of `--color-shadow`.
- `table/Table.module.css`: the trick area's background as
  `light-dark(color-mix(in srgb, var(--color-felt-highlight) 12%, transparent), color-mix(in srgb, var(--color-shadow) 25%, transparent))`.
- `pages/NotFoundPage.tsx`: `className={controls.quiet}` on the link.
- `app/SignInView.tsx` and a new `app/SignInView.module.css`: the card.
  The brand's mark is the one `Header.tsx` draws.
- `app/Header.tsx`: the menu item, reusing the existing `history` message
  of the trail.
- `i18n/messages/*.json`: `table.history.button` takes each locale's
  `table.history.title`; the setup pills' keys go.
- `game/TableActions.tsx`, `game/Setup.tsx` and `game/GameOver.tsx`
  pass `className={controls.quiet}` to `DeleteButton`
  (`game/RoomButtons.tsx`); they pass `controls.danger` instead.
- Existing tests that this unit's changes break: run
  `scripts/test frontend --unit` after the code, and give each failing
  test file to the test engineer by name to update; it changes an
  existing test only when named. Likely: `app/header.test.tsx` and
  `app/adminHeader.test.tsx` (the brand's menu),
  `game/roundHistory.test.tsx` (the button's name), `game/setup.test.tsx`
  (the pills), `guide/guidePage.test.tsx`, and for criterion 1
  `settings/settings.test.tsx`, `settings/settingsPage.test.tsx` and
  `settings/headScript.test.ts` (the root's `data-scheme`).

## Open questions

None.

## Tasks

- [ ] Criterion 1: `data-scheme` in `tokens.css`, `createApp.tsx`, `index.html` and `dev/galleryLook.ts`, and the new check in `scripts/check-prod-build`
- [ ] Criteria 2 and 3: page containers pack at the top and take their width
- [ ] Criterion 4: the guide's content fills its sections
- [ ] Criteria 5 and 6: stat tiles fit and line up
- [ ] Criteria 7 to 10: scoreboard caption, host tile, seat pills, not-found link
- [ ] Criterion 11: sign-in card
- [ ] Criteria 12 and 13: History in the brand's menu, the score sheet's button
- [ ] Criterion 14: setup seat cards without the repeated pills
- [ ] Criterion 15: shared danger class on every "Delete game"
- [ ] Criterion 16: tinted trick area in the light scheme
- [ ] Tests from the acceptance criteria (test engineer), and updates to the named existing tests
- [ ] Screenshot checks of criteria 2 to 16 at the three sizes, both schemes, all three themes
- [ ] Documents as listed under Binding
- [ ] Criterion 17

## Notes
