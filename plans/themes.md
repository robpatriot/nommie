# The themes: Standard, High Roller and Oldtime

## Goal

A signed-in person chooses one of three themes on the settings page, and the
whole app takes its look at once, on every device and in every open tab.
Standard is today's look and does not change. High Roller is deep red and
gold. Oldtime is burgundy and cream, with art deco titles, two pictures
beside the trick, film grain and a pentagram behind the page.

A theme and the colour scheme are separate choices: each theme has a light
and a dark look. The back end is built: the theme is stored, sent in
`Settings` and set with `SetSetting` (`proto/nommie/v1/user.proto`,
`enum Theme`). This unit is the front end alone.

"v2" below is the old Rust version's front end, in the repository cloned
beside this one, at `../nommie-v2/apps/frontend`.

## Acceptance criteria

Criteria 1 to 18 are shown by tests that run the whole app on the fake
server (`renderApp`, `createFakeServer`), unless one says otherwise. Text is
found by its message key with `t`. "The root" is the document's root
element. "The root's theme" is its `data-theme` attribute.

### The settings page

1. The page has five cards, their level 2 headings in this order: colour
   scheme, theme, language, card confirmation, pauses.
2. The theme card holds a group named by `settings.theme.title` with three
   buttons in this order: Standard, High Roller, Oldtime. Each button's name
   starts with its label and includes its description. There is no "or" rule
   in the group and no line of status under it.
3. The button of the theme in force has `aria-pressed="true"` and the other
   two `"false"`.
4. With no settings from the server, and with `theme` unspecified, Standard
   is pressed.
5. Pressing a button that is not pressed sends one `SetSetting` with the
   setting `theme` and that theme's value, `STANDARD`, `HIGH_ROLLER` or
   `OLDTIME`, and shows it pressed before the call is answered. Pressing the
   one in force sends nothing.
6. When the call fails, the theme goes back to the server's, on the page and
   on the root, and one error toast is raised.

### The root

7. With High Roller in force the root's theme is `high_roller`; with Oldtime
   it is `oldtime`; with Standard the attribute is absent.
8. It follows every change with no reload: the person's own, before the
   server answers, and an `account` message of the user stream.
9. Changing the theme leaves the root's `color-scheme` as it was, and
   changing the colour scheme leaves the theme as it was.

### The browser's copy

10. While someone is signed in, `localStorage` holds the theme shown under
    `nommie.theme`, as `high_roller` or `oldtime`, following every change,
    the person's own before the server answers. With Standard there is no
    entry.
11. At the start, before `GetMe` answers, the root has the theme the entry
    holds. Any other content (`standard`, `Oldtime`, `blue`, an empty
    string) is ignored: the attribute is absent.
12. What the server says then replaces it, on the root and in the entry.
13. On becoming signed out, in each of the ways the existing tests under "on
    becoming signed out" cover, the entry is removed and the attribute is
    absent. A `GetMe` that fails for another reason changes neither.
14. With a storage that throws on every call, the theme still follows the
    server and the person's changes.

### The script in the head of `index.html`

Shown by `headScript.test.ts`, which runs the script's text.

15. With `nommie.theme` holding `high_roller` or `oldtime`, it sets the
    root's theme to that. With any other content, or none, it sets no theme.
16. The theme and the colour scheme are set independently: either entry
    alone has its effect, whatever the other holds.
17. It reads the entries `nommie.colour_scheme` and `nommie.theme` and no
    other.
18. When reading the storage throws, or the storage cannot be reached, it
    sets nothing and throws nothing.

### The colours

19. Shown by `colours.test.ts`, for each of the three themes in both
    schemes, a colour a theme does not set being Standard's:
    - `--color-text` and `--color-text-muted` stand out from
      `--color-background`, `--color-surface` and `--color-muted` by 4.5 to
      1, and `--color-focus` from the same three by 3 to 1;
    - `--color-accent-text` stands out from `--color-accent` by 4.5 to 1;
    - the existing checks of the cards' and the trump's colours hold.
20. Every colour of the tables under "Binding" has the value given there.
    Standard's values are those of today.

### The pictures' places

Shown by `layout.test.ts`, over its swept cases (`forEveryCase`). `c` is the
card's width.

21. `layoutTable` returns `pictures`: either null or a `left` and a `right`
    rectangle, each `METRICS.pictureWidth × c` by
    `METRICS.pictureHeight × c`.
22. It is null for every stacked table. For a cross table it is not null
    exactly when the space between the trick area's side edge and the trick's
    box is at least `(pictureWidth + 2 × pictureClear) × c`.
23. Each picture is centred across the space between its side edge of the
    trick area and the trick's box, and centred down the space between the
    pills' lower edge and the trick area's lower edge.
24. Each picture lies within the trick area and overlaps neither the trick's
    box nor a pill.
25. Everything else the layout returns is what it was before this unit. The
    existing tests of `layout.test.ts` pass unchanged.
26. For a space of 1600 by 1600 with no hand there are pictures; for 360 by
    700 with a hand of 13 in one row there are none.

### By eye, and in the build

Each of these is checked by the implementer in a real browser, with
screenshots from the galleries (criterion 33), and reported.

27. In the table gallery, Oldtime at 1280 × 660 shows the magician at the
    left of the trick and the fortune teller at the right, clear of the cards
    and the pills. At 390 × 700 neither shows.
28. Standard and High Roller show no picture, no grain, no pentagram and no
    change of font. The browser requests neither the pictures nor the font
    in these themes.
29. In Oldtime the titles listed under "Binding" are in Righteous, in
    capitals. Every other heading keeps the body's font.
30. In Oldtime the grain covers the window and moves. With
    `prefers-reduced-motion: reduce` it shows and is still. It takes no
    pointer press and causes no scrolling.
31. In Oldtime the pentagram is plainly visible in both schemes: on a page,
    centred in the window behind its content; in the game room, centred in
    the table's frame, behind the seats, the trick area and the cards. It
    does not scroll with a page, takes no pointer press and causes no
    scrolling.
32. `pnpm --dir web build` puts both pictures and the font in
    `web/dist/assets`, and `scripts/check-prod-build` passes.
33. `/dev/table`, `/dev/setup`, `/dev/gameover` and `/dev/history` take
    `theme=high_roller` or `theme=oldtime`, and `scheme=light` or
    `scheme=dark`, beside their other parameters, and show the gallery so.
    Without `theme`, or with any other value, a gallery is in Standard;
    without `scheme`, or with any other value, it follows the device. What
    the browser's copy holds has no effect on a gallery.

## Decisions

1. **v2's colours for both themes, with two changes.** The values are in the
   tables under "Binding".
   - High Roller's focus ring in light is `#a67c00`. v2's `#ffd700` stands
     out from that theme's grounds by 1.3 to 1, against the 3 to 1 needed.
   - The trick winner's gold has no v2 counterpart. Each theme takes one of
     its own golds.
   - Accepted: both themes have a red accent close to the colour of an
     error, the same in Oldtime's light scheme. An error is always in words.
   - Rejected: new palettes. v2's look is the starting point.
2. **Oldtime's pictures show only where they fit beside the cards.** On a
   narrow screen v2's cards covered them and scraps stuck out.
   - The layout decides, as it decides everything on the table. It knows
     nothing of themes: it always says where pictures would go, and the
     styles draw them in Oldtime alone.
   - Only the cross table has them. The stacked table is for narrow spaces.
   - Rejected: always showing them, as v2 did; leaving them out.
3. **One art deco font, Righteous, for large titles only.** It is hard to
   read in the small, widely spaced headings. v2's other two fonts, Bebas
   Neue and Playfair Display, are dropped.
   - The files are copied into the repository and served by the site. A font
     host would learn of every visit, and a package for two files is a
     dependency without a need.
4. **Film grain and pentagram both stay,** the grain moving, as in v2, and
   the pentagram much stronger.
   - The grain is still for someone who asks for reduced motion, which v2
     ignored.
   - The pentagram is drawn as a shape, not typed as the character v2 used,
     which many devices' fonts lack.
   - It is at 20% strength and about twice v2's size. v2's 2% could not be
     seen. At 20% muted text that crosses a line of it keeps 4.5 to 1 on
     every ground but one: on the table's frame in the dark scheme it has
     3.9 to 1. The hand's title is the only such text there. Accepted.
   - It shows in both schemes. In the game room it is on the table's frame,
     which is nearly opaque and fills the middle of the window: behind the
     frame it would not be seen.
   - Rejected: a still grain and no pentagram.
5. **The theme is an attribute on the root, and everything else is CSS.** No
   component reads the theme except the settings card. Standard has no
   attribute, so a page with no copy and no script shows Standard.
   - Rejected: a theme context in React, which would draw the first paint in
     the wrong theme.
6. **The theme is copied to the browser's storage like the colour scheme,**
   and for the same reason: no flash of the wrong look before `GetMe`
   answers. Signed out, the page is in Standard.
7. **The trick's cards and their suits look the same in every theme.** The
   card face stays white.

None of these needs a record in `docs/adr/`: each is cheap to reverse or is
plain from the code.

## Affected

### Binding

- **No change to the API, the server or `proto/`,** no generated code and no
  new dependency.
- **`Shown`** (`web/src/settings/settings.ts`) gains
  `theme: "standard" | "high_roller" | "oldtime"`, default `"standard"`, and
  `Change` no longer leaves the theme out.
- **The copy's key** is `nommie.theme`, exported as `THEME_KEY`.
- **The root's attribute** is `data-theme`, with the values `high_roller`
  and `oldtime`.
- **`web/src/styles/tokens.css`** holds every theme's colours. Each theme is
  one block whose selector is exactly `:root[data-theme="high_roller"]` or
  `:root[data-theme="oldtime"]`, after the `:root` block, and each colour is
  written `light-dark(#rrggbb, #rrggbb)`, or with a keyword where the table
  has one: `colours.test.ts` reads the file as text.

  High Roller:

  | Token | Light | Dark |
  |---|---|---|
  | `--color-background` | `#f5f5dc` | `#1a0a0a` |
  | `--color-surface` | `#fffef8` | `#2a1515` |
  | `--color-muted` | `#f8f2e8` | `#1f0f0f` |
  | `--color-text` | `#2a0a0a` | `#fff0e6` |
  | `--color-text-muted` | `#8a5a5a` | `#b08870` |
  | `--color-border` | `#d4a574` | `#5a3030` |
  | `--color-accent` | `#c41e3a` | `#ff6b6b` |
  | `--color-accent-text` | `#fff5f5` | `#2a0a0a` |
  | `--color-danger` | `#dc2626` | `#f87171` |
  | `--color-focus` | `#a67c00` | `#ffd700` |
  | `--color-success` | `#16a34a` | `#4ade80` |
  | `--color-winner` | `#daa520` | `#ffd700` |
  | `--color-felt-highlight` | `#8b2a3a` | `#6a1a2a` |
  | `--color-felt-base` | `#5a1a2a` | `#3a0a1a` |
  | `--color-felt-shadow` | `#2a0a1a` | `#1a0005` |
  | `--color-trump-outline` | `transparent` | `#fff0e6` |

  Oldtime:

  | Token | Light | Dark |
  |---|---|---|
  | `--color-background` | `#fef9f5` | `#0f0508` |
  | `--color-surface` | `#fffcfa` | `#1a0a10` |
  | `--color-muted` | `#faede8` | `#251015` |
  | `--color-text` | `#2d0510` | `#fce1b8` |
  | `--color-text-muted` | `#7a3545` | `#c96e87` |
  | `--color-border` | `#e8bac5` | `#4a2030` |
  | `--color-accent` | `#ac0130` | `#c96e87` |
  | `--color-accent-text` | `#fce1b8` | `#0f0508` |
  | `--color-danger` | `#ac0130` | `#d94060` |
  | `--color-focus` | `#ac0130` | `#c96e87` |
  | `--color-success` | `#9a7840` | `#c5a870` |
  | `--color-winner` | `#d5a765` | `#fce1b8` |
  | `--color-shadow` | `#030002` | `#030002` |
  | `--color-felt-highlight` | `#5a1828` | `#4a1020` |
  | `--color-felt-base` | `#2d0510` | `#251015` |
  | `--color-felt-shadow` | `#150208` | `#0f0508` |
  | `--color-trump-outline` | `transparent` | `#fce1b8` |

  Every other token, `--color-admin` included if it is there by then, is
  Standard's in every theme.
- **`METRICS`** (`web/src/table/layout.ts`) gains `pictureWidth` 0.56,
  `pictureHeight` 1.9 and `pictureClear` 0.1, in card widths like the rest,
  and **`TableLayout`** gains
  `pictures: { left: Rect; right: Rect } | null`, in the same pixels from the
  same corner as `trickArea`.
- **The pictures** are decoration: hidden from assistive technology, behind
  the trick's cards and labels, at 60% opacity, taking no pointer press. They
  are in the main table alone, not in the "Last trick" panel.
- **The titles in Righteous** are the headings, of any level, whose size is
  `--font-size-display` or `--font-size-title`, and the brand's word in the
  header. Today these are the `.title` of `hero.module.css` (the lobby, the
  setup screen), `page.module.css`, `HistoryPage`, `GameOver`,
  `SettingsPage` (with its `.cardTitle`), `GameCard`, `GameList` (used by
  `FinishedPanel` too), `ConfirmDialog` and `CreateGameDialog`, and the
  `.wordBox` of `Header`. If the admin pages have merged, theirs of those
  sizes too. In Oldtime they have weight 400, letter spacing 0.02em and
  capitals by `text-transform`; in the other themes nothing about them
  changes. A character the font lacks falls back to the body's font.
- **The grain** is v2's noise (`app/globals.css`, "Vintage Film Grain
  Texture") at 3% opacity over everything but an open modal dialog, moving
  through v2's ten steps in 12 s without end. It covers the whole window at
  every step.
- **The pentagram** is five straight lines, one point upwards, each 2% of
  its width thick, in the theme's accent at 20% strength. On a page it is
  as wide as the lesser of 36rem and 90% of the window's shorter side. In
  the game room it fits inside the table's frame, at most 94% of the
  frame's width and height.
- **The files** are imported from under `web/src`, so that the build puts
  them in `assets/`. The publish step (`deploy/Dockerfile.frontend`) copies
  only that folder and `index.html`: a file in `web/public` would never
  reach the site.
- **Messages,** added to all five files under `settings.theme`:

  | Key | en-GB | fr-FR | de-DE | es-ES | it-IT |
  |---|---|---|---|---|---|
  | `kicker` | Display | Affichage | Anzeige | Pantalla | Schermo |
  | `title` | Theme | Thème | Thema | Tema | Tema |
  | `description` | Choose the look of the table and the pages. Each theme has a light and a dark version. | Choisissez le style de la table et des pages. Chaque thème existe en clair et en sombre. | Wähle den Stil des Tisches und der Seiten. Jedes Thema gibt es in Hell und Dunkel. | Elige el estilo de la mesa y de las páginas. Cada tema tiene una versión clara y otra oscura. | Scegli lo stile del tavolo e delle pagine. Ogni tema ha una versione chiara e una scura. |
  | `standard.label` | Standard | Classique | Klassisch | Clásico | Classico |
  | `standard.description` | The green felt of a classic card table. | Le feutre vert d’une table de jeu classique. | Der grüne Filz eines klassischen Kartentischs. | El fieltro verde de una mesa de cartas clásica. | Il feltro verde di un classico tavolo da gioco. |
  | `high_roller.label` | High Roller | Gros joueur | Großspieler | Gran apostador | Grande giocatore |
  | `high_roller.description` | Las Vegas in deep red and gold. | Las Vegas en rouge profond et or. | Las Vegas in tiefem Rot und Gold. | Las Vegas en rojo intenso y dorado. | Las Vegas in rosso intenso e oro. |
  | `oldtime.label` | Oldtime | Rétro | Retro | Retro | Retrò |
  | `oldtime.description` | Burgundy and cream, with a touch of art deco. | Bordeaux et crème, avec une touche d’Art déco. | Burgunder und Creme mit einem Hauch Art déco. | Burdeos y crema, con un toque art déco. | Bordeaux e crema, con un tocco di art déco. |

- **The buttons' emoji:** 🎲 Standard, 🎰 High Roller, 🔥 Oldtime, as in v2.
- **No style depends on a set width of the window:** no media query on
  width or height is added. Oldtime's titles are wider than the other
  themes', so they may wrap or give way sooner, by the rules already there.
- **No test asserts a colour on screen:** jsdom does not resolve
  `light-dark()`.

### Suggested shape

Written from reading the code; none of it has been compiled or run, except
the two `cwebp` commands.

- **`settings.ts`:** a `THEMES` map, `themeOf` and `themeSetting` beside
  `colourSchemeOf` and `colourSchemeSetting`; `theme` in `resolved`,
  `applied` and `same`; the entry in `fromCopy`, `writeCopy` and
  `removeCopy`.
- **`createApp.tsx`:** `applyScheme` becomes one function that sets both the
  scheme and `document.documentElement.dataset.theme`.
- **`index.html`:** the inline script reads the second entry in the same
  `try`, and its comment covers both.
- **`SettingsPage.tsx`:** a `ThemeCard` after `ColourSchemeCard`, from
  `Card` and `OptionButton`, with the keys `settings.theme.<theme>.label`.
- **`layout.ts`:** the pictures are placed after the pills, from
  `trickArea`, `trickBox` and the pill's lower edge. With the widest cross
  the space beside the box is 0.845 card widths and 0.76 is needed. Compare
  with the tolerance `SAME_SIZE`.
- **`Table.tsx`:** inside the trick area, before the list of the trick, two
  empty `span`s with `aria-hidden` at `layout.pictures`, less the trick
  area's corner as the pills' places are. Their class draws nothing by
  itself; in `Table.module.css` a rule under
  `:global(:root[data-theme="oldtime"])` gives each its `background-image`.
  A browser fetches an image only for a rule that applies, which is what
  keeps the other themes from downloading it.
- **The picture files,** `web/src/table/pictures/magician.webp` and
  `fortune-teller.webp`, cropped to the figure and shrunk from about 310 KB
  to under 50 KB each. The crop gives the 0.295 proportion that
  `pictureWidth` and `pictureHeight` follow:

  ```
  V2=../nommie-v2/apps/frontend/public/images
  cwebp -q 80 -crop 250 60 420 1425 -resize 0 540 $V2/left.webp -o magician.webp
  cwebp -q 80 -crop 305 60 420 1425 -resize 0 540 $V2/right.webp -o fortune-teller.webp
  ```

- **The font files,** in `web/src/styles/fonts/`: from the npm package
  `@fontsource/righteous` 5.3.1, fetched with `npm pack` into a folder
  outside the repository, `files/righteous-latin-400-normal.woff2`,
  `files/righteous-latin-ext-400-normal.woff2` and `LICENSE` (the SIL Open
  Font License, which must accompany the font). The two `@font-face` rules,
  with their `unicode-range`, are in the package's `400.css`; keep
  `font-display: swap`. A browser fetches a face only when text uses it.
- **`web/src/styles/title.module.css`:** one class, `title`, with only the
  Oldtime rule, which each title class listed above composes. `--font-title`
  joins the font tokens.
- **`web/src/styles/oldtime.css`,** imported by `main.tsx` after
  `global.css`: the `@font-face` rules and the grain, a fixed
  `body::before` under `:root[data-theme="oldtime"]` with
  `pointer-events: none`. v2's layer was the window's size, so moving it
  bared the edges: `inset: -50%` with v2's distances halved moves it as far
  and always covers. Give the noise a fixed `background-size`, such as
  200 px, so that it is drawn once and repeated. The animation goes inside
  `@media (prefers-reduced-motion: no-preference)`.
- **The pentagram:** one shape, an inline SVG used as a `mask` over a plain
  background of `color-mix(in srgb, var(--color-accent) 20%, transparent)`,
  so that its colour follows the scheme, which an image's own colours would
  not. In a box of 100 its points are (50,2), (78.2,88.8), (4.4,35.2),
  (95.6,35.2) and (21.8,88.8), joined in that order and closed, with a
  stroke of 2. On a page it is a fixed `body::after` with `z-index: -1`,
  which lies over the window's background and under the content. In the
  room it is a `::before` of `.frame` (`PlayView.module.css`) with
  `z-index: -1`; the frame then needs `position: relative` and
  `isolation: isolate`. Both rules are under
  `:root[data-theme="oldtime"]`.
- **The galleries:** a helper in `web/src/dev` that sets the root's theme and
  `color-scheme` from the address, called by each of the four. The head's
  script runs on these pages too, so the helper clears what it set where the
  address names nothing.

### Tests that change

Named to the test engineer, beside new tests for the criteria:

- `web/src/settings/settingsPage.test.tsx`: "has the heading Settings and
  four cards in order, offering no theme" and "are shown for %s" under "the
  defaults".
- `web/src/settings/settings.test.tsx`: "holds nothing for system or
  browser, and nothing of the theme"; the tests under "on becoming signed
  out" and "at the start", which gain the theme.
- `web/src/settings/headScript.test.ts`: its stand-in document has no
  attributes, and "reads only the entry nommie.colour_scheme" now has two.
- `web/src/styles/colours.test.ts`: reads one block and checks one theme.
- `web/src/table/layout.test.ts`: gains the pictures; its existing tests do
  not change.

A test that sets the root's theme removes it afterwards, as the existing
ones do the `color-scheme`.

### Documents

- `docs/settings.md`: the opening says the theme is neither offered nor
  read; the copy, the script, what each setting does and the settings page
  gain the theme.
- `docs/web-app.md`, "Styles": the themes, where a new colour goes, the
  checks for every theme. It says the accent is light in both schemes, which
  holds for Standard alone.
- `docs/table-layout.md`: the pictures, under "What comes back".
- `docs/game-room.md`: the pictures, and the galleries' two parameters;
  `docs/history.md` for its gallery's.
- `docs/setup/frontend-stream.md`: the themes leave the list of steps.
  Anything left to judge by eye is added under "Open in any step".
- `docs/setup/handover-to-claude-code.md`: the front end's status line and
  the order of work.

### Beside this unit

The admin pages are being built as a parallel stream. Both units touch
`tokens.css`, the message files, `docs/setup/frontend-stream.md` and the
handover. The overlaps are additions side by side.

## Open questions

None.

## Tasks

- [ ] Settings store, the copy, the root's attribute, the head's script
- [ ] Theme card and its messages in five languages
- [ ] Both themes' colours in `tokens.css`
- [ ] Pictures: the files, the layout's places, the table's two elements
- [ ] Font files, the shared title class, every title listed
- [ ] Grain and pentagram
- [ ] Galleries' `theme` and `scheme` parameters
- [ ] Tests from the criteria by the test engineer; planted faults caught
- [ ] `scripts/test frontend`, the production build and `scripts/lint`
- [ ] Screenshots of all three themes, both schemes, at 1280 × 660 and
      390 × 700, and of the Game Over gallery; criteria 27 to 33 checked
- [ ] Documents
- [ ] `scripts/generate --check`, `scripts/vuln`, then the review

## Notes
