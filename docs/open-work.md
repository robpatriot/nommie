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
- **The "you" marker** on the viewer's own row under "Table bids", when it is
  their turn, is 4.33:1 in Standard's dark scheme, where 4.5:1 is wanted.
- **Forced colours,** Windows' high contrast: the chosen trump looks like the
  others, and the seat to act is not marked.
- **Every page has the title "Nommie".**
- **The account button** shows initials that its accessible name lacks, which
  can defeat voice control.

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stats and leaderboards

The bids and plays tables keep the data they would need.
