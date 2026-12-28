# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### Store `SITE_BACKENDS` before the next version is tagged

Every public environment's stored values need it, or the next version's
deploy is refused, and the poller does not try that version again. "Change a
value" in `docs/operator-guide.md` says how.

## Future ideas

### Paginating the lobby lists

Not until lists longer than the 200 games the server sends are ordinary.
Search would move to the server with it (ADR 0034).

### Stats and leaderboards

The bids, plays and rounds tables keep the data they would need: each move
says whether an AI made it for a human who had left, and each round who
chose its trump.

### Sharing the rules for stored values

`deploy/scripts/values` and `deploy/scripts/deploy` each write out what a
stored value may be, so the two can drift apart. Both must go on checking: a
deploy may read values that an older version stored.

### Playing a game through a deploy of one backend

The release test plays through a deploy of two backends. One is replaced by
the same rolling update, but no test plays through it.
