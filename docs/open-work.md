# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

Nothing is waiting.

## Future ideas

Ideas worth building one day, none of them agreed or planned. Read them
only when choosing what to do next.

### What is left of the accessibility audit

The app was checked against WCAG 2.2 AA in Chromium. These remain:

- **Trials with screen readers,** VoiceOver and NVDA first. Open: whether
  taking the focus when the viewer's turn comes cuts off the announcement of
  the moves before it, and whether hearing every card is too much, which
  would call for a setting. The announcements in the four languages besides
  English need a fluent speaker's check.
- **Small muted text is too faint** on tinted backgrounds, in every theme:
  4.5:1 is wanted. The worst are "Not ready" on the viewer's own seat (2.68:1)
  and the seat positions under "Table bids" (2.70:1), both in Standard's dark
  scheme. Darkening the muted colour changes the look everywhere; changing it
  on tinted backgrounds alone changes less.
- **Forced colours,** Windows' high contrast: the chosen trump looks like the
  others, and the seat to act is not marked.
- **Every page has the title "Nommie".**
- **The account button** shows initials that its accessible name lacks, which
  can defeat voice control.

### Auditing the pages with Lighthouse

Lighthouse would score each page of the built front end for performance,
accessibility, best practices and SEO, and report the fixes. Whether it runs
by hand, in `scripts/` or in CI, and whether a score below a threshold fails
a build, are open. The signed-in pages need a session for it to reach them.

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stats and leaderboards

The bids and plays tables keep the data they would need.
