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
`internal/simulator`, `internal/stagingcheck`, `internal/deployscripts`,
`internal/openstreams`, `internal/liveness`, the three stream packages that
follow it and `internal/ai`: some 34,500 lines. The aim is a shorter test run
as well as less to maintain. The largest areas are `internal/storage` (7,400
lines, and the slowest), `internal/engine` (7,200, quick to run, with several
files testing the same rules) and `internal/deployer` (5,900, most of its time
in `TestTheCertificateIsCheckedButForLocalhost`). Each pull request takes
one area or a few small ones, and its description lists the protection given
up.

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
