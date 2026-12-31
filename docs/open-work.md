# Open work

What is agreed and waiting to be built, then every idea not agreed. An
idea that is agreed moves under "Agreed".

The AI players' work is in `docs/open-work-ai.md` and monitoring's in
`docs/open-work-monitoring.md`.

## Agreed

### Fewer tests

Test lines outnumber hand-written code by far, and every change pays for
them. `internal/deployscripts`, some 16,100 lines, is next, cut to what "What
earns a test" in `docs/testing.md` asks for, as a unit of its own. Each pull
request's description lists the protection given up. What is to go is listed
and agreed before anything is deleted, with the unclear cases asked about. Before a test goes because another covers it,
plant the fault and see the other catch it.

The rule decides what goes, not a target. Areas cut by it have kept between
half and three quarters of their lines. The rest, some 38,000 lines, is left
as it is until this is done.

When two layers test the same rule, name the test that stays before cutting
the other, or both go. A test folded into a broader one goes only once the
broader one checks what it did.

In `internal/deployscripts`, the tests that a deploy is refused over missing
values or images, that `resume` is refused with no stack, that monitoring's
`down` removes no volume (`TestMonitoringDownRemovesNoVolume`) and refuses
`--volumes` (`TestProgramWrongArguments`), and that `logs` passes its arguments
on (`TestMonitoringLogsPassesItsArgumentsOn`) are the only ones of their rules:
the staging check leaves these to them.

Three stand-ins for the notifier in the tests of `internal/api`, each with a
server set-up of its own, could be one.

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
