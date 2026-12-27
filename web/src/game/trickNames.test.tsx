// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import { handSuit } from "../table/cards";
import { rankKey } from "../table/PlayingCard";
import type { Size } from "../table/layout";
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

/** Each seat has a card down, the viewer's included. */
const inPlay = () =>
  playingGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    leader: Seat.SEAT_1,
    plays: cards("2H 3H 4H"),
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

const LAYOUTS: readonly [string, Size, boolean][] = [
  ["a narrow table", { width: 375, height: 640 }, true],
  ["a wide table", { width: 1024, height: 700 }, false],
];

describe.each(LAYOUTS)(
  "the names of the trick's cards on %s",
  (_, size, drawn) => {
    it("name each card with its player, and the viewer's with you (16)", async () => {
      setObservedSize(size);
      const show = setup();
      await show(inPlay());
      await screen.findByRole("group", { name: t("table.status.label") });

      expect(labelsIn(trick())).toEqual(
        [
          by(name("2H"), t("table.you")),
          by(name("3H"), "Bruno"),
          by(name("4H"), "Kim"),
        ].sort(),
      );
      expect(by(name("4H"), "Kim")).toBe("Four of hearts, Kim");
    });

    it("say the winner between the card and its player (16)", async () => {
      setObservedSize(size);
      const show = setup();
      await show(
        playingGame({
          seats: TABLE(),
          viewer: Seat.SEAT_1,
          leader: Seat.SEAT_1,
          plays: cards("2S 3S 4S"),
          toAct: Seat.SEAT_4,
          hand: cards(HAND),
        }),
      );
      await screen.findByRole("group", { name: t("table.status.label") });
      await show(completedTrick());

      expect(labelsIn(trick())).toEqual(
        [
          by(name("2S"), t("table.you")),
          by(name("3S"), "Bruno"),
          by(winning("4S"), "Kim"),
          by(name("5S"), "Dario"),
        ].sort(),
      );
      expect(by(winning("4S"), "Kim")).toBe(
        "Four of spades, winning card, Kim",
      );
    });

    it("keep any name drawn under a card from being heard again (17)", async () => {
      setObservedSize(size);
      const show = setup();
      await show(inPlay());
      await screen.findByRole("group", { name: t("table.status.label") });

      // That the layout is the one this case is for.
      expect(drawnNames().length > 0).toBe(drawn);
      for (const each of drawnNames()) {
        expect(each.closest('[aria-hidden="true"]')).not.toBeNull();
      }
    });

    it("keep the hand's cards' names as they are (17)", async () => {
      setObservedSize(size);
      const show = setup();
      await show(inPlay());
      await screen.findByRole("group", { name: t("table.status.label") });

      const hand = screen.getByRole("list", { name: t("table.hand") });
      expect(labelsIn(hand)).toEqual([name("7C"), name("9D")].sort());
    });
  },
);

describe("the cards of the last trick (17)", () => {
  it("keep their names, with no player in them", async () => {
    // Wide enough for the side column that holds the last trick.
    setObservedSize({ width: 1024, height: 700 });
    const show = setup();
    await show(completedTrick());
    await screen.findByRole("group", { name: t("table.status.label") });

    const panel = screen.getByRole("region", {
      name: t("table.lastTrick.title"),
    });
    const found = within(panel)
      .getAllByRole("img")
      .map((each) => each.getAttribute("aria-label") ?? "")
      .filter((label) => label !== "");
    for (const of of ["2S", "3S", "4S", "5S"]) {
      expect(
        found.some((label) => label === name(of) || label === winning(of)),
        of,
      ).toBe(true);
    }
  });
});
