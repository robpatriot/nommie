// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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

/** A way of closing a dialog, given the dialog and its button's name. */
type Close = (dialog: HTMLElement, button: string) => void;

const WAYS: readonly [string, Close][] = [
  [
    "Escape",
    (dialog) => {
      fireEvent.keyDown(document.activeElement ?? dialog, { key: "Escape" });
    },
  ],
  [
    "the browser's cancel",
    (dialog) => {
      fireEvent(dialog, new Event("cancel", { cancelable: true }));
    },
  ],
  [
    "its button",
    (dialog, button) => {
      fireEvent.click(within(dialog).getByRole("button", { name: button }));
    },
  ],
  [
    "a press on the backdrop",
    (dialog) => {
      fireEvent.click(dialog);
    },
  ],
];

/**
 * How the opener is pressed: from the keyboard it has the focus; by pointer
 * some browsers give a button none.
 */
const PRESSES: readonly [string, boolean][] = [
  ["pressed with the focus", true],
  ["pressed without taking the focus", false],
];

const CASES = PRESSES.flatMap(([how, focused]) =>
  WAYS.map(([way, close]) => [way, how, focused, close] as const),
);

function openBy(opener: HTMLElement, focused: boolean) {
  if (focused) {
    act(() => {
      opener.focus();
    });
  }
  fireEvent.click(opener);
}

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
    what: "the lobby's Create game dialog (18)",
    open: lobby,
    opener: () => screen.getByRole("button", { name: t("lobby.create") }),
    title: t("lobby.createDialog.title"),
    button: t("lobby.createDialog.cancel"),
  },
  {
    what: "the score sheet (18)",
    open: table,
    opener: () =>
      screen.getByRole("button", { name: t("table.history.button") }),
    title: t("table.history.title"),
    button: t("table.history.close"),
  },
];

describe.each(DIALOGS)("$what", ({ open, opener, title, button }) => {
  it.each(CASES)(
    "gives its opener the focus, closed by %s, the opener %s",
    async (_, __, focused, close) => {
      await open();
      const from = opener();
      openBy(from, focused);
      const dialog = screen.getByRole("dialog", { name: title });
      expect(dialog.contains(document.activeElement)).toBe(true);

      close(dialog, button);

      expect(screen.queryByRole("dialog")).toBeNull();
      expect(document.activeElement).toBe(from);
    },
  );
});
