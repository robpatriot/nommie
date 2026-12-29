// @vitest-environment jsdom
import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { Seat } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { cards, playingGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

// jsdom has no inert page, so a focus() given to the page behind an open
// modal dialog succeeds there and is ignored by a browser. This stands in for
// the browser: while a dialog is open nothing outside it takes the focus, and
// closing it returns the focus to what had it when it opened. A dialog taken
// out of the page without being closed returns nothing.
beforeEach(() => {
  const openedFrom = new WeakMap<HTMLDialogElement, Element | null>();
  const focus = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "focus")
    ?.value as (this: HTMLElement, options?: FocusOptions) => void;
  const method = (name: "showModal" | "close") =>
    Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, name)
      ?.value as (this: HTMLDialogElement) => void;
  const showModal = method("showModal");
  const close = method("close");
  vi.spyOn(HTMLElement.prototype, "focus").mockImplementation(function (
    this: HTMLElement,
    options?: FocusOptions,
  ) {
    const open = document.querySelector("dialog[open]");
    if (open && !open.contains(this)) return;
    focus.call(this, options);
  });
  vi.spyOn(HTMLDialogElement.prototype, "showModal").mockImplementation(
    function (this: HTMLDialogElement) {
      openedFrom.set(this, document.activeElement);
      showModal.call(this);
    },
  );
  vi.spyOn(HTMLDialogElement.prototype, "close").mockImplementation(function (
    this: HTMLDialogElement,
  ) {
    const wasOpen = this.open;
    close.call(this);
    const from = openedFrom.get(this);
    if (wasOpen && from instanceof HTMLElement) from.focus();
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

async function lobby() {
  const lobbies: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    lobby: { watchLobby: lobbies.handler, listFinishedGames: noFinishedGames },
  });
  renderApp({ server });
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
    expect(lobbies.open()).toBe(1);
  });
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    lobbies.send({ message: { case: "lists", value: { token: "t" } } });
    await settle();
  });
}

async function table() {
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
  await act(async () => {
    games.send({
      message: {
        case: "snapshot",
        value: playingGame({
          viewer: Seat.SEAT_1,
          toAct: Seat.SEAT_2,
          hand: cards("7C 9D"),
        }),
      },
    });
    await settle();
  });
}

const DIALOGS = [
  {
    what: "the lobby's Create game dialog",
    open: lobby,
    opener: () => screen.getByRole("button", { name: t("lobby.create") }),
    title: t("lobby.createDialog.title"),
  },
  {
    what: "the score sheet",
    open: table,
    opener: () =>
      screen.getByRole("button", { name: t("table.history.button") }),
    title: t("table.history.title"),
  },
];

// In a browser `web/e2e` closes both dialogs in every other way. Chromium gives
// a pressed button the focus, so it cannot show the opener that never had it.
it.each(DIALOGS)(
  "$what gives its opener the focus, though a press by pointer gave it none",
  async ({ open, opener, title }) => {
    await open();
    const from = opener();
    fireEvent.click(from);
    const dialog = screen.getByRole("dialog", { name: title });
    expect(dialog.contains(document.activeElement)).toBe(true);

    fireEvent(dialog, new Event("cancel", { cancelable: true }));

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(from);
  },
);
