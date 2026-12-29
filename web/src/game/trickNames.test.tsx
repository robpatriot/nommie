// @vitest-environment jsdom
import { act, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import { handSuit } from "../table/cards";
import { rankKey } from "../table/PlayingCard";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  card,
  cards,
  human,
  playingGame,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";
import { setObservedSize } from "../test/resizeObserver";

const TABLE = () => [
  human(1, "Sam"),
  ai(undefined, { displayName: "Bruno" }),
  human(3, "Kim"),
  ai(undefined, { displayName: "Dario" }),
];

function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
  });
  renderApp({ server, path: "/games/7" });
  let version = 0n;
  return async (game: GameSnapshot) => {
    await vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
    version++;
    game.version = version;
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game } });
      await settle();
    });
  };
}

const name = (of: string) => {
  const each = card(of);
  return t("cards.name", {
    rank: rankKey(each.rank),
    suit: handSuit(each.suit),
  });
};
const by = (cardName: string, player: string) =>
  t("cards.playedBy", { card: cardName, player });
const winning = (of: string) => t("cards.winning", { card: name(of) });

const labelsIn = (list: HTMLElement) =>
  [...list.querySelectorAll("[aria-label]")]
    .map((each) => each.getAttribute("aria-label") ?? "")
    .sort();
const trick = () => screen.getByRole("list", { name: t("table.trick") });

/** The pieces of text in the trick area that are a player's name. */
function drawnNames(): Element[] {
  const players = ["Sam", "Bruno", "Kim", "Dario", t("table.you")];
  return [...trick().querySelectorAll("*")].filter(
    (each) =>
      each.childElementCount === 0 && players.includes(each.textContent),
  );
}

const HAND = "7C 9D";

/** Three cards down, the viewer's among them. */
const inPlay = () =>
  playingGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    leader: Seat.SEAT_1,
    plays: cards("2S 3S 4S"),
    toAct: Seat.SEAT_4,
    hand: cards(HAND),
  });

const WON: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("2S 3S 4S 5S"),
  winner: Seat.SEAT_3,
};
const completedTrick = () =>
  playingGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    tricks: [WON],
    leader: Seat.SEAT_3,
    toAct: Seat.SEAT_3,
    hand: cards(HAND),
  });

it("a trick's cards are named with their players, and the winner's as winning", async () => {
  const show = setup();
  await show(inPlay());
  await screen.findByRole("group", { name: t("table.status.label") });
  expect(labelsIn(trick())).toEqual(
    [
      by(name("2S"), t("table.you")),
      by(name("3S"), "Bruno"),
      by(name("4S"), "Kim"),
    ].sort(),
  );

  await show(completedTrick());
  expect(labelsIn(trick())).toEqual(
    [
      by(name("2S"), t("table.you")),
      by(name("3S"), "Bruno"),
      by(winning("4S"), "Kim"),
      by(name("5S"), "Dario"),
    ].sort(),
  );
});

it("a name drawn under a card on a narrow table is not heard again", async () => {
  setObservedSize({ width: 375, height: 640 });
  const show = setup();
  await show(inPlay());
  await screen.findByRole("group", { name: t("table.status.label") });

  expect(drawnNames()).toHaveLength(3);
  for (const each of drawnNames()) {
    expect(each.closest('[aria-hidden="true"]')).not.toBeNull();
  }
});
