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
import { finishedGame, playingGame, pregameGame } from "../test/gameSnapshots";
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

describe("the setup screen", () => {
  it("shows the code of a locked game to a seated viewer", async () => {
    await shown(pregameGame({ viewer: Seat.SEAT_1, joinCode: CODE }));
    expect(screen.getByText(CODE)).toBeTruthy();
    expect(screen.getByText(t("setup.code.description"))).toBeTruthy();
  });

  it("shows no code when the game has none to give", async () => {
    await shown(pregameGame({}));
    expect(screen.queryByText(t("setup.code.description"))).toBeNull();
  });

  it.each([
    ["with its code, of a locked game", CODE, () => `${link()}?code=${CODE}`],
    ["without one, of a game that is not locked", "", link],
  ])("copies the link %s", async (_what, joinCode, expected) => {
    const writeText = clipboard(() => Promise.resolve());
    await shown(pregameGame({ viewer: Seat.SEAT_1, joinCode }));
    await copy();
    expect(writeText).toHaveBeenCalledExactlyOnceWith(expected());
    expect(screen.getByText(t("notice.linkCopied"))).toBeTruthy();
  });

  it.each([
    ["the code of a locked game", CODE],
    ["the address of a game that is not locked", ""],
  ])("says to share %s when copying fails", async (_what, joinCode) => {
    clipboard(() => Promise.reject(new Error("denied")));
    await shown(pregameGame({ viewer: Seat.SEAT_1, joinCode }));
    await copy();
    expect(
      screen.getByText(
        joinCode
          ? t("notice.codeNotCopied", { code: joinCode })
          : t("notice.linkNotCopied"),
      ),
    ).toBeTruthy();
    expect(screen.queryByText(t("notice.linkCopied"))).toBeNull();
  });
});

describe("the table", () => {
  it("copies the same link for a seated viewer", async () => {
    const writeText = clipboard(() => Promise.resolve());
    await shown(playingGame({ viewer: Seat.SEAT_1, joinCode: CODE }));
    // The code is in the link alone at the table.
    expect(screen.queryByText(CODE)).toBeNull();
    await copy();
    expect(writeText).toHaveBeenCalledExactlyOnceWith(`${link()}?code=${CODE}`);
  });

  it("offers no link to a viewer with no seat", async () => {
    await shown(playingGame({}));
    expect(screen.getByRole("list", { name: t("table.seats") })).toBeTruthy();
    expect(copyButton()).toBeNull();
  });
});

it("offers no link once the game is over", async () => {
  await shown(finishedGame({ viewer: Seat.SEAT_1 }));
  expect(screen.getByText(t("gameOver.kicker"))).toBeTruthy();
  expect(copyButton()).toBeNull();
});
