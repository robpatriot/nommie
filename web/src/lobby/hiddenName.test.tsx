// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const MESSAGE = t("errors.NAME_HIDDEN_CHARACTER");

const refuse = (): never => {
  throw serverError(ErrorCode.NAME_HIDDEN_CHARACTER);
};

const settled = () =>
  act(async () => {
    await settle();
  });

describe("a refusal for a hidden character in a name", () => {
  it("is shown by the display name card, which keeps the text", async () => {
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: {
        getMe: () => ({ user: aUser(), settings: someSettings() }),
        watchUser: users.handler,
        setDisplayName: refuse,
      },
    });
    renderApp({ server, path: "/settings" });
    await screen.findByRole("heading", { level: 1 });
    await vi.waitFor(() => {
      expect(users.open()).toBe(1);
    });
    const field = screen.getByLabelText<HTMLInputElement>(
      t("settings.displayName.label"),
    );
    fireEvent.change(field, { target: { value: "Grace" } });
    const form = field.closest("form");
    if (!form) throw new Error("the field is in no form");
    fireEvent.submit(form);
    await settled();

    expect(screen.getByRole("alert").textContent).toContain(MESSAGE);
    expect(form.contains(screen.getByRole("alert"))).toBe(true);
    expect(field.value).toBe("Grace");
  });

  it("is shown inside the create-game dialog", async () => {
    const lobby: LobbyStreams = driveStreams();
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: { createGame: refuse },
      lobby: {
        watchLobby: lobby.handler,
        listFinishedGames: noFinishedGames,
      },
    });
    renderApp({ server });
    await screen.findByRole("button", {
      name: t("header.account.menu", { name: "Ada" }),
    });
    await vi.waitFor(() => {
      expect(lobby.open()).toBe(1);
    });
    await act(async () => {
      lobby.send({
        message: { case: "lists", value: { token: "t", gamesToJoin: [] } },
      });
      await settle();
    });
    fireEvent.click(screen.getByRole("button", { name: t("lobby.create") }));
    const dialog = screen.getByRole("dialog", {
      name: t("lobby.createDialog.title"),
    });
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: t("lobby.createDialog.create"),
      }),
    );
    await settled();

    expect(screen.getByRole("alert").textContent).toContain(MESSAGE);
    expect(dialog.contains(screen.getByRole("alert"))).toBe(true);
  });

  it("is shown by the room's rename", async () => {
    const games: GameStreams = driveStreams();
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: { watchGame: games.handler, renameGame: refuse },
      lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    });
    renderApp({ server, path: "/games/7" });
    await vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
    const game = pregameGame({ viewer: Seat.SEAT_1 });
    game.version = 1n;
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game } });
      await settle();
    });
    await screen.findByRole("main");
    fireEvent.click(
      screen.getByRole("button", { name: t("setup.actions.rename") }),
    );
    const field = within(screen.getByRole("dialog")).getByRole("textbox");
    fireEvent.change(field, { target: { value: "Friday" } });
    const form = field.closest("form");
    if (!form) throw new Error("no form");
    fireEvent.submit(form);
    await settled();

    expect(screen.getByRole("alert").textContent).toContain(MESSAGE);
  });
});
