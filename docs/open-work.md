# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

## The AI players

`docs/open-work-ai.md` holds where the players stand, how a change is
judged, the recommended order of work and every idea, tried or not, with
what the simulator would add for them.

## Monitoring

`docs/open-work-monitoring.md` holds where monitoring stands, the work
agreed for it and every idea, Grafana and Loki included.

## Agreed

Nothing is waiting.

## Future ideas

Ideas worth building one day, none of them agreed or planned. Read them
only when choosing what to do next.

### An accessibility audit

The app keeps to a baseline (`docs/web-app.md`, "Accessibility"). A full
audit against accessibility standards, and testing with screen readers,
are not done.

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

### Private games

Who may view a game would be decided: today every signed-in 
user may view every game.
