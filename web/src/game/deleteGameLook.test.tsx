// @vitest-environment jsdom
import { act, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import controls from "../styles/controls.module.css";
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

/** Every class the shared `danger` name stands for (it may compose others). */
const dangerClasses = () => (controls.danger ?? "").split(" ").filter(Boolean);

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

  it.each(rooms)(
    "carries the shared danger class on %s",
    async (_where, game) => {
      await roomShowing(game());
      expect(dangerClasses().length).toBeGreaterThan(0);
      for (const name of dangerClasses()) {
        expect(deleteButton().classList.contains(name)).toBe(true);
      }
    },
  );

  it.each(rooms)("leaves Leave without it on %s", async (_where, game) => {
    await roomShowing(game());
    const own = dangerClasses()[0] ?? "";
    expect(leaveButton().classList.contains(own)).toBe(false);
  });
});
