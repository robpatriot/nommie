# Settings

How the page holds a person's settings. The store is
`web/src/settings/settings.ts`, made outside React, and the settings page
`web/src/settings/SettingsPage.tsx`; their comments describe both.

- **The server's settings come only from the server:** `GetMe`, handed to the
  store before the session says the person is signed in, so that the first
  page is drawn with them; the user stream's `account` messages; and the
  answer to `SetSetting`. The page's own change is laid on top until its last
  call answers.
- **A known limit.** `SetSetting` carries no version, so an `account` message
  read before the last change but delivered after its answer shows the older
  value until the next message.
- **The browser keeps a copy** of the colour scheme, the theme and the locale
  while someone is signed in, as a hint for the moments before `GetMe`
  answers. An inline script in the head of `web/index.html` puts the first
  two on the root element before the first paint, so that nothing flashes. It
  must stay a classic script, before any stylesheet or module.
- **No component reads the theme** but the settings page: every difference is
  in the styles (`docs/web-app.md`, "Styles").
- **The display name is not a setting.** It is the user, held by the session,
  and shows only once the server has stored it, since others see it.
