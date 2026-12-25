# Settings

A signed-in person's settings: the colour scheme, the theme, the language,
playing a card at one press, and the pauses. The settings page also sets
the display name and signs the person out of their other browsers. The API is `GetMe`, `SetSetting` and the
`account` message of `WatchUser` (`docs/api.md`).

## Where the page gets them

The store (`web/src/settings/settings.ts`) is made by `createApp`, outside
React, and read with `useSettings()`. Its `Shown` has every choice resolved:
a missing `Settings`, or an enum left unspecified, gives that setting's
default (system scheme, Standard theme, browser language, confirmation on, 2000 ms, both
pauses on).

- **The server's settings** come only from the server: `GetMe`, handed to
  the store before the session says the person is signed in, so the first
  page is drawn with them; each `account` message on the user stream, which
  also replaces the user in the session (the header's name and initials);
  and the answer to `SetSetting`.
- **The page's own change** is held beside them, for its one setting, and
  laid on top when read, as a pending move is. It shows at once and is
  sent as a `SetSetting` naming that setting alone. Calls for one setting go
  one at a time; while one is unanswered, only the newest value waits, and
  it goes once the answer arrives unless it equals the value just answered
  for. Different settings do not wait for each other. A change that leaves
  what is shown as it is sends nothing.
- While a change is held, an `account` message cannot move that setting:
  the tab's own change coming back cannot flick a control pressed twice
  quickly to its first value. Once the last call has answered, what shows
  is the latest of that answer and the `account` messages, by arrival. So an
  `account` message read before the last change but delivered after its
  answer shows the older value until the next message: `SetSetting` carries
  no version to tell them apart.
- **A stored change** raises a notice naming the setting, such as "Theme
  saved", once the call for its newest value answers. A setting has at
  most one: a new one replaces the one it has showing, and notices for
  other settings stay.
- **A failed change** returns the setting to the server's value, drops any
  value waiting, and shows the failure under the setting's control, with
  its trace id, until the setting next changes, here or on the server
  (nothing for `UNAUTHENTICATED`). It removes the setting's "saved" notice
  and raises no toast. A call that fails when the server already holds its
  value was stored, its answer lost: it raises the "saved" notice instead.
  It is not retried. No control is disabled while a call is out.
- **Signing out**, by "Sign out" or by any call failing `UNAUTHENTICATED`,
  resets the store: the defaults, nothing pending, no failure kept,
  answers still due ignored. The sign-in page so follows the device's
  scheme and the browser's language. A start that failed for another reason changes
  nothing.

## What each one does

- **Language:** with a locale chosen, the page and the document's `lang` are
  in it; with "browser", the browser's languages decide
  (`docs/web-app.md`, "Text and languages").
- **Colour scheme:** light or dark is set as the root element's
  `data-scheme` (`light`, `dark`), which rules in `tokens.css` turn into
  the root's `color-scheme`, which the tokens' `light-dark()` follow; with
  system it is absent and the device decides. No inline `color-scheme` is
  set: why is in `docs/web-app.md`, "Styles".
- **Theme:** High Roller and Oldtime are set as the root's `data-theme`
  (`high_roller`, `oldtime`); Standard has none. Every difference is in the
  styles (`docs/web-app.md`, "Styles"); no component reads the theme but
  the settings page. Theme and colour scheme are independent: each theme
  has a light and a dark look.
- **Card confirmation and pauses:** `docs/game-room.md`.

## The browser's copy

While someone is signed in, `localStorage` holds the colour scheme under
`nommie.colour_scheme` (`light` or `dark`; none for system), the theme
under `nommie.theme` (`high_roller` or `oldtime`; none for Standard) and the
locale
under `nommie.locale` (a locale's code; none for browser), following every
change. It is a hint for the moments before `GetMe` answers; the server's
settings overwrite it.

- The store starts from it, so the loading line is in the chosen language.
- An inline script in the head of `web/index.html` sets the root's
  `data-scheme` and `data-theme` from it before the first paint, so a dark
  choice on a light device, or a theme, does not flash. It reads only those
  two entries, each alone having its effect. It is classic, not a module, and sits before
  any stylesheet or module script.
- Any other content of an entry is ignored, and a storage that throws
  on every call changes nothing else.
- Signed out, every entry is removed and the root's `data-scheme` and
  `data-theme` are unset, so the sign-in page is in Standard. Each tab does this for itself when it learns it is signed out.

## The settings page

`/settings`, reached from the account menu, is one column of cards, at most
`--page-width-narrow` wide: display name, colour scheme, theme, language,
card confirmation, pauses and signed-in devices
(`web/src/settings/SettingsPage.tsx`).

- The colour scheme and the language are groups of buttons with
  `aria-pressed`, the default last after a rule with "or". With system or
  browser in force, a line says what it resolves to, following the device.
- The theme is a group of three buttons, Standard, High Roller and Oldtime,
  with no default set apart.
- Each language is listed under its own name, with its name in the language
  shown beneath, so that someone in a language they cannot read finds their
  own.
- Card confirmation is a switch (`role="switch"`).
- **The pause's length** is typed in seconds. Valid text is optional spaces
  round one or two digits, optionally followed by "." or "," and one digit,
  giving at most 10 (`web/src/settings/seconds.ts`). It is sent, in whole
  milliseconds, on Enter and on leaving the field. The field holds the
  person's text from their first edit until a valid Enter or leaving; text
  that is not valid is flagged (`aria-invalid` and a message tied with
  `aria-describedby`) and kept, never put back. With no text of theirs it
  shows the length in force, with the language's decimal mark.
- **The display name** is not a setting: it is the user, sent by
  `SetDisplayName` and held by the session, not the store. It is sent only
  by "Save" or Enter, never on leaving the field, since others see it.
  "Save" is disabled while the tidied text equals the name in force.
  Before sending, the page tidies the whitespace and checks the length, 1
  to 20 characters (`web/src/settings/displayName.ts`); a name outside it
  is flagged as the pause's length is, and not sent. Its tidying differs
  from the server's on a few rare whitespace characters; there the
  server's answer decides. The field holds the
  person's text from their first edit until a save succeeds, and is
  read-only while the call is out. The new name shows, in the header too,
  only once the server answers with it, with a "Display name saved"
  notice, as does a failed save when the name in force is already the one
  typed. Any other failure removes that notice, and shows under the field
  with its trace id, the text kept, and raises no toast. The server
  announces the name before it answers, so a save whose answer was lost may
  still have been stored: once the name in force is the one typed, the
  failure goes and the field follows the server again.
- **"Sign out everywhere else"** is no setting. It asks in a dialog, then
  makes the two calls of `docs/sign-in.md`, "Signing out everywhere else",
  each once however often confirm is pressed. While they are out the card's
  and the dialog's buttons read "Signing out…" and are disabled; cancelling
  closes the dialog and leaves the calls running. When both succeed a notice
  says so. A failure shows on the card with its trace id, until the button
  is next pressed; pressed again, it begins with the first call. If the
  person has left the page by then, a failure is an error toast, since
  silence would read as success. A 401 shows sign-in.
