// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, Trump, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import { settle } from "../test/fakeClock";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  biddingGame,
  cards,
  human,
  playingGame,
  roundResult,
  trumpGame,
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
  return {
    async show(game: GameSnapshot) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await Promise.resolve();
      });
      await screen.findByRole("group", { name: t("table.status.label") });
    },
    app,
  };
}

// Plays round 3 to its end, then shows round 4 so that round 3 is held.
async function holdRound(room: ReturnType<typeof setup>) {
  const result = roundResult({
    dealer: Seat.SEAT_2,
    bids: [1, 0, 1, 0],
    trump: Trump.SPADES,
    tricks: [1, 1, 0, 0],
    scores: [11, 1, 0, 10],
    handSize: 2,
    trumpChooser: Seat.SEAT_4,
    made: [true, false, false, true],
  });
  await room.show(
    playingGame({
      viewer: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      round: 3,
      dealer: Seat.SEAT_2,
      handSize: 2,
      hand: cards("QD"),
      playable: cards("QD"),
      plays: cards("5D 6D 7D"),
      bids: [1, 0, 1, 0],
      trump: Trump.SPADES,
      tricks: [
        {
          leader: Seat.SEAT_3,
          cards: cards("3C AC 2C 4C"),
          winner: Seat.SEAT_2,
        },
      ],
      tricksWon: [0, 1, 0, 0],
      leader: Seat.SEAT_2,
      completed: [result, result],
      lastTrick: {
        leader: Seat.SEAT_1,
        cards: cards("8S 9S 10S JS"),
        winner: Seat.SEAT_4,
      },
      totals: [11, 12, 12, 20],
    }),
  );
  await room.show(
    biddingGame({
      viewer: Seat.SEAT_1,
      toAct: Seat.SEAT_4,
      round: 4,
      dealer: Seat.SEAT_3,
      completed: [result, result, result],
      lastTrick: {
        leader: Seat.SEAT_2,
        cards: cards("QD 5D 6D 7D"),
        winner: Seat.SEAT_1,
      },
    }),
  );
  await act(async () => {
    await settle();
  });
}

const trickLabel = () => t("table.facts.trick");
const trickBox = () =>
  screen.queryByText(trickLabel(), { selector: "dt" })?.nextElementSibling;

const plain = { who: (chunks: string) => chunks };
const statusText = () =>
  screen.getByRole("group", { name: t("table.status.label") }).textContent;

describe("the side card's status", () => {
  it.each([
    ["bidding", "Bidding", () => biddingGame({ viewer: Seat.SEAT_1 })],
    ["trump", "Choosing trumps", () => trumpGame({ viewer: Seat.SEAT_1 })],
    ["playing", "Trick play", () => playingGame({ viewer: Seat.SEAT_1 })],
  ] as const)(
    "heads it with the phase while %s",
    async (phase, title, game) => {
      const room = setup();
      await room.show(game());
      expect(t("table.status.phase", { phase })).toBe(title);
      const heading = within(
        screen.getByRole("group", { name: t("table.status.label") }),
      ).getByText(title);
      expect(heading.tagName).toBe("P");
    },
  );

  it("reads 'Turn: You' on the viewer's turn", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    expect(statusText()).toBe("Bidding Turn: You");
    expect(t.markup("table.status.yourTurn", plain)).toBe("Turn: You");
  });

  it("names another player on their turn", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_2 }));
    expect(statusText()).toBe("Bidding Turn: HAL");
  });

  it("names a stand-in by its own name, with no tooltip on it", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        seats: [
          human(1, "Sam"),
          ai("Kim", { displayName: "Orac" }),
          human(3, "Lee"),
          ai(),
        ],
      }),
    );
    const status = screen.getByRole("group", { name: t("table.status.label") });
    expect(status.textContent).toBe("Bidding Turn: Orac");
    expect(status.querySelector("[title]")).toBeNull();
  });

  it("puts the named player in an element of their own, apart from the rest of the line", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_2 }));
    const status = screen.getByRole("group", { name: t("table.status.label") });
    const who = within(status).getByText("HAL");
    expect(who).not.toBe(status);
    expect(who.textContent).toBe("HAL");
    const line = who.parentElement;
    expect(line?.textContent).toBe("Turn: HAL");
    expect(line).not.toBe(status);

    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    const you = within(
      screen.getByRole("group", { name: t("table.status.label") }),
    ).getByText("You");
    expect(you.parentElement?.textContent).toBe("Turn: You");
  });

  it("says the round is over, with no turn line, while a round is held", async () => {
    const room = setup();
    await holdRound(room);
    const status = screen.getByRole("group", { name: t("table.status.label") });
    expect(status.textContent.trim()).toBe("Round 3 is over");
    expect(within(status).queryByText(/Turn:/)).toBeNull();
    expect(status.querySelectorAll("p")).toHaveLength(1);
  });
});

const factOf = (label: string) =>
  screen.getByText(label, { selector: "dt" }).nextElementSibling?.textContent;

describe("the side card's trumps fact", () => {
  it("names the chosen suit, then its symbol", async () => {
    const room = setup();
    await room.show(playingGame({ viewer: Seat.SEAT_1, trump: Trump.HEARTS }));
    const value = screen.getByText(t("table.facts.trumps"), {
      selector: "dt",
    }).nextElementSibling;
    expect(value?.textContent).toMatch(/^Hearts /);
    const symbol = value?.querySelector("[aria-hidden='true']");
    expect(symbol?.textContent).toBeTruthy();
    expect(value?.textContent).toBe(`Hearts ${symbol?.textContent ?? ""}`);
  });

  it("says 'No trumps' when no trumps was chosen", async () => {
    const room = setup();
    await room.show(playingGame({ viewer: Seat.SEAT_1, trump: Trump.NONE }));
    expect(factOf(t("table.facts.trumps"))).toBe("No trumps");
    expect(t("table.noTrumps")).toBe("No trumps");
  });
});

describe("the side card's trick box during holds", () => {
  const FIRST = {
    leader: Seat.SEAT_1,
    cards: cards("2S 3S 4S 5S"),
    winner: Seat.SEAT_4,
  };
  const SECOND = {
    leader: Seat.SEAT_4,
    cards: cards("QH 2H 3H 4H"),
    winner: Seat.SEAT_1,
  };

  it("shows the held trick's number, not the next trick's", async () => {
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_3,
        round: 1,
        dealer: Seat.SEAT_4,
        handSize: 4,
        bids: [1, 0, 1, 1],
        trump: Trump.HEARTS,
        tricks: [FIRST],
        tricksWon: [0, 0, 0, 1],
        leader: Seat.SEAT_4,
        plays: cards("2H 3H 4H"),
        hand: cards("7C 9D"),
      }),
    );
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        round: 1,
        dealer: Seat.SEAT_4,
        handSize: 4,
        bids: [1, 0, 1, 1],
        trump: Trump.HEARTS,
        tricks: [FIRST, SECOND],
        tricksWon: [1, 0, 0, 1],
        leader: Seat.SEAT_1,
        plays: [],
        hand: cards("7C 9D"),
      }),
    );
    expect(statusText()).toBe("Trick play Won by you");
    expect(trickBox()?.textContent).toBe(
      t("table.facts.trickValue", { n: 2, of: 4 }),
    );
    expect(trickBox()?.textContent).toBe("2 / 4");
  });

  it("shows the hand size over the hand size while a round is held", async () => {
    const room = setup();
    await holdRound(room);
    expect(statusText().trim()).toBe("Round 3 is over");
    expect(trickBox()?.textContent).toBe(
      t("table.facts.trickValue", { n: 2, of: 2 }),
    );
    expect(trickBox()?.textContent).toBe("2 / 2");
  });
});

describe("the side card's head", () => {
  it("shows the game's number as the kicker", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    const card = screen.getByRole("group", {
      name: t("table.status.label"),
    }).parentElement;
    if (!card) throw new Error("no side card");
    expect(
      within(card).getByText(t("table.facts.game", { id: "7" })),
    ).toBeTruthy();
  });

  it("shows the trick's number over the hand size while cards are played", async () => {
    const room = setup();
    await room.show(
      playingGame({ viewer: Seat.SEAT_1, handSize: 7, tricksDone: 2 }),
    );
    expect(trickBox()?.textContent).toBe(
      t("table.facts.trickValue", { n: 3, of: 7 }),
    );
  });

  it("shows no trick box while bidding or choosing the trump", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, handSize: 7 }));
    expect(screen.queryByText(trickLabel(), { selector: "dt" })).toBeNull();

    await room.show(trumpGame({ viewer: Seat.SEAT_1, handSize: 7 }));
    expect(screen.queryByText(trickLabel(), { selector: "dt" })).toBeNull();
  });
});
