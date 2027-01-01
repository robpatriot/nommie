# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### Fewer tests

Test lines outnumber hand-written code by far, and every change pays for
them. What is left to cut to what "What earns a test" in `docs/testing.md`
asks for is the Go tests outside `internal/api`, `internal/gameservice`,
`internal/simulator`, `internal/stagingcheck` and `internal/deployscripts`:
some 44,000 lines. The largest areas are `internal/storage` (7,300),
`internal/engine` (7,200), the three stream packages with
`internal/openstreams` (6,300), `internal/deployer` (5,900) and `internal/ai`
(3,500). Each pull request takes one area or a few small ones, and its
description lists the protection given up.

The streams come first, with care, since pages that did not recover were the
trouble in the version before this one. That unit first lists the failures a
stream must recover from, in the connection, the server and the announcements,
and names the test that proves each; one with no test gets one. The rules the
streams share are tested once, on `liveness.Follow`, and each stream keeps
tests of its own part only. No test covers a stream that ends without an
error as it opens, and the lobby's own tests miss faults in when the ten
seconds of silence restart.

What is to go is listed and agreed before anything is deleted, with the
unclear cases asked about. The rule decides what goes, not a target: areas
cut by it have kept between half and three quarters of their lines.

When two layers test the same rule, name the test that stays before cutting
the other, or both go. A test folded into a broader one goes only once the
broader one checks what it did. Before a test goes because another covers it,
plant the fault and see the other catch it, by the failure it names: a test
that asserts only that something failed may pass for another reason.

## Future ideas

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
