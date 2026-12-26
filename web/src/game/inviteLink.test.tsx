// @vitest-environment jsdom
import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  biddingGame,
  finishedGame,
  playingGame,
  pregameGame,
  trumpGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const CODE = "K7M4";
const link = () => `${window.location.origin}/games/7`;

afterEach(() => {
  Reflect.deleteProperty(navigator, "clipboard");
  window.history.replaceState(null, "", "/");
});

function clipboard(write: () => Promise<void>) {
  const writeText = vi.fn<(text: string) => Promise<void>>(write);
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText },
    configurable: true,
  });
  return writeText;
}

async function shown(game: GameSnapshot) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
    lobby: { listFinishedGames: noFinishedGames },
  });
  // The browser's own address, with queries that no invite may carry.
  window.history.replaceState(null, "", "/games/7?code=OLD2&other=1");
  renderApp({ server, path: "/games/7?other=1" });
  await vi.waitFor(() => {
    expect(games.open()).toBe(1);
  });
  await act(async () => {
    games.send({ message: { case: "snapshot", value: game } });
    await settle();
  });
}

const copyButton = () =>
  screen.queryByRole("button", { name: t("setup.actions.copy") });

async function copy() {
  const button = copyButton();
  if (!button) throw new Error("no copy button");
  await act(async () => {
    fireEvent.click(button);
    await settle();
  });
}

const SETUP = [
  {
    name: "a seated host of a locked game",
    game: () => pregameGame({ viewer: Seat.SEAT_1, joinCode: CODE }),
    code: CODE,
  },
  {
    name: "a seated guest of a locked game",
    game: () =>
      pregameGame({ viewer: Seat.SEAT_1, hostUserId: 2, joinCode: CODE }),
    code: CODE,
  },
  {
    name: "a seated viewer of a game that is not locked",
    game: () => pregameGame({ viewer: Seat.SEAT_1 }),
    code: "",
  },
  {
    name: "a viewer with no seat",
    game: () => pregameGame({}),
    code: "",
  },
];

describe("the setup screen", () => {
  it("shows a seated viewer the code of a locked game, and what it is for", async () => {
    await shown(pregameGame({ viewer: Seat.SEAT_1, joinCode: CODE }));

    expect(screen.getByText(CODE)).toBeTruthy();
    expect(screen.getByText(t("setup.code.description"))).toBeTruthy();
  });

  it.each([
    ["a seated viewer of a game that is not locked", Seat.SEAT_1],
    ["a viewer with no seat", undefined],
  ])("shows %s no code", async (_name, viewer) => {
    await shown(pregameGame({ viewer }));

    expect(screen.queryByText(t("setup.code.description"))).toBeNull();
  });

  it.each(SETUP)("copies the right link for $name", async ({ game, code }) => {
    const writeText = clipboard(() => Promise.resolve());
    await shown(game());
    await copy();

    expect(writeText).toHaveBeenCalledExactlyOnceWith(
      code ? `${link()}?code=${code}` : link(),
    );
    expect(screen.getByText(t("notice.linkCopied"))).toBeTruthy();
  });

  it.each(SETUP)(
    "says what to share when copying fails for $name",
    async ({ game, code }) => {
      clipboard(() => Promise.reject(new Error("denied")));
      await shown(game());
      await copy();

      const notCopied = t("notice.linkNotCopied");
      const withCode = t("notice.codeNotCopied", { code: CODE });
      expect(screen.queryByText(withCode) !== null).toBe(code !== "");
      expect(screen.queryByText(notCopied) !== null).toBe(code === "");
      expect(screen.queryByText(t("notice.linkCopied"))).toBeNull();
      if (code) expect(withCode).toContain(code);
    },
  );
});

const TABLE = [
  { phase: "bidding", game: biddingGame },
  { phase: "trump selection", game: trumpGame },
  { phase: "playing", game: playingGame },
] as const;

describe("the table's actions", () => {
  describe.each(TABLE)("while $phase", ({ game }) => {
    it.each([
      ["a locked game", CODE],
      ["a game that is not locked", ""],
    ])("copy the link for a seated viewer of %s", async (_name, joinCode) => {
      const writeText = clipboard(() => Promise.resolve());
      await shown(game({ viewer: Seat.SEAT_1, joinCode }));
      // The code is in the link alone at the table.
      expect(screen.queryByText(CODE)).toBeNull();
      await copy();

      expect(writeText).toHaveBeenCalledExactlyOnceWith(
        joinCode ? `${link()}?code=${joinCode}` : link(),
      );
      expect(screen.getByText(t("notice.linkCopied"))).toBeTruthy();
    });

    it.each([
      ["a locked game", CODE],
      ["a game that is not locked", ""],
    ])(
      "say what to share when copying fails for %s",
      async (_name, joinCode) => {
        clipboard(() => Promise.reject(new Error("denied")));
        await shown(game({ viewer: Seat.SEAT_1, joinCode }));
        await copy();

        expect(
          screen.getByText(
            joinCode
              ? t("notice.codeNotCopied", { code: joinCode })
              : t("notice.linkNotCopied"),
          ),
        ).toBeTruthy();
      },
    );

    it("offer no link to a viewer with no seat", async () => {
      await shown(game({}));

      expect(screen.getByRole("list", { name: t("table.seats") })).toBeTruthy();
      expect(copyButton()).toBeNull();
    });
  });
});

describe("Game Over", () => {
  it.each([
    ["a seated viewer", Seat.SEAT_1],
    ["a viewer with no seat", undefined],
  ])("offers %s no invite link", async (_name, viewer) => {
    await shown(finishedGame({ viewer }));

    expect(screen.getByText(t("gameOver.kicker"))).toBeTruthy();
    expect(copyButton()).toBeNull();
  });
});
