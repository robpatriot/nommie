// @vitest-environment jsdom
import { act, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import tiles from "./ActionTile.module.css";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import {
  ai,
  biddingGame,
  finishedGame,
  human,
  pregameGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** Game 7's room, seen by an admin who is also the host, so that Delete shows everywhere. */
async function roomShowing(game: GameSnapshot) {
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser({ admin: true }) }) },
    game: { watchGame: games.handler },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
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
  await screen.findByRole("main");
}

const deleteButton = () =>
  screen.getByRole("button", { name: t("room.delete.button") });
const leaveButton = () =>
  screen.getByRole("button", { name: t("room.leave.button") });

/** The class only the delete tile carries: the first its name stands for. */
const deleteClass = () => (tiles.delete ?? "").split(" ")[0] ?? "";

describe("the Delete game button", () => {
  const rooms = [
    ["the table", () => biddingGame({ viewer: Seat.SEAT_1, hostUserId: 1 })],
    [
      "the setup screen",
      () =>
        pregameGame({
          seats: [human(1, "Sam"), ai(), null, null],
          hostUserId: 1,
          viewer: Seat.SEAT_1,
        }),
    ],
    ["Game Over", () => finishedGame({ viewer: Seat.SEAT_1 })],
  ] as const;

  it.each(rooms)("is the delete tile on %s", async (_where, game) => {
    await roomShowing(game());
    expect(deleteClass()).not.toBe("");
    expect(deleteButton().classList.contains(deleteClass())).toBe(true);
  });

  it.each(rooms)("is described by its warning on %s", async (_where, game) => {
    await roomShowing(game());
    const id = deleteButton().getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(id)?.textContent).toBe(
      t("room.delete.kicker"),
    );
  });

  it.each(rooms)("leaves Leave without it on %s", async (_where, game) => {
    await roomShowing(game());
    expect(leaveButton().classList.contains(deleteClass())).toBe(false);
  });
});
