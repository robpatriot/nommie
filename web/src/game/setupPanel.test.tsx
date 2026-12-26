// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const CODE = "K7M4";

/** The setup screen of game 7, showing `game`. */
async function show(game: GameSnapshot) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
  });
  renderApp({ server, path: "/games/7" });
  await vi.waitFor(() => {
    expect(games.open()).toBe(1);
  });
  game.version = 1n;
  await act(async () => {
    games.send({ message: { case: "snapshot", value: game } });
    await settle();
  });
  await screen.findByText(t("setup.kicker"));
}

function panelOf(title: string): HTMLElement {
  const panel = screen.getByRole("heading", { name: title }).parentElement;
  if (!panel) throw new Error(`no panel for ${title}`);
  return panel;
}

function expectBefore(first: Node, second: Node) {
  expect(
    first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
}

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");

describe("the remove buttons of the setup screen", () => {
  it("show an AI player's as a hidden icon alone, named and titled for its seat", async () => {
    await show(
      pregameGame({ seats: [SAM, ai(), null, ai()], viewer: Seat.SEAT_1 }),
    );
    const panel = within(panelOf(t("setup.ai.title")));

    for (const n of [2, 4]) {
      const name = t("setup.ai.remove", { n });
      const button = panel.getByRole("button", { name });
      expect(button.getAttribute("title")).toBe(name);
      expect(button.textContent).toBe("");
      const icons = button.querySelectorAll("svg");
      expect(icons).toHaveLength(1);
      expect(icons[0]?.getAttribute("aria-hidden")).toBe("true");
    }
  });

  it("keep the words on the button that removes a human player", async () => {
    await show(
      pregameGame({ seats: [SAM, KIM, null, null], viewer: Seat.SEAT_1 }),
    );
    const words = t("setup.seats.remove", { name: "Kim" });

    expect(screen.getByRole("button", { name: words }).textContent).toBe(words);
  });
});

describe("the join code panel", () => {
  it.each([
    ["the host", 1],
    ["a seated guest", 2],
  ])(
    "follows Ready up in the header's column, ahead of the counts, for %s",
    async (_who, hostUserId) => {
      await show(
        pregameGame({
          seats: [SAM, KIM, null, null],
          hostUserId,
          viewer: Seat.SEAT_1,
          joinCode: CODE,
        }),
      );
      const code = panelOf(t("setup.code.title"));
      const ready = panelOf(t("setup.ready.title"));
      const header = screen
        .getByRole("heading", { level: 1 })
        .closest("header");
      const counts = screen.getByText(t("setup.stats.total.label"));
      const actions = panelOf(t("setup.actions.title"));

      expect(within(code).getByText(CODE)).toBeTruthy();
      expectBefore(ready, code);
      expectBefore(code, counts);
      expectBefore(code, actions);

      const column = code.parentElement;
      expect(ready.parentElement).toBe(column);
      expect(header?.parentElement).toBe(column);
      expect(column?.contains(counts)).toBe(false);
      expect(column?.contains(actions)).toBe(false);
    },
  );

  it("is absent from a game with no join code", async () => {
    await show(pregameGame({ viewer: Seat.SEAT_1 }));

    expect(
      screen.queryByRole("heading", { name: t("setup.code.title") }),
    ).toBeNull();
  });
});
