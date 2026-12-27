// @vitest-environment jsdom
import { act, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type Card, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Settings } from "../gen/nommie/v1/user_pb";
import { handSuit } from "../table/cards";
import { rankKey } from "../table/PlayingCard";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
import {
  biddingGame,
  cards,
  playingGame,
  roundResult,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup(settings: Settings = someSettings()) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
    ...app,
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    async wait(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    /** The user stream tells of new settings. */
    async account(next: Settings) {
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "account",
            value: { user: aUser(), settings: next },
          },
        });
        await settle();
      });
    },
  };
}

const T1: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("2S 3S 4S 5S"),
  winner: Seat.SEAT_4,
};
const T2: TrickSpec = {
  leader: Seat.SEAT_4,
  cards: cards("2D 3D 4D 5D"),
  winner: Seat.SEAT_3,
};
const T3: TrickSpec = {
  leader: Seat.SEAT_3,
  cards: cards("6S 7S 8S 9S"),
  winner: Seat.SEAT_1,
};

const before = () =>
  playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 5,
    hand: cards("2H 3H"),
    tricks: [T1],
  });
/** A trick has completed since `before`. */
const after = () =>
  playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 5,
    hand: cards("2H 3H"),
    tricks: [T1, T2],
    leader: Seat.SEAT_3,
    plays: cards("6C"),
    toAct: Seat.SEAT_4,
  });
const endingRound = () =>
  playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 3,
    hand: cards("2H"),
    tricks: [T1, T2],
    leader: Seat.SEAT_2,
    plays: cards("9C 10C JC"),
    toAct: Seat.SEAT_1,
    playable: cards("2H"),
  });
const nextRound = () =>
  biddingGame({
    viewer: Seat.SEAT_1,
    round: 2,
    handSize: 5,
    hand: cards("2H 3H 4H 5H 6H"),
    completed: [
      roundResult({
        dealer: Seat.SEAT_4,
        bids: [1, 1, 1, 0],
        tricks: [1, 1, 1, 0],
        scores: [11, 11, 11, 10],
        handSize: 3,
        trumpChooser: Seat.SEAT_1,
        made: [true, true, true, true],
      }),
    ],
    lastTrick: T3,
  });

function name(of: Card): string {
  return t("cards.name", { rank: rankKey(of.rank), suit: handSuit(of.suit) });
}
const WINNING_SUFFIX = t("cards.winning", { card: "" });

/**
 * The cards in the trick area, by name, without any winning mark or who
 * played them, sorted.
 */
function trickNames(): string[] {
  const list = screen.queryByRole("list", { name: t("table.trick") });
  if (!list) return [];
  return [...list.querySelectorAll("[aria-label]")]
    .map((each) =>
      (each.getAttribute("aria-label") ?? "")
        .replace(WINNING_SUFFIX, "")
        .replace(/, [^,]+$/, ""),
    )
    .sort();
}
const held = () => cards("2D 3D 4D 5D").map(name).sort();
const latest = () => cards("6C").map(name).sort();

describe("a change of the pause settings", () => {
  it("lengthens the next hold, with no reload", async () => {
    const room = setup();
    await room.show(before());
    await screen.findByRole("list", { name: t("table.hand") });
    await room.account(someSettings({ pauseMs: 5000 }));
    await room.show(after());

    await room.wait(4999);
    expect(trickNames()).toEqual(held());
    await room.wait(1);
    expect(trickNames()).toEqual(latest());
  });

  it("shortens the next hold", async () => {
    const room = setup(someSettings({ pauseMs: 5000 }));
    await room.show(before());
    await room.account(someSettings({ pauseMs: 1000 }));
    await room.show(after());

    await room.wait(999);
    expect(trickNames()).toEqual(held());
    await room.wait(1);
    expect(trickNames()).toEqual(latest());
  });

  it("holds nothing from the next trick when the length becomes 0", async () => {
    const room = setup();
    await room.show(before());
    await room.account(someSettings({ pauseMs: 0 }));
    await room.show(after());
    expect(trickNames()).toEqual(latest());
  });

  it("stops the holds of tricks when their box is unticked, and not those of rounds", async () => {
    const room = setup();
    await room.show(before());
    await room.account(someSettings({ pauseBetweenTricks: false }));
    await room.show(after());
    expect(trickNames()).toEqual(latest());
  });

  it("stops the holds of rounds when their box is unticked, and not those of tricks", async () => {
    const room = setup();
    await room.show(endingRound());
    await room.account(someSettings({ pauseAtRoundEnd: false }));
    await room.show(nextRound());
    expect(trickNames()).toEqual([]);
  });

  it("holds a round of the length in force when it starts", async () => {
    const room = setup();
    await room.show(endingRound());
    await room.account(someSettings({ pauseMs: 4000 }));
    await room.show(nextRound());
    expect(trickNames()).toEqual(cards("6S 7S 8S 9S").map(name).sort());
    await room.wait(3999);
    expect(trickNames()).not.toEqual([]);
    await room.wait(1);
    expect(trickNames()).toEqual([]);
  });

  it("holds again once a box is ticked again", async () => {
    const room = setup(someSettings({ pauseBetweenTricks: false }));
    await room.show(before());
    await room.account(someSettings({ pauseBetweenTricks: true }));
    await room.show(after());
    expect(trickNames()).toEqual(held());
  });

  describe("during a hold already running", () => {
    it("does not lengthen it", async () => {
      const room = setup();
      await room.show(before());
      await room.show(after());
      await room.wait(500);
      await room.account(someSettings({ pauseMs: 9000 }));
      await room.wait(1499);
      expect(trickNames()).toEqual(held());
      await room.wait(1);
      expect(trickNames()).toEqual(latest());
      await room.wait(10_000);
      expect(trickNames()).toEqual(latest());
    });

    it("does not shorten it, even to 0", async () => {
      const room = setup(someSettings({ pauseMs: 5000 }));
      await room.show(before());
      await room.show(after());
      await room.wait(1000);
      await room.account(someSettings({ pauseMs: 0 }));
      await room.wait(3999);
      expect(trickNames()).toEqual(held());
      await room.wait(1);
      expect(trickNames()).toEqual(latest());
    });

    it("is not ended by unticking its box", async () => {
      const room = setup();
      await room.show(before());
      await room.show(after());
      await room.account(someSettings({ pauseBetweenTricks: false }));
      expect(trickNames()).toEqual(held());
      await room.wait(1999);
      expect(trickNames()).toEqual(held());
      await room.wait(1);
      expect(trickNames()).toEqual(latest());
    });
  });
});
