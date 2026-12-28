// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat } from "../gen/nommie/v1/game_pb";
import { RETRY_CAP_MS } from "../live/timings";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, type FakeServer } from "../test/fakeServer";
import { finishedGameEntry, noFinishedGames } from "../test/finishedGames";
import {
  ai,
  biddingGame,
  cards,
  human,
  pregameGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

const LIMIT_MS = 12_000;

const silent = () => new Promise<never>(() => undefined);

function calls(server: FakeServer, method: string) {
  return server.received.filter((call) =>
    call.procedure.endsWith(`/${method}`),
  );
}

async function settled() {
  await act(async () => {
    await settle();
  });
}

const accountMenu = () =>
  screen.queryByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });

describe("start-up whose GetMe is never answered", () => {
  it("is tried again after the limit by itself, and the app opens when the second is answered", async () => {
    const users: UserStreams = driveStreams();
    let asked = 0;
    let answer: () => void = () => undefined;
    const second = new Promise<{ user: ReturnType<typeof aUser> }>(
      (resolve) => {
        answer = () => {
          resolve({ user: aUser() });
        };
      },
    );
    const server = createFakeServer({
      user: {
        getMe: () => (asked++ === 0 ? silent() : second),
        watchUser: users.handler,
      },
      lobby: {
        watchLobby: emptyLobby,
        listFinishedGames: noFinishedGames,
      },
    });
    const { clock } = renderApp({ server });

    await act(() => clock.advance(LIMIT_MS - 1));
    expect(calls(server, "GetMe")).toHaveLength(1);

    await act(() => clock.advance(1 + RETRY_CAP_MS));
    expect(calls(server, "GetMe")).toHaveLength(2);
    expect(accountMenu()).toBeNull();

    answer();
    await settled();
    expect(accountMenu()).not.toBeNull();
    expect(
      screen.getByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
  });
});

describe("a CreateGame that is never answered", () => {
  it("shows the TIMEOUT error in the dialog, is not sent again, and the dialog can be cancelled", async () => {
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: { createGame: silent },
      lobby: {
        watchLobby: emptyLobby,
        listFinishedGames: noFinishedGames,
      },
    });
    const { clock } = renderApp({ server });
    fireEvent.click(
      await screen.findByRole("button", { name: t("lobby.create") }),
    );
    const dialog = screen.getByRole("dialog");
    fireEvent.click(
      within(dialog).getByRole("button", {
        name: t("lobby.createDialog.create"),
      }),
    );

    await act(() => clock.advance(LIMIT_MS - 1));
    expect(calls(server, "CreateGame")).toHaveLength(1);
    expect(within(dialog).queryByRole("alert")).toBeNull();

    await act(() => clock.advance(1));
    expect(within(dialog).getByRole("alert").textContent).toContain(
      t("errors.TIMEOUT"),
    );

    await act(() => clock.advance(5 * LIMIT_MS));
    expect(calls(server, "CreateGame")).toHaveLength(1);

    const cancel = within(dialog).getByRole<HTMLButtonElement>("button", {
      name: t("lobby.createDialog.cancel"),
    });
    expect(cancel.disabled).toBe(false);
    fireEvent.click(cancel);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe.each([
  ["the lobby", "/"],
  ["the history page", "/history"],
])("a list of finished games never answered on %s", (_where, path) => {
  it("is asked again by itself after the limit, with no error, and shows the second answer", async () => {
    const users: UserStreams = driveStreams();
    let answering = false;
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      lobby: {
        watchLobby: emptyLobby,
        listFinishedGames: () =>
          answering
            ? { games: [finishedGameEntry()], nextPageToken: "" }
            : silent(),
      },
    });
    const { clock } = renderApp({ server, path });
    await vi.waitFor(() => {
      expect(calls(server, "ListFinishedGames")).not.toHaveLength(0);
    });
    await settled();
    // Strict mode mounts twice, so the list may have been asked for, and
    // given up, once before.
    const first = calls(server, "ListFinishedGames").length;
    answering = true;

    await act(() => clock.advance(LIMIT_MS - 1));
    expect(calls(server, "ListFinishedGames")).toHaveLength(first);
    expect(screen.queryByText("Friday game")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();

    // The back-off follows the limit: nothing is sent the moment it runs out.
    await act(() => clock.advance(1));
    expect(calls(server, "ListFinishedGames")).toHaveLength(first);
    expect(screen.queryByRole("alert")).toBeNull();

    await act(() => clock.advance(RETRY_CAP_MS));
    expect(calls(server, "ListFinishedGames")).toHaveLength(first + 1);
    expect(screen.getByText("Friday game")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe.each([
  {
    procedure: "SetReady",
    label: t("setup.ready.mark"),
    game: () =>
      pregameGame({
        seats: [human(1, "Sam"), human(2, "Kim"), null, null],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
  },
  {
    procedure: "StartGame",
    label: t("setup.start.button"),
    game: () =>
      pregameGame({
        seats: [human(1, "Sam"), human(2, "Kim"), ai(), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
  },
])("a $procedure that is never answered", ({ procedure, label, game }) => {
  it("raises the TIMEOUT toast at the limit, is not sent again, and its button works again", async () => {
    const games: GameStreams = driveStreams();
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: { watchGame: games.handler, setReady: silent, startGame: silent },
    });
    const { clock } = renderApp({ server, path: "/games/7" });
    await vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game() } });
      await settle();
    });
    const button = () =>
      screen.getByRole<HTMLButtonElement>("button", { name: label });
    const pressed = await screen.findByRole<HTMLButtonElement>("button", {
      name: label,
    });
    fireEvent.click(pressed);

    await act(() => clock.advance(LIMIT_MS - 1));
    expect(calls(server, procedure)).toHaveLength(1);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(pressed.disabled).toBe(true);

    await act(() => clock.advance(1));
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.TIMEOUT"),
    );
    expect(button().disabled).toBe(false);

    await act(() => clock.advance(5 * LIMIT_MS));
    expect(calls(server, procedure)).toHaveLength(1);
    expect(button().disabled).toBe(false);

    fireEvent.click(button());
    await settled();
    expect(calls(server, procedure)).toHaveLength(2);
  });
});

describe("a bid that is never answered", () => {
  it("is sent again by itself after the limit", async () => {
    const games: GameStreams = driveStreams();
    const users: UserStreams = driveStreams();
    let asked = 0;
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: {
        watchGame: games.handler,
        bid: () => (asked++ === 0 ? silent() : { version: 2n }),
      },
    });
    const { clock } = renderApp({ server, path: "/games/7" });
    await vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
    await act(async () => {
      games.send({
        message: {
          case: "snapshot",
          value: biddingGame({
            viewer: Seat.SEAT_1,
            toAct: Seat.SEAT_1,
            hand: cards("2S 9H KC 4D 7D"),
          }),
        },
      });
      await settle();
    });
    fireEvent.change(
      await screen.findByRole("textbox", {
        name: t("table.panel.bid.label"),
      }),
      { target: { value: "3" } },
    );
    fireEvent.click(
      screen.getByRole("button", { name: t("table.panel.bid.submit") }),
      { detail: 1 },
    );

    await act(() => clock.advance(LIMIT_MS - 1));
    expect(calls(server, "Bid")).toHaveLength(1);

    // Short of the streams' own limit on silence, so only the call's applies.
    await act(() => clock.advance(1 + RETRY_CAP_MS));
    const sent = calls(server, "Bid");
    expect(sent).toHaveLength(2);
    expect(sent[1]?.message).toMatchObject({
      gameId: 7n,
      version: 1n,
      tricks: 3,
    });
  });
});
