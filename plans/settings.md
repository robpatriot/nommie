# Settings, on the standard theme

## Goal

Give a signed-in person a settings page, and make every setting but the
theme take effect: the language, the colour scheme, playing a card at one
press, and the pauses. The person's account (their name, their admin flag
and their settings) is kept current from the user stream, so a change made
in one tab or on one device shows in every other without a reload. The
choice of theme is left to the themes' own unit: the page offers none and
the stored theme is ignored.

Only the front end changes. The API is built: `GetMe`, `SetSetting` and the
`account` message of `WatchUser` (`proto/nommie/v1/user.proto`,
`docs/api.md`, `docs/live-updates.md`).

## Acceptance criteria

Each is shown by a test of the whole app on the fake server
(`renderApp`, `createFakeServer`) unless it names another check. "The
settings" means the `Settings` message. "Shown" means what the page acts on
and what the settings page's controls display.

### The account from the server

1. The settings `GetMe` answers with are in force from the first draw of
   the signed-in page: with `pause_between_tricks` false in `GetMe`'s
   answer, a completed trick is not held.
2. An `account` message on the user stream replaces the user and the
   settings. After one with another display name, the account menu shows
   the new name and the account button its initials, with no reload. After
   one with another setting, that setting is in force and the settings
   page's control shows it.
3. `GetMe` answering with no `settings`, and a setting whose enum is
   unspecified, give that setting's default: colour scheme system, language
   browser, confirm card play on, pause 2000 ms, both pause boxes ticked.

### Changing a setting

4. Changing a control shows the new value at once, before `SetSetting`
   answers, and sends one `SetSetting` naming that setting alone.
5. Calls for one setting go one at a time. A setting changed again while
   its call is unanswered sends nothing until the answer; then one call
   goes with the newest value, however many changes were made meanwhile.
   From system, three quick changes of the colour scheme to dark, light
   and system, all before the first answer, send two calls: dark, then
   system. A newest value equal to the one just answered for is not sent:
   dark, light and dark send one call.
6. While a setting has a call unanswered or a value waiting to go, an
   `account` message that names another value for that setting does not
   change what is shown for it; the same message's other settings are
   shown.
7. When a setting's last call has answered and none waits, the setting
   shown is the server's: the latest of that answer and the `account`
   messages, by order of arrival.
8. When `SetSetting` fails, the setting returns to the server's value, a
   value waiting to go for that setting is dropped unsent, and one error
   toast is raised. A failure with `UNAUTHENTICATED` raises no toast.
9. Changes to different settings do not wait for each other: two settings
   changed one after the other have both calls sent before either answers.
10. After signing out, an answer to a call sent before it changes nothing.

### The settings page

11. `/settings` shows, to someone signed in, a page with a level-one
    heading "Settings" and four cards in this order: colour scheme,
    language, card confirmation, pauses. No control offers a theme.
12. The account menu holds a link "Settings", above "Sign out", that goes
    to `/settings` and closes the menu. On `/settings` the header's trail
    reads "Lobby / Settings", with "Lobby" a link to `/`.
13. **Colour scheme:** three buttons, Light, Dark and "Use system default",
    in a group named by the card's title. The one in force has
    `aria-pressed="true"`. Pressing one sends `colour_scheme`.
14. With system in force, a line under the group says which scheme the
    device gives ("Using your system default: Dark"), and follows a change
    of the device's scheme while the page is open. With light or dark in
    force there is no such line.
15. **Language:** six buttons with `aria-pressed`, one for each locale and
    "Use browser default". Each locale's button reads the language's own
    name whatever language is shown ("English (UK)", "Français", "Deutsch",
    "Español", "Italiano") and, beneath, its name in the language shown:
    in en-GB "English", "French", "German", "Spanish" and "Italian".
    Pressing one sends `locale`.
16. With browser in force, a line under the group names, by its own name,
    the language the browser's languages give ("Using your device
    language: Français"). With a locale in force there is no such line.
17. **Card confirmation:** one control with `role="switch"` and
    `aria-checked`, checked when cards are confirmed. Pressing it sends
    `confirm_card_play` with the opposite value. Its title and description
    say which way it now stands.
18. **Pauses:** a text field for the length in seconds and two checkboxes,
    "Pause after each trick" and "Pause at the end of each round".
    A checkbox sends `pause_between_tricks` or `pause_at_round_end` when
    changed.
19. The length field shows the pause in seconds with at most one decimal
    place and no trailing zero (2000 ms is "2", 1500 ms is "1.5"), with the
    decimal mark of the language shown ("1,5" in fr-FR).
20. The length is sent on Enter and on leaving the field, as `pause_ms` in
    whole milliseconds ("1.5" and "1,5" both send 1500, "0" sends 0, "10"
    sends 10000). Text that gives the value already in force sends nothing.
21. Text that is valid is: optional spaces round one or two digits,
    optionally followed by "." or "," and one digit, giving at most 10.
    Anything else ("", "abc", "1.25", "10.5", "11", "-1", ".5") sends
    nothing on Enter or on leaving: the field keeps the text, has
    `aria-invalid="true"`, and a message beneath, tied to the field with
    `aria-describedby`, says what is accepted. The mark and the message go
    at the next edit of the field.
22. The field holds either the person's text or none. It holds their text
    from the first edit until a valid Enter or leaving; flagged text is
    still theirs and stays. With none, it shows the length in force,
    formatted as in criterion 19, and follows a new length from the server
    and a change of language. While it holds their text, neither changes
    it. A valid Enter or leaving ends their text whether or not a call was
    sent, so " 1.5 " then reads "1.5" and "02" reads "2".
23. No control is ever disabled, and no "Saving" text appears.

### The language

24. With a locale in force, every word on the page is in it and the
    document's `lang` is that locale; with browser in force, both follow
    the browser's languages as now (`pickLocale`). A change, the person's
    own or one from the stream, shows with no reload, on whatever page is
    open.

### The colour scheme

25. With light or dark in force, the root element's inline `color-scheme`
    is that word; with system, it is not set. A change shows with no
    reload.

### The browser's copy

26. While someone is signed in, `localStorage` holds the colour scheme
    shown under `nommie.colour_scheme` (`light` or `dark`; no entry for
    system) and the locale shown under `nommie.locale` (a locale's code,
    such as `fr-FR`; no entry for browser), and each follows every change.
27. An app started with `nommie.locale` holding a locale's code shows the
    loading line in that language before `GetMe` answers; with
    `nommie.colour_scheme` holding `light` or `dark`, the root's
    `color-scheme` is set before `GetMe` answers. Any other content of
    either entry is ignored.
28. When the session becomes signed out, by "Sign out" or by any call
    failing with `UNAUTHENTICATED`, both entries are removed, the root's
    `color-scheme` is unset and the sign-in page is in the browser's
    language. Each open tab does this for itself when it learns that it is
    signed out. A `GetMe` that fails for another reason (the page that
    says the app could not start) leaves the copy and what it set alone.
29. A `localStorage` that throws on every read and write changes nothing
    else: the app starts and settings work.
30. The script in the head of `web/index.html`, run in a document whose
    `localStorage` holds `nommie.colour_scheme` as `dark`, sets the root's
    inline `color-scheme` to `dark`; with `light`, to `light`; with no
    entry, another value, or a `localStorage` that throws, it sets nothing
    and throws nothing. Shown by a unit test that takes the script's text
    from the file.

### Playing a card at one press

31. With confirm card play off, during play the strip above the hand has no
    button. Pressing a card the viewer may play, by pointer or from the
    keyboard, plays it at once: the move is sent and the card drawn in the
    trick as a pending move is now. No card is ever raised as chosen.
32. In the button's place the strip has a status line, announced politely
    (`aria-live="polite"`), reading, by the first that holds:
    "Playing…" while the viewer's card is pending; "Pausing…" where the
    button would read it; "Tap a legal card to play immediately" when the
    viewer may play; "Waiting for {name}" where the button would read it;
    otherwise nothing. Like the button, it is absent outside play and while
    a round's last trick is held.
33. "Any card" shows as now in both modes.
34. With confirm card play on, the hand behaves as it does today.
35. When the setting changes while the table is on screen, the hand
    follows at once. A card chosen when confirmation goes off is put back,
    and is not chosen when confirmation comes on again.

### The pauses

36. A hold lasts the pause length in force when it starts; a length of 0
    holds nothing; each box unticked stops its kind of hold. A change of
    any of the three applies from the next hold that would start, with no
    reload, and neither ends nor lengthens a hold already running.

### Checks

37. Every new message is in all five locale files, and
    `web/src/i18n/messages.test.ts` passes.
38. `scripts/test frontend`, `scripts/generate --check` and `scripts/vuln`
    pass.

## Decisions

None of these is marked ADR: each is cheap to reverse and shown by the
code and `docs/settings.md`.

1. **The browser keeps a copy of the colour scheme and the locale** in
   `localStorage`, as a hint for the moments before `GetMe` answers. The
   server remains the authority: the copy is overwritten by whatever the
   server says. A short inline script in the head of `index.html` applies
   the colour scheme before the first paint; the app reads the locale as
   it starts.
   - Why: the page is static and paints before `GetMe` answers. Without
     the copy, a person who chose dark on a light device sees a light flash
     on every load, and the loading line in the browser's language.
   - Rejected: keeping nothing (the flash). A cookie for the locale, as v2
     had: v2's server rendered the page and needed it; nothing here reads
     cookies before the page runs. Listening to the `storage` event to keep
     tabs in step, as v2 did: the `account` message already does that for
     every tab and device.
2. **Signed out, the page shows the defaults.** Becoming signed out,
   however it happens, removes the copy: the sign-in page follows the
   device's scheme and the browser's language. One rule covers "Sign out"
   and a session that ended.
   - Why: v2 did so, and a shared computer keeps nothing of the last
     person's choices.
   - Rejected: keeping the last choices after signing out.
3. **The page's own change is held beside the server's settings and laid
   on top when read,** as a pending move is. The server's settings are
   written only by the server: `GetMe`, `SetSetting`'s answer and the
   `account` message. A change is held for its one setting until its last
   call answers. Calls for one setting go one at a time, and only the
   newest value waits.
   - Why: a change shows at once, and the tab's own change coming back on
     the stream cannot flick a control pressed twice quickly to its first
     value.
   - Accepted: an `account` message read before the last change but
     delivered after its answer shows the older value until the next
     message. Closing that needs a version on the settings, which
     `SetSetting` deliberately lacks (`docs/adr/0002-one-call-sets-one-setting.md`).
   - Rejected: disabling a control until the server answers, as v2 did:
     every change waits a round trip and the control greys at each press.
4. **A failed change is an error toast,** like every failed action, and the
   setting returns to the server's value. It is not retried. There is no
   "Saving…" line and no error line in a card.
   - Rejected: v2's line under each control for saving and for failure: a
     second place for errors beside the toast.
5. **Two of v2's status lines are kept,** those that say what the control
   does not: what "system" resolves to and what "browser" resolves to.
6. **Each language is listed under its own name,** with its name in the
   language shown beneath. v2 gave both in the language shown.
   - Why: someone in a language they cannot read can find their own.
7. **An invalid pause length is flagged and the text kept,** never put
   back to the saved value as v2 did: what a person types is not changed
   for them, as with a bid. Either "." or "," is the decimal mark. An
   empty field is invalid: the setting has no "default" state.
8. **The display name gets no field in this unit.** The settings page
   would be its home, but the unit is large enough. It is recorded in
   `docs/setup/frontend-stream.md` as a point to raise.
9. **The status line of one-press play takes the button's place in the
   strip,** not a second line under the title. The strip is one line high
   (`handStripHeight` in `web/src/table/layout.ts`), and the table's layout
   must not depend on a setting. v2 hid the line under 400 px; here it
   always shows, cut short with an ellipsis where it does not fit, and the
   title and the note give way round it as they do round the button.
   - To judge by eye in the table gallery once built.
10. **The settings are not fetched with TanStack Query.** They arrive with
    `GetMe` and on the user stream, and `SetSetting` is sent by the
    settings' own object. TanStack Query is still added by the history's
    unit. `docs/rewrite/decisions.md`, D-34, lists "settings" among what
    TanStack Query holds: this unit removes that word there.
11. **The settings page has a level-one heading, "Settings".** v2's page
    had only the cards' headings. Every other page here has one.
12. **No browser (Playwright) test is added.** The whole-app tests on the
    fake server cover the behaviour, and the head's script has its unit
    test. That `light-dark()` follows the root's `color-scheme` in a real
    browser is checked by eye once (Tasks).
13. **The theme is untouched.** The page shows no theme control, the
    stored theme is neither read nor copied to `localStorage`, and the
    head's script sets no theme.

## Affected

### Binding

- **Only `web/`, and documents, change.** No change to `proto/`, to
  generated code or to Go.
- **`createApp`'s options** (`web/src/app/createApp.tsx`):
  - `pauses` is removed. The pauses come from the settings alone; a test
    that wants other pauses answers `GetMe` with them. `renderApp` loses
    the option too, and `web/src/game/holds.test.tsx` is changed to match.
  - `storage?: Storage`, the browser's `localStorage` unless given.
  - `systemScheme?`, the device's scheme and its changes
    (`{ get(): "light" | "dark"; subscribe(listener): () => void }`), from
    `matchMedia("(prefers-color-scheme: dark)")` unless given. jsdom has
    no `matchMedia`, so `renderApp` always gives a fake.
  - `renderApp` takes `storage?: Storage` and `scheme?: "light" | "dark"`
    (the device's scheme at the start, light unless given). Without
    `storage` it makes an empty in-memory one for the test. A test of
    criterion 27 gives one already holding the entries, and a test of
    criterion 29 one whose every method throws. It returns the storage,
    and `setScheme(scheme)`, which changes the device's scheme and tells
    the subscribers.
- **The `localStorage` keys and values** are as in criterion 26, and the
  head's script and the app agree on `nommie.colour_scheme`.
- **The head's script** is inline, classic (not a module), before any
  stylesheet or module script, and does only what criterion 30 says.
- **The colour scheme is applied as the root element's inline
  `color-scheme`.** `tokens.css` is unchanged: its `light-dark()` values
  follow it.
- **The route** is `/settings`, added in `web/src/app/router.tsx`. The
  page's width is `--page-width-medium`.
- **One setting, one call:** the page never sends a `SetSettingRequest`
  that names no setting, and never sends `theme`.
- **`web/src/live/display.ts`:** `createDisplay` reads the pauses in force
  when a snapshot arrives. `holdFor` keeps its signature and stays pure.
  `DEFAULT_PAUSES` stays as it is, for the tests that hand pauses
  straight to `createDisplay` and `createGames`; the app no longer reads
  it, and the settings' defaults (criterion 3) are the store's own.
  `createGames` takes a function that returns the pauses in force, so
  `web/src/live/games.test.ts` and `web/src/live/roomActions.test.ts`
  change their call to match, and nothing else in them changes.
- **The table's layout does not change with any setting.** `layout.ts` is
  untouched.
- **Every word is in the message files,** in all five locales, except the
  five languages' own names, which are the same in every locale and are
  one message each, repeated unchanged in each file
  (`settings.language.own.en-GB` and so on), so that the lint rule and the
  messages' test still hold.
- **The look is v2's,** written afresh with this app's tokens and CSS
  Modules. The reference is `../nommie-v2/apps/frontend/app/settings/page.tsx`
  and, in `../nommie-v2/apps/frontend/components/`,
  `ColourSchemeSelector.tsx`, `LanguageSelector.tsx`,
  `CardConfirmationToggle.tsx` and `TrickDisplayDurationInput.tsx`; `docs/rewrite/v2-reference/v2-behaviour-ui.md`
  section 13 describes it. In short:
  - a single column of cards, each a rounded, bordered surface with the
    elevated shadow, holding a small upper-case kicker, a title (level
    two), a muted description and the control;
  - kickers: "Display" for colour scheme, "Language", and "Gameplay" for
    card confirmation and for pauses;
  - an option is a full-width rounded button: an emoji (🌞 light, 🌙 dark,
    🖥️ system, 🌐 browser; none for a language), a bold label over a small
    muted description, and at the right a filled accent circle with ✓ when
    in force, an empty ring when not. The one in force has the accent's
    border and tint;
  - "Use system default" and "Use browser default" come last, after a rule
    with "or" at its middle, with a dashed border when not in force;
  - the switch is one full-width button: title and description at the
    left, a pill with a knob at the right that slides when on;
  - the length field is a rounded text input (`inputMode="decimal"`) under
    its label, with a muted line of help ("0 means no pause");
  - emoji are decoration: `aria-hidden`.
  Differences from v2 are those in Decisions and no others. Anything else
  that seems worth changing is raised, not made.
- **English wording** is v2's where v2 has the message
  (`../nommie-v2/apps/frontend/messages/en-GB/settings.json`). Not
  carried over, and shown nowhere: everything under `theme` and
  `sections.display.theme`; every `status.saving`, `status.couldNotSave`
  and `status.usingPreference`; `cardConfirmation.status.saved`; all of
  `trickDisplayDuration`; and each language's `label` and `description`,
  replaced as criterion 15 says. These are new or changed:
  - page heading and menu link: "Settings";
  - pauses card: title "Pauses"; description "How long a completed trick
    stays on the table, and when."; field label "Length (seconds)"; help
    "0 means no pause."; invalid "Enter a number of seconds from 0 to 10,
    with at most one decimal place."; the boxes as in criterion 18;
  - one-press line: "Tap a legal card to play immediately".
  The four other locales are translated in the same change.

### Suggested shape

- **`web/src/settings/settings.ts`,** an object made outside React by
  `createApp`, like the session:

  ```ts
  /** One setting and its new value: the oneof of SetSettingRequest. */
  type Change = SetSettingRequest["setting"]; // less the undefined case

  interface SettingsStore {
    /** The server's settings with the page's own changes laid on top. */
    readonly get: () => Shown;
    readonly subscribe: (listener: () => void) => () => void;
    /** What the server says: GetMe, an account message. */
    readonly receive: (settings: Settings | undefined) => void;
    /** The person's change: shown at once and sent. */
    readonly change: (change: Change) => void;
    /** Signed out: the defaults, nothing pending, the copy removed. */
    readonly reset: () => void;
  }
  ```

  - `Shown` is a plain object with every enum resolved to a real value
    (`colourScheme: "system" | "light" | "dark"`,
    `locale: "browser" | Locale`, `confirmCardPlay`, `pauseMs`,
    `pauseBetweenTricks`, `pauseAtRoundEnd`), so no component handles an
    unspecified enum. `get` returns a new object only on a change.
  - Per setting (keyed by the oneof's case): the value in flight, and the
    value waiting if any. `change` sets the waiting value or starts a
    call; an answer calls `receive` with the answer's settings, then sends
    the waiting value unless it equals the value just answered for.
  - A generation counter, raised by `reset`, makes late answers no-ops.
  - It writes the copy to `storage` whenever `get` would change while
    signed in, and starts from the copy. Every storage call is inside
    `try`.
- **Wiring in `createApp`:**
  - `createSession` gains a way for the stream to replace the user
    (`setUser(user)`, ignored unless signed in), and `load` hands `GetMe`'s
    settings to the store before it publishes `signedIn`.
  - `createLiveUser` takes `onAccount(account)`, called for the `account`
    case; `createApp` passes one that calls `session.setUser` and
    `settings.receive`.
  - The session's subscriber that opens and closes the user stream also
    calls `settings.reset()` on `signedOut`.
  - A subscriber to the store sets or removes
    `document.documentElement.style.colorScheme`. Run it once at start,
    for the copy.
  - `createGames(api, toasts, live, () => pausesOf(settings.get()))`, with
    `PauseSettings` as it is (`seconds = pauseMs / 1000`).
  - `Services` gains `settings` and `systemScheme`; `services.ts` gains
    `useSettings()`.
  - `App` reads the locale from `useSettings()`:
    `shown.locale === "browser" ? pickLocale(languages) : shown.locale`,
    for `IntlProvider` and `lang`. `Services` also carries the browser's
    languages, for criterion 16.
- **`web/src/settings/SettingsPage.tsx`** with one component for each
  card and `SettingsPage.module.css`. An `OptionButton` shared by the two
  option groups. `parseSeconds(text): number | null` and
  `formatSeconds(ms, locale)` as pure functions in
  `web/src/settings/seconds.ts`, with direct tests.
- **`web/src/app/Header.tsx`:** the "Settings" `Link` in `AccountMenu`,
  using the disclosure's `close`; `Trail` generalised to take the last
  crumb's text, shown in the game room and on `/settings`
  (`useMatchRoute` or the router's location).
- **`web/src/table/Table.tsx`:** a `confirm: boolean` prop, passed from
  `GameRoom` through `PlayView` (default true, so the galleries and
  existing tests are unchanged). With it false, a playable card's
  `onChoose` calls `play` and `HandStrip` draws the line for the button.
  `chosenCard` is cleared when `confirm` is false.
  `web/src/dev/TableGallery.tsx` takes `?confirm=off`.
- **`web/index.html`:**

  ```html
  <script>
    try {
      var scheme = localStorage.getItem("nommie.colour_scheme");
      if (scheme === "light" || scheme === "dark") {
        document.documentElement.style.colorScheme = scheme;
      }
    } catch (e) {}
  </script>
  ```

  The test reads the file with Vite's `?raw` import, takes the text
  between the script tags and runs it with `new Function`.
- **Test helpers** (the implementation session's to write):
  `someSettings(fields)` beside `aUser` in `web/src/test/fakeServer.ts`,
  giving the defaults with whatever a test names; the in-memory storage
  and the fake scheme in `web/src/test/`.
- **Tests** go beside what they cover: `web/src/settings/*.test.tsx` for
  the store through the app and the page, `web/src/app/header.test.tsx`
  for the menu and the trail, `web/src/game/` for one-press play and the
  pauses.

### Documents

- New `docs/settings.md`: how the settings reach the page, the pending
  change laid on top and its one accepted flick, the browser's copy and
  the head's script, what signed out shows, and the pause field's rule.
  Link it from `docs/web-app.md` and from the map in
  `docs/architecture.md`.
- `docs/web-app.md`: `createApp`'s options and `useServices()`; the
  account menu's "Settings" and the trail; `/settings` under Pages; where
  the locale comes from; the colour scheme under Styles; the testing
  helpers.
- `docs/game-room.md`: one-press play and the status line; where the
  pauses come from.
- `docs/live-state.md`: the user stream's `account` message as the page
  uses it.
- `docs/rewrite/decisions.md`: D-34, remove "settings" from what TanStack
  Query holds.
- `docs/setup/frontend-stream.md`: settings done, the history next; move
  "Playing with confirmation off" out of the lines that wait for step 8;
  add under "Open in any step" the points to raise: the display name has
  no field; the theme control and the theme's place in the copy and the
  head's script come with the themes; the one-press line to judge by eye.
- `docs/setup/handover-to-claude-code.md`: the front end's status line
  and the order of work.

## Open questions

None.

## Tasks

- [ ] `web/src/settings/settings.ts`: the store, with the copy in storage
- [ ] `seconds.ts`: parsing and formatting the pause length
- [ ] `createApp`, `services.ts`, `session.ts`, `liveUser.ts`: the wiring,
      the new options, `pauses` removed
- [ ] `renderApp`, `fakeServer.ts` and the fakes for storage and the
      device's scheme; `holds.test.tsx` changed to set pauses by `GetMe`
- [ ] The locale and the colour scheme applied from the store
- [ ] `web/index.html`: the head's script
- [ ] `display.ts`, `games.ts`: pauses read when a hold could start
- [ ] The settings page, its route, the menu link and the trail
- [ ] One-press play in `Table.tsx`, passed down from `GameRoom`; the
      gallery's `?confirm=off`
- [ ] Messages in all five locales
- [ ] Tests from the acceptance criteria, by the test engineer; planted
      faults
- [ ] By eye, with `just dev`, in a real browser: choose dark on a light
      device and reload (no light flash); change the language and the
      scheme in one tab and watch a second; sign out (defaults return);
      the settings page at 320 px and in German; the one-press line in the
      table gallery at the smallest cards
- [ ] Documents, as listed
- [ ] `scripts/test frontend`, a second `scripts/generate` changing
      nothing, `scripts/vuln`
- [ ] Review by `code-reviewer`

## Notes
