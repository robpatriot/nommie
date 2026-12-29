// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  AiDifficulty,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { ai, biddingGame, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup(options: { refuseChange?: boolean } = {}) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      addAI: () => ({ version: 0n }),
      changeAI: () => {
        if (options.refuseChange) throw serverError(ErrorCode.VERSION_CONFLICT);
        return { version: 0n };
      },
    },
  });
  renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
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

const SAM = human(1, "Sam");
/** An AI player that the page has no words of its own for. */
const ZED = {
  personality: "zed",
  name: "Zed",
  difficulties: [AiDifficulty.WEAK, AiDifficulty.STRONG],
};
const RANDOM = {
  personality: "random",
  name: "Random",
  difficulties: [AiDifficulty.STRONG],
};
const OFFERED = [ZED, RANDOM];
const UNAVAILABLE = t("setup.ai.player.unavailable");
const RANDOM_NAME = t("setup.ai.names.random");

const versioned = (name: string, version: string) =>
  t("setup.ai.player.versioned", { name, version });

const menu = (n: number) =>
  screen.getByRole<HTMLSelectElement>("combobox", {
    name: t("setup.ai.player.label", { n }),
  });
const words = (el: HTMLSelectElement) =>
  [...el.options].map((option) => option.textContent);
const shown = (el: HTMLSelectElement) => el.selectedOptions[0]?.textContent;
const button = (name: string) =>
  screen.getByRole<HTMLButtonElement>("button", { name });

/** The seat list's row for a seat. */
function row(n: number): HTMLElement {
  const section = screen.getByRole("heading", {
    name: t("setup.seats.title"),
  }).parentElement;
  const found = within(section as HTMLElement).getByRole("list").children[
    n - 1
  ];
  if (!(found instanceof HTMLElement)) throw new Error(`no row ${String(n)}`);
  return found;
}

describe("the host's menu of an AI seat", () => {
  /** Sam hosts; seat 2 is a Random player. */
  const HOST = () =>
    pregameGame({
      seats: [SAM, ai(undefined, RANDOM), null, null],
      viewer: Seat.SEAT_1,
      offered: OFFERED,
    });

  it("lists the AI players offered in order, one the page has no words for by its name, with the seat's own chosen", async () => {
    const room = setup();
    await room.show(HOST());
    expect(words(menu(2))).toEqual(["Zed", RANDOM_NAME]);
    expect(shown(menu(2))).toBe(RANDOM_NAME);
  });

  it("sends ChangeAI with the player chosen, its first difficulty and the latest version", async () => {
    const room = setup();
    await room.show(HOST());
    await room.show(HOST());
    fireEvent.change(menu(2), { target: { value: "zed" } });
    await room.settled();
    expect(room.requests("ChangeAI")).toHaveLength(1);
    expect(room.requests("ChangeAI")[0]).toMatchObject({
      gameId: 7n,
      version: 2n,
      seat: Seat.SEAT_2,
      personality: "zed",
      difficulty: AiDifficulty.WEAK,
    });
  });

  it("returns to the seat's player when the change fails", async () => {
    const room = setup({ refuseChange: true });
    await room.show(HOST());
    fireEvent.change(menu(2), { target: { value: "zed" } });
    await room.settled();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.VERSION_CONFLICT"),
    );
    expect(shown(menu(2))).toBe(RANDOM_NAME);
    expect(menu(2).disabled).toBe(false);
  });
});

describe("Add AI player", () => {
  const alone = (offered: typeof OFFERED) =>
    pregameGame({
      seats: [SAM, null, null, null],
      viewer: Seat.SEAT_1,
      offered,
    });

  it("sends the first player offered and its first difficulty", async () => {
    const room = setup();
    await room.show(alone(OFFERED));
    fireEvent.click(button(t("setup.ai.add")));
    await room.settled();
    expect(room.requests("AddAI")).toHaveLength(1);
    expect(room.requests("AddAI")[0]).toMatchObject({
      personality: "zed",
      difficulty: AiDifficulty.WEAK,
    });
  });

  it("is disabled when none is offered", async () => {
    const room = setup();
    await room.show(alone([]));
    expect(button(t("setup.ai.add")).disabled).toBe(true);
  });
});

it("says when a seat's AI player is no longer offered, and keeps the game from starting", async () => {
  const room = setup();
  await room.show(
    pregameGame({
      seats: [SAM, ai(undefined, RANDOM), ai(undefined, RANDOM), ai()],
      ready: [Seat.SEAT_1],
      unoffered: [Seat.SEAT_2],
      viewer: Seat.SEAT_1,
      offered: OFFERED,
    }),
  );
  expect(words(menu(2))).toEqual([UNAVAILABLE, "Zed", RANDOM_NAME]);
  expect(shown(menu(2))).toBe(UNAVAILABLE);
  expect(menu(2).selectedOptions[0]?.disabled).toBe(true);
  expect(words(menu(3))).not.toContain(UNAVAILABLE);
  expect(within(row(2)).getByText(UNAVAILABLE)).toBeTruthy();
  expect(within(row(3)).queryByText(UNAVAILABLE)).toBeNull();

  expect(screen.getByText(t("setup.status.unoffered"))).toBeTruthy();
  expect(button(t("setup.start.button")).disabled).toBe(true);
});

describe("the name and version of an AI seat's player", () => {
  it("are on its row of the seat list, and on no other", async () => {
    const room = setup();
    await room.show(
      pregameGame({
        seats: [
          SAM,
          ai(undefined, { ...RANDOM, major: 2, minor: 10 }),
          ai(undefined, ZED),
          null,
        ],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(
      within(row(2)).getByText(versioned(RANDOM_NAME, "2.10")),
    ).toBeTruthy();
    expect(within(row(3)).getByText(versioned("Zed", "1.0"))).toBeTruthy();
    expect(row(1).textContent).not.toMatch(/\d\.\d/);
    expect(row(4).textContent).not.toMatch(/\d\.\d/);
  });

  it("are in the scores, with whom a stand-in plays for, and left out when the server sent no name", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        seats: [
          SAM,
          ai(undefined, ZED),
          ai("Lee", RANDOM),
          ai(undefined, { personality: "retired", name: "" }),
        ],
        viewer: Seat.SEAT_1,
      }),
    );
    const scores = screen.getByRole("table", { name: t("table.scores") });
    const lines = within(scores)
      .getAllByRole("row")
      .map((each) => each.textContent);
    expect(lines[0]).not.toMatch(/\d\.\d/);
    expect(lines[1]).toContain(versioned("Zed", "1.0"));
    expect(lines[2]).toContain(versioned(RANDOM_NAME, "1.0"));
    expect(lines[2]).toContain("Lee");
    expect(lines[3]).not.toMatch(/\d\.\d/);
  });
});
