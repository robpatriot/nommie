# The whole-game test's setup race

## Goal

The browser test of a whole game (`web/e2e/wholeGame.spec.ts`) sets its
table by having two people act one straight after the other, and passes
only because of how the timing usually falls. This unit makes the setup
wait for each person's action to show before the other person acts, so the
test no longer depends on timing. It changes the browser tests and the
documents only: no code of the app changes.

The fault, as read from the code: a room action is sent with the version of
the game the page holds when the button is pressed (`run` in
`web/src/live/roomActions.ts`), and the server refuses an action whose
version another action has moved on, as a version conflict, which the page
shows as an error toast. Playwright's `click()` returns once the click is
made, not when the call ends or its result reaches the other page. Within
one page there is no race: an action stays in hand, with every room button
disabled, until the page's game reaches the version the server answered,
and `click()` waits for a button to be enabled. The race is only between
two people. The whole-game test has two such places:

- the guest presses "Take a seat" and the host presses "Add AI player"
  straight after;
- the host presses "I’m ready" and the guest presses "I’m ready" straight
  after.

`startGame` in `web/e2e/networkFaults.spec.ts` already sets the same table
with the waits that close both.

## Acceptance criteria

1. The whole-game test and the three network-fault tests set their table
   through one shared helper. Neither spec file presses "Take a seat",
   "Add AI player" or "I’m ready" itself.
2. In the helper, each person's action is seen to have reached the page of
   the person who acts next before that person acts:
   - after the guest takes a seat, the guest's page shows the "I’m ready"
     button and the host's page shows the guest's name, before the host
     adds an AI player;
   - after the host adds two AI players and presses "I’m ready", the
     host's page shows "Mark not ready" and the guest's page shows
     "Ready players" as "3/4", before the guest presses "I’m ready";
   - the helper returns only once the host's "Start game" button is
     enabled.
3. The probe, under "Suggested shape", holds a request back two seconds.
   The whole-game test as it is before this unit fails in each of two
   runs: one with only the guest's `JoinGame` held, one with only the
   host's `SetReady` held. The whole-game test after this unit passes in
   one run with both held. The probe is not left in the code.
4. `scripts/test e2e --browser` passes, with no probe: all four tests.
5. `scripts/test frontend` passes: it type-checks and lints `web/e2e`.
6. What each test checks after its table is set is unchanged: the
   whole-game test still moves the guest's game stream to another backend
   before the host presses "Start game", and still ends with no trouble on
   either page; the network-fault tests still load the first page afresh
   in both pages before each game.

## Decisions

1. **One helper sets the table for both spec files.** The waits live in one
   place, so a later change to the setup screen is followed once, and a new
   browser test cannot copy the setup without them. Rejected: copying
   `startGame`'s waits into `wholeGame.spec.ts`, which leaves two copies to
   drift, the way the fault arose.
2. **The helper ends before "Start game" is pressed.** The whole-game test
   moves the guest's stream between backends with the table set and the
   game not started, so pressing the button is the caller's. Rejected: an
   option on the helper for whether to start, which is more to read than
   one `click()` in each caller.
3. **The helper waits on what the pages show, as `startGame` does, not on
   network responses.** A response reaching one page says nothing of the
   other page's stream, and what is shown is what a person would wait for.
   Rejected: `page.waitForResponse`, and fixed pauses.
4. **The race is shown closed by a one-off probe, not a permanent test.**
   A passing run proves nothing here, since the test passed before by
   timing. Holding back one person's request makes the old order fail
   every time, and the new one pass. Rejected: a permanent test with held
   requests, which would test the test's own helper on every CI run for a
   fault that cannot return while criterion 1 holds.
5. **The implementation session makes every edit itself, with no test
   engineer.** The unit moves existing setup into a helper and writes no
   test from a specification; the helper is "a helper in another file",
   which `docs/testing.md` gives to the implementation session, and the
   edits to the two spec files only replace setup with a call to it.
6. **This unit runs `scripts/test e2e --browser` itself**, although it
   changes none of the areas for which `CLAUDE.md` requires the `e2e` run:
   the browser tests are what it changes. `scripts/generate --check` and
   `scripts/vuln` are run as for any unit, and the `code-reviewer`
   reviews it.

None of these is marked ADR.

## Affected

### Binding

- `web/e2e/room.ts` (new): the helper. It takes the host and the guest as
  `Person` (`web/e2e/players.ts`), both signed in, the host's page showing
  the "Create game" button. It creates the game from the host's page, takes
  the guest's page to it, and sets the table as acceptance criterion 2
  says: the guest seated, two AI players added by the host, both people
  ready, the host first.
- `web/e2e/wholeGame.spec.ts`: its setup, from "Create game" to the wait
  for "Start game" to be enabled, becomes a call to the helper. Everything
  from "Nothing chooses a backend" on is unchanged.
- `web/e2e/networkFaults.spec.ts`: `startGame` keeps its two `goto("/")`
  and its press of "Start game", and calls the helper between them, with
  the other person as host and the cut person as guest. Nothing else in
  the file changes.
- Nothing under `web/src`, and no file outside `web/e2e` and `docs`,
  changes.
- Documents:
  - `docs/setup/frontend-stream.md`: under "The steps left", the
    follow-ups become the one step left (slow recovery from a silent
    network), in the same worktree; under "Learned the hard way", the
    entry on `click()` points to the helper in `web/e2e/room.ts` in place
    of `startGame`.
  - `docs/setup/handover-to-claude-code.md`: the front end's status line
    and item 1 of the order of work say the same.
  - `docs/game-room.md`, the paragraph on the browser test (near "plays a
    whole game on local staging"): changed only if what it says of the
    setup is no longer true.

### Suggested shape

`web/e2e/room.ts`, the body moved from `startGame`:

```ts
import { expect } from "@playwright/test";
import type { Person } from "./players";

/**
 * Creates a game from the host's page and sets its table: the guest
 * seated, two AI players, both people ready. It ends with the host's
 * "Start game" button enabled, and does not press it.
 *
 * A room action based on a version the other person's action has just
 * moved on is refused, so each person's action is seen to reach the other
 * person's page before the other acts.
 */
export async function setTable(host: Person, guest: Person): Promise<void> {
  await host.page.getByRole("button", { name: "Create game" }).click();
  await expect(host.page).toHaveURL(/\/games\//);
  await guest.page.goto(host.page.url());
  await guest.page.getByRole("button", { name: "Take a seat" }).click();
  await expect(
    guest.page.getByRole("button", { name: "I’m ready" }),
  ).toBeVisible();
  await expect(
    host.page.getByText(guest.name, { exact: true }).first(),
  ).toBeVisible();
  const addAI = host.page.getByRole("button", { name: "Add AI player" });
  await addAI.click();
  await addAI.click();
  await host.page.getByRole("button", { name: "I’m ready" }).click();
  await expect(
    host.page.getByRole("button", { name: "Mark not ready" }),
  ).toBeVisible();
  await expect(
    guest.page
      .getByText("Ready players")
      .locator("xpath=following-sibling::p[1]"),
  ).toHaveText("3/4");
  await guest.page.getByRole("button", { name: "I’m ready" }).click();
  await expect(
    host.page.getByRole("button", { name: "Start game" }),
  ).toBeEnabled();
}
```

`wholeGame.spec.ts` then reads:

```ts
await setTable(host, guest);
const start = host.page.getByRole("button", { name: "Start game" });
```

and `startGame` in `networkFaults.spec.ts`:

```ts
const { cut, other } = people();
await other.page.goto("/");
await cut.page.goto("/");
await setTable(other, cut);
await other.page.getByRole("button", { name: "Start game" }).click();
```

The probe, added to the whole-game test straight after the two `signIn`
calls, for the runs of criterion 3 only. Each run of the old test has one
of the two `route` lines; the run of the new test has both:

```ts
const held = async (route: Route) => {
  await new Promise((resolve) => setTimeout(resolve, 2000));
  await route.continue();
};
await guest.page.route("**/*GameService/JoinGame", held);
await host.page.route("**/*GameService/SetReady", held);
```

The path of a call is assumed to end in the service's and the method's
names, as Connect's do; check it in the browser's network log or
`web/src/api` if the routes match nothing. What is expected of the old
test:

- With only `JoinGame` held, the host's actions land first and the guest's
  join is refused, with an error toast on the guest's page. The guest is
  not seated, so "I’m ready" never shows on the guest's page, and the test
  fails at the guest's press of it. A `click()` has no limit of its own,
  so that is the test's own limit running out: pass `--timeout 60000` to
  this run, in place of the configured six minutes.
- With only `SetReady` held, the guest's ready lands first and the host's
  is refused, with an error toast on the host's page. "Start game" never
  becomes enabled, and the test fails at that wait.

One test alone runs with
`scripts/test e2e --browser -- -g "two people and two AI players"`, and
further Playwright arguments such as `--timeout 60000` follow the same
`--`. The run resets local staging each time and takes some minutes.

## Open questions

None.

## Tasks

- [ ] Add the probe to the unchanged whole-game test and run that test
      alone twice, once with each request held. Confirm each run fails
      where "Suggested shape" says, with the error toast of a version
      conflict on the page named (the trace in `web/test-results` shows
      it). If either run passes, or fails elsewhere or without that toast,
      stop and ask: the diagnosis above would be wrong.
- [ ] Write `web/e2e/room.ts`.
- [ ] Call it from `wholeGame.spec.ts` and from `startGame` in
      `networkFaults.spec.ts`; remove imports left unused.
- [ ] Run the whole-game test alone with both requests held and confirm
      it passes.
- [ ] Remove the probe.
- [ ] Run `scripts/test frontend` and `scripts/test e2e --browser`.
- [ ] Update the documents named under "Binding".
- [ ] Run `scripts/generate --check` and `scripts/vuln`; request the
      `code-reviewer`.
- [ ] Record in the pull request's description what the three probe runs
      showed: for each failing run, where it failed and the toast.

## Notes
