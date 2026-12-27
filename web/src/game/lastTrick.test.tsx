// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  Seat,
  Trump,
  type Card,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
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
  biddingGame,
  card,
  cards,
  playingGame,
  roundResult,
  trumpGame,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  return {
    ...app,
    async show(game: GameSnapshot) {
      await opened();
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    async pass(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
  };
}

function name(of: Card): string {
  return t("cards.name", { rank: rankKey(of.rank), suit: handSuit(of.suit) });
}
const named = (of: string) => name(card(of));
const winning = (of: string) => t("cards.winning", { card: named(of) });

const panel = () =>
  screen.getByRole("region", { name: t("table.lastTrick.title") });
const noPanel = () =>
  screen.queryByRole("region", { name: t("table.lastTrick.title") });

/** The panel's entries, in the order shown: the card's label and the text. */
function entries() {
  return within(panel())
    .getAllByRole("listitem")
    .map((item) => ({
      card: item.querySelector("[aria-label]")?.getAttribute("aria-label"),
      text: item.textContent,
    }));
}

const FIRST: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("2S 3S 4S 5S"),
  winner: Seat.SEAT_4,
};
/** Led by seat 4 and won by seat 3 with the queen. */
const SECOND: TrickSpec = {
  leader: Seat.SEAT_4,
  cards: cards("2H 3H QH 4H"),
  winner: Seat.SEAT_3,
};
const BIDS = [1, 0, 1, 1];

function playing(
  tricks: readonly TrickSpec[],
  extra: Parameters<typeof playingGame>[0] = {},
) {
  return playingGame({
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_3,
    round: 1,
    dealer: Seat.SEAT_4,
    handSize: 4,
    bids: BIDS,
    trump: Trump.HEARTS,
    tricks,
    leader: Seat.SEAT_3,
    hand: cards("7C 9D"),
    ...extra,
  });
}

describe("the Last trick panel", () => {
  it("is at the head of the side column while a round is played (L1)", async () => {
    const room = setup();
    await room.show(playing([FIRST]));
    await screen.findByRole("group", { name: t("table.status.label") });
    const shown = panel();
    expect(shown.parentElement?.firstElementChild).toBe(shown);
  });

  it("is not shown while a round is bid or awaits its trump (L1)", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(noPanel()).toBeNull();

    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    expect(noPanel()).toBeNull();
  });

  it("shows the most recent completed trick: its players, in play order, and its winning card (L2)", async () => {
    const room = setup();
    await room.show(playing([FIRST, SECOND]));
    await screen.findByRole("group", { name: t("table.status.label") });
    // Led by seat 4, so seats 4, 1, 2 and 3 played in that order.
    const shown = entries();
    expect(shown.map((entry) => entry.card)).toEqual([
      named("4H"),
      named("2H"),
      named("3H"),
      winning("QH"),
    ]);
    expect(shown[0]?.text).toContain("HAL (2)");
    expect(shown[1]?.text).toContain("Sam");
    expect(shown[2]?.text).toContain("HAL");
    expect(shown[2]?.text).not.toContain("HAL (2)");
    expect(shown[3]?.text).toContain("Kim");
  });

  it("says no trick has completed before the round's first does (L2)", async () => {
    const room = setup();
    await room.show(playing([]));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(within(panel()).getByText(t("table.lastTrick.none"))).toBeTruthy();
    expect(within(panel()).queryAllByRole("listitem")).toHaveLength(0);
  });

  it("shows the trick before the held one during a trick hold (L3)", async () => {
    const room = setup();
    await room.show(playing([FIRST]));
    await screen.findByRole("group", { name: t("table.status.label") });
    await room.show(playing([FIRST, SECOND]));
    // The hold shows SECOND on the table, and the panel the trick before it.
    expect(entries().map((entry) => entry.card)).toEqual([
      named("2S"),
      named("3S"),
      named("4S"),
      winning("5S"),
    ]);
    expect(entries()[0]?.text).toContain("Sam");

    await room.pass(2000);
    expect(entries().map((entry) => entry.card)).toContain(winning("QH"));
  });

  it("says no trick completed when the held trick is the round's first (L3)", async () => {
    const room = setup();
    await room.show(playing([]));
    await screen.findByRole("group", { name: t("table.status.label") });
    await room.show(playing([FIRST]));
    expect(within(panel()).getByText(t("table.lastTrick.none"))).toBeTruthy();
    expect(within(panel()).queryAllByRole("listitem")).toHaveLength(0);
  });

  it("shows the trick before the round's last during a round hold, though the latest is a bid (L4)", async () => {
    const earlier = roundResult({
      dealer: Seat.SEAT_4,
      bids: [1, 0, 1, 0],
      trump: Trump.SPADES,
      tricks: [1, 1, 0, 0],
      scores: [11, 1, 0, 10],
      handSize: 2,
      trumpChooser: Seat.SEAT_4,
      made: [true, false, false, true],
    });
    const trickA: TrickSpec = {
      leader: Seat.SEAT_3,
      cards: cards("3C AC 2C 4C"),
      winner: Seat.SEAT_2,
    };
    const last: TrickSpec = {
      leader: Seat.SEAT_2,
      cards: cards("QD 5D 6D 7D"),
      winner: Seat.SEAT_1,
    };
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        round: 1,
        dealer: Seat.SEAT_4,
        handSize: 2,
        bids: [1, 0, 1, 0],
        trump: Trump.SPADES,
        tricks: [trickA],
        tricksWon: [0, 1, 0, 0],
        leader: Seat.SEAT_2,
        plays: cards("5D 6D 7D"),
        hand: cards("QD"),
        playable: cards("QD"),
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_4,
        round: 2,
        dealer: Seat.SEAT_1,
        hand: cards("2C 3D 4S"),
        completed: [earlier],
        lastTrick: last,
      }),
    );
    // Led by seat 3: seats 3, 4, 1 and 2 played in that order.
    expect(entries().map((entry) => entry.card)).toEqual([
      named("2C"),
      named("4C"),
      named("3C"),
      winning("AC"),
    ]);

    await room.pass(2000);
    expect(noPanel()).toBeNull();
  });
});
