// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { AiDifficulty, Seat, Trump } from "../gen/nommie/v1/game_pb";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  abandonedGame,
  ai,
  biddingGame,
  cards,
  finishedGame,
  human,
  playingGame,
  pregameGame,
  roundResult,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const accepted = () => ({ version: 0n });
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      changeAI: accepted,
      startGame: accepted,
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
    ...app,
    server,
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
      await screen.findByRole("main");
    },
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

const versioned = (personality: "reckoner" | "random", version: string) =>
  t("setup.ai.player.versioned", {
    name: personality === "random" ? t("setup.ai.names.random") : "Reckoner",
    version,
  });

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");
const ANY_VERSION = /\d+\.\d+/;

function sectionOf(title: string): HTMLElement {
  const parent = screen.getByRole("heading", { name: title }).parentElement;
  if (!parent) throw new Error(`no section for ${title}`);
  return parent;
}

/** The seat list's row for a seat. */
function row(n: number): HTMLElement {
  const rows = within(sectionOf(t("setup.seats.title"))).getByRole("list");
  const found = rows.children[n - 1];
  if (!(found instanceof HTMLElement)) throw new Error(`no row ${String(n)}`);
  return found;
}

describe("the seat list of the setup page", () => {
  const seats = () => [
    SAM,
    ai(undefined, { personality: "reckoner", name: "Reckoner" }),
    ai(undefined, {
      personality: "random",
      name: "Random",
      major: 2,
      minor: 9,
    }),
    null,
  ];

  it.each([
    ["the host", () => pregameGame({ seats: seats(), viewer: Seat.SEAT_1 })],
    [
      "a guest",
      () =>
        pregameGame({
          seats: [SAM, ...seats().slice(1, 3), KIM],
          hostUserId: 2,
          viewer: Seat.SEAT_1,
        }),
    ],
    ["a visitor", () => pregameGame({ seats: seats() })],
  ])(
    "shows each AI seat's personality and version to %s, and nothing on a human's or a free seat",
    async (_who, game) => {
      const room = setup();
      await room.show(game());
      await screen.findByText(t("setup.seats.title"));

      expect(
        within(row(2)).getByText(versioned("reckoner", "1.0")),
      ).toBeTruthy();
      expect(within(row(3)).getByText(versioned("random", "2.9"))).toBeTruthy();
      expect(row(1).textContent).not.toMatch(ANY_VERSION);
      expect(row(4).textContent).not.toMatch(ANY_VERSION);
    },
  );

  it("shows a minor of 10 as 1.10 and keeps 1.9 apart from it", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(undefined, { minor: 10 }), ai(undefined, { minor: 9 })],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));

    expect(
      within(row(2)).getByText(versioned("reckoner", "1.10")),
    ).toBeTruthy();
    expect(within(row(3)).getByText(versioned("reckoner", "1.9"))).toBeTruthy();
  });
});

describe("a seat whose AI player is no longer offered", () => {
  const start = () => screen.getByText(t("setup.start.button"));

  it("shows 'No longer available' in place of the personality and version", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [
          SAM,
          ai(),
          ai(undefined, { personality: "random", name: "Random" }),
        ],
        unoffered: [Seat.SEAT_3],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));

    expect(
      within(row(3)).getByText(t("setup.ai.player.unavailable")),
    ).toBeTruthy();
    expect(row(3).textContent).not.toMatch(ANY_VERSION);
    expect(within(row(2)).getByText(versioned("reckoner", "1.0"))).toBeTruthy();
    expect(
      within(row(2)).queryByText(t("setup.ai.player.unavailable")),
    ).toBeNull();
  });

  it("disables the host's Start game and says so in the status line", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), ai(), ai()],
        ready: [Seat.SEAT_1],
        unoffered: [Seat.SEAT_3],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));

    expect(screen.getByText(t("setup.status.unoffered"))).toBeTruthy();
    const button = screen.getByRole<HTMLButtonElement>("button", {
      name: t("setup.start.button"),
    });
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    await room.settled();
    expect(room.requests("StartGame")).toHaveLength(0);
    expect(start()).toBeTruthy();
  });

  it("enables Start game when no seat is listed", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), ai(), ai()],
        ready: [Seat.SEAT_1],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: t("setup.start.button"),
      }).disabled,
    ).toBe(false);
    expect(screen.queryByText(t("setup.status.unoffered"))).toBeNull();
  });

  it("says the same in the status line to a guest", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [KIM, SAM, ai(), ai()],
        hostUserId: 2,
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        unoffered: [Seat.SEAT_4],
        viewer: Seat.SEAT_2,
      }),
    );
    await screen.findByText(t("setup.seats.title"));
    expect(screen.getByText(t("setup.status.unoffered"))).toBeTruthy();
  });

  it("gives way to a free seat in the status line", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), null, null],
        ready: [Seat.SEAT_1],
        unoffered: [Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));
    expect(screen.getByText(t("setup.status.players", { n: 2 }))).toBeTruthy();
    expect(screen.queryByText(t("setup.status.unoffered"))).toBeNull();
  });

  it("gives way to a human who is not ready in the status line", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [SAM, ai(), ai(), ai()],
        unoffered: [Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.seats.title"));
    expect(
      screen.getByText(
        t("setup.status.notReady", { viewer: "only", names: "" }),
      ),
    ).toBeTruthy();
    expect(screen.queryByText(t("setup.status.unoffered"))).toBeNull();
  });
});

describe("the host's AI menu for a seat that is no longer offered", () => {
  const menu = (n: number) =>
    screen.getByRole<HTMLSelectElement>("combobox", {
      name: t("setup.ai.player.label", { n }),
    });
  const words = (el: HTMLSelectElement) =>
    [...el.options].map((option) => option.textContent);
  const UNAVAILABLE = () => t("setup.ai.player.unavailable");
  const RECKONER = () => "Reckoner";
  const RANDOM = () => t("setup.ai.names.random");

  const game = () =>
    pregameGame({
      seats: [
        SAM,
        ai(undefined, { personality: "random", name: "Random" }),
        ai(undefined, { personality: "reckoner", name: "Reckoner" }),
        ai(undefined, { personality: "retired", name: "" }),
      ],
      unoffered: [Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4],
      viewer: Seat.SEAT_1,
    });

  it("selects a disabled 'No longer available', whether or not the page can name the personality", async () => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.ai.title"));

    for (const n of [2, 3, 4]) {
      const el = menu(n);
      expect(el.selectedOptions[0]?.textContent, `seat ${String(n)}`).toBe(
        UNAVAILABLE(),
      );
      expect(el.selectedOptions[0]?.disabled).toBe(true);
      expect(words(el)).toContain(RECKONER());
      expect(words(el)).toContain(RANDOM());
    }
  });

  it("offers the option on no other seat", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [
          SAM,
          ai(),
          ai(),
          ai(undefined, { personality: "random", name: "Random" }),
        ],
        unoffered: [Seat.SEAT_3],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByText(t("setup.ai.title"));

    expect(words(menu(2))).not.toContain(UNAVAILABLE());
    expect(words(menu(4))).not.toContain(UNAVAILABLE());
    expect(words(menu(3))).toContain(UNAVAILABLE());
  });

  it.each([
    { to: () => RECKONER(), personality: "reckoner" },
    { to: () => RANDOM(), personality: "random" },
  ])(
    "changes the seat as before, at strong, when the host chooses $personality",
    async ({ to, personality }) => {
      const room = setup();
      await room.show(game());
      await screen.findByText(t("setup.ai.title"));

      // Seat 3 held Reckoner already: choosing it again still counts.
      const el = menu(3);
      const option = [...el.options].find((each) => each.textContent === to());
      if (!option) throw new Error("no such option");
      fireEvent.change(el, { target: { value: option.value } });
      await room.settled();

      const calls = room.requests("ChangeAI");
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({
        seat: Seat.SEAT_3,
        personality,
        difficulty: AiDifficulty.STRONG,
      });
    },
  );
});

describe("the scores panel", () => {
  const scores = () => screen.getByRole("table", { name: t("table.scores") });
  const versionedRows = () =>
    within(scores())
      .getAllByRole("row")
      .filter((each) => ANY_VERSION.test(each.textContent));
  const label = versioned("reckoner", "1.0");

  it("shows each AI seat's personality and version at the table, and none on a human's seat", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));

    const rows = versionedRows();
    expect(rows).toHaveLength(2);
    for (const each of rows) {
      expect(within(each).getByText(label)).toBeTruthy();
      expect(each.textContent).not.toContain("Sam");
      expect(each.textContent).not.toContain("Kim");
    }
  });

  it("shows a seat an AI plays for a human who left", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        seats: [SAM, ai(), ai("Lee", { minor: 10 }), ai()],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(versionedRows()).toHaveLength(3);
    expect(
      within(scores()).getByText(
        `${versioned("reckoner", "1.10")} · standing in for Lee`,
      ),
    ).toBeTruthy();
  });

  it("shows nothing for an AI seat whose personality the page cannot name", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        seats: [
          SAM,
          ai(undefined, { personality: "retired", name: "" }),
          KIM,
          ai(),
        ],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(versionedRows()).toHaveLength(1);
  });

  it("shows the version on the Game Over page, once for each AI seat", async () => {
    const room = setup();
    await room.show(finishedGame({ viewer: Seat.SEAT_1 }));

    expect(versionedRows()).toHaveLength(2);
    // Nowhere else on the page: not in the player cards.
    const everywhere = screen.queryAllByText(label);
    expect(everywhere).toHaveLength(2);
    for (const each of everywhere) {
      expect(each.closest("table")).toBe(scores());
    }
  });

  it("shows the version nowhere but the scores panel while a game is played", async () => {
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        completed: [
          roundResult({
            handSize: 3,
            dealer: Seat.SEAT_4,
            trump: Trump.SPADES,
            trumpChooser: Seat.SEAT_1,
            bids: [1, 1, 1, 0],
            tricks: [1, 1, 1, 0],
            scores: [11, 11, 11, 0],
            made: [true, true, true, true],
          }),
        ],
        lastTrick: {
          leader: Seat.SEAT_1,
          cards: cards("2C 3C 4C 5C"),
          winner: Seat.SEAT_4,
        },
        tricksDone: 1,
      }),
    );

    const everywhere = screen.queryAllByText(label);
    expect(everywhere).toHaveLength(2);
    for (const each of everywhere) {
      expect(each.closest("table")).toBe(scores());
    }

    fireEvent.click(
      screen.getByRole("button", { name: t("table.history.button") }),
    );
    await room.settled();
    const history = screen.getByRole("dialog");
    expect(history.textContent).not.toMatch(ANY_VERSION);
  });

  it("is not shown on the abandoned game's page", async () => {
    const room = setup();
    await room.show(abandonedGame());
    expect(screen.queryAllByText(label)).toHaveLength(0);
    expect(document.body.textContent).not.toMatch(ANY_VERSION);
  });
});
