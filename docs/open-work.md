# Open work

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Idea List

### Reporting the page's crashes to the server

A page that crashes tells only the person looking at it. A report would need
a new API call with a rate limit, and care over personal data: an error's
text may hold what was typed.

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stored totals for the stats page

`GetStats` reads every finished game each time the page opens: about 0.4
seconds for 2,000 made-up games on a development machine. At about 5,000
games, where it should take about a second, consider keeping totals.
