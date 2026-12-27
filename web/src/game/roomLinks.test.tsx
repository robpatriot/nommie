// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

function setup(path: string) {
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }) },
    game: { watchGame: games.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  return { ...renderApp({ server, path }), games };
}

const lobbyLink = () => {
  const main = screen.getByRole("main");
  return within(main).getByRole("link", { name: t("game.lobby") });
};

describe("the game room's link when the game cannot be shown", () => {
  it("reads Go to the lobby and goes to the lobby, for an address that is no game's", async () => {
    const s = setup("/games/abc");
    expect(await screen.findByText(t("game.notFound.body"))).toBeTruthy();
    expect(t("game.lobby")).toBe("Go to the lobby");
    expect(lobbyLink().getAttribute("href")).toBe("/");

    fireEvent.click(lobbyLink());
    expect(
      await screen.findByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
    expect(s.history.location.pathname).toBe("/");
  });

  it("reads Go to the lobby for a game the server says is missing", async () => {
    const s = setup("/games/7");
    await vi.waitFor(() => {
      expect(s.games.open()).toBe(1);
    });
    await act(async () => {
      s.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
      await settle();
    });
    expect(await screen.findByText(t("game.notFound.body"))).toBeTruthy();
    expect(lobbyLink().getAttribute("href")).toBe("/");
  });
});

describe("the not-found page's link", () => {
  it("reads Go to the lobby and goes to the lobby", async () => {
    const s = setup("/no/such/page");
    const link = await screen.findByRole("link", { name: t("notFound.lobby") });
    expect(t("notFound.lobby")).toBe("Go to the lobby");
    expect(link.getAttribute("href")).toBe("/");

    fireEvent.click(link);
    expect(
      await screen.findByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
    expect(s.history.location.pathname).toBe("/");
  });
});
