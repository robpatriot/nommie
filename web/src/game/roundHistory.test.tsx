// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  Seat,
  Trump,
  type GameSnapshot,
  type RoundResult,
} from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import {
  ai,
  biddingGame as baseBidding,
  cards,
  human,
  playingGame as basePlaying,
  roundResult,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

// The table of every game here: the AI seats are named Bruno and Dario.
const TABLE = () => [
  human(1, "Sam"),
  ai(undefined, { displayName: "Bruno" }),
  human(3, "Kim"),
  ai(undefined, { displayName: "Dario" }),
];
const biddingGame = (options: Parameters<typeof baseBidding>[0] = {}) =>
  baseBidding({ seats: TABLE(), ...options });
const playingGame = (options: Parameters<typeof basePlaying>[0] = {}) =>
  basePlaying({ seats: TABLE(), ...options });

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

const ROUND_1 = roundResult({
  dealer: Seat.SEAT_4,
  bids: [1, 0, 1, 0],
  trump: Trump.HEARTS,
  tricks: [1, 1, 1, 0],
  scores: [11, 1, 11, 10],
  handSize: 3,
  trumpChooser: Seat.SEAT_1,
  made: [true, false, true, true],
});
const ROUND_2 = roundResult({
  dealer: Seat.SEAT_1,
  bids: [1, 1, 0, 0],
  trump: Trump.NONE,
  tricks: [0, 1, 1, 0],
  scores: [0, 11, 1, 10],
  handSize: 2,
  trumpChooser: Seat.SEAT_3,
  made: [false, true, false, true],
});
const ROUND_3 = roundResult({
  dealer: Seat.SEAT_2,
  bids: [1, 0, 1, 0],
  trump: Trump.SPADES,
  tricks: [1, 1, 0, 0],
  scores: [11, 1, 0, 10],
  handSize: 2,
  trumpChooser: Seat.SEAT_4,
  made: [true, false, false, true],
});
const ROUND_4 = roundResult({
  dealer: Seat.SEAT_3,
  bids: [2, 0, 0, 1],
  trump: Trump.CLUBS,
  tricks: [2, 0, 0, 1],
  scores: [12, 10, 10, 11],
  handSize: 3,
  trumpChooser: Seat.SEAT_1,
  made: [true, true, true, true],
});
const ALL = [ROUND_1, ROUND_2, ROUND_3];

/** A round being played in a game with `completed` rounds behind it. */
function playingWith(
  completed: readonly RoundResult[],
  viewer: Seat = Seat.SEAT_1,
) {
  return playingGame({
    viewer,
    toAct: Seat.SEAT_2,
    hand: cards("7C 9D"),
    completed,
  });
}

const open = () =>
  fireEvent.click(
    screen.getByRole("button", { name: t("table.history.button") }),
  );
const dialog = () =>
  screen.getByRole("dialog", { name: t("table.history.title") });
const noDialog = () => screen.queryByRole("dialog");
const historyButton = () =>
  screen.getByRole("button", { name: t("table.history.button") });
const trumpWords = (trump: string, name: string) =>
  t("table.history.trump", { trump, name });

/** The round rows of the open sheet, oldest first. */
const roundRows = () =>
  within(dialog())
    .getAllByRole("row")
    .filter((row) => within(row).queryAllByRole("cell").length > 0);

/** The sum of a seat's points over the rounds up to and including `upto`. */
function runningTotal(rounds: typeof ALL, seatIndex: number, upto: number) {
  return rounds
    .slice(0, upto + 1)
    .reduce((sum, round) => sum + (round.scores[seatIndex] ?? 0), 0);
}

describe("the round history", () => {
  it("opens a dialog titled Score sheet from the History button, and moves the focus into it (G1)", async () => {
    const room = setup();
    await room.show(playingWith(ALL));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(noDialog()).toBeNull();

    open();
    expect(dialog()).toBeTruthy();
    expect(dialog().contains(document.activeElement)).toBe(true);
  });

  it("lists each completed round, oldest first, with its facts (G2)", async () => {
    const room = setup();
    await room.show(playingWith(ALL));
    await screen.findByRole("group", { name: t("table.status.label") });
    open();

    const rows = roundRows();
    expect(rows).toHaveLength(3);
    const facts = [
      [
        t("table.round", { n: 1 }),
        t("table.history.cards", { n: 3 }),
        t("table.dealerIs", { name: "Dario" }),
        trumpWords("hearts", "Sam"),
      ],
      [
        t("table.round", { n: 2 }),
        t("table.history.cards", { n: 2 }),
        t("table.dealerIs", { name: "Sam" }),
        trumpWords("none", "Kim"),
      ],
      [
        t("table.round", { n: 3 }),
        t("table.history.cards", { n: 2 }),
        t("table.dealerIs", { name: "Bruno" }),
        trumpWords("spades", "Dario"),
      ],
    ];
    rows.forEach((row, i) => {
      for (const fact of facts[i] ?? []) {
        expect(row.textContent).toContain(fact);
      }
    });
    expect(trumpWords("none", "Kim")).toBe("No trumps by Kim");
    expect(trumpWords("hearts", "Sam")).toBe("Hearts by Sam");
  });

  it("gives each seat's cell its bid, tricks, result, points and running total, in order (G2)", async () => {
    const room = setup();
    await room.show(playingWith(ALL));
    await screen.findByRole("group", { name: t("table.status.label") });
    open();

    roundRows().forEach((row, r) => {
      const round = ALL[r];
      if (!round) throw new Error("no round");
      const cells = within(row).getAllByRole("cell");
      expect(cells).toHaveLength(4);
      // The viewer is seat 1, so the columns are seats 1 to 4.
      cells.forEach((cell, i) => {
        const words = [
          `Bid ${String(round.bids[i])}`,
          `Won ${String(round.tricks[i])}`,
          round.made[i] ? "Made bid" : "Missed bid",
          `\\+${String(round.scores[i])}(?!\\d)`,
          `Total ${String(runningTotal(ALL, i, r))}(?!\\d)`,
        ];
        const order = new RegExp(`^${words.join(".*")}`);
        expect(within(row).getAllByRole("cell", { name: order })).toContain(
          cell,
        );
      });
    });
  });

  it("marks the trump chooser's column with a star named Chose trumps (G2)", async () => {
    const room = setup();
    await room.show(playingWith(ALL));
    await screen.findByRole("group", { name: t("table.status.label") });
    open();

    const chosen = roundRows().map((row) =>
      within(row)
        .getAllByRole("cell")
        .map(
          (cell) =>
            within(cell).queryAllByRole("img", {
              name: t("table.history.chose"),
            }).length,
        ),
    );
    expect(chosen).toEqual([
      [1, 0, 0, 0],
      [0, 0, 1, 0],
      [0, 0, 0, 1],
    ]);
  });

  it("puts the seats in order of play from the viewer's seat, named as elsewhere (G3)", async () => {
    const room = setup();
    await room.show(playingWith([ROUND_4], Seat.SEAT_3));
    await screen.findByRole("group", { name: t("table.status.label") });
    open();

    const heads = within(dialog())
      .getAllByRole("columnheader")
      .map((head) => head.textContent);
    const seats = heads.filter((text) =>
      ["Kim", "Dario", "Sam", "Bruno"].some((who) => text.startsWith(who)),
    );
    expect(seats.map((text) => text.slice(0, 3))).toEqual([
      "Kim",
      "Dar",
      "Sam",
      "Bru",
    ]);
    // The cells follow the same order: the viewer, seat 3, first.
    const first = within(roundRows()[0] as HTMLElement).getAllByRole("cell");
    [2, 3, 0, 1].forEach((seatIndex, column) => {
      const bid = String(ROUND_4.bids[seatIndex]);
      expect(first[column]?.textContent).toMatch(
        new RegExp(`^Bid ${bid}(?!\\d)`),
      );
    });
  });

  it("says so when no round has completed (G4)", async () => {
    const room = setup();
    await room.show(playingWith([]));
    await screen.findByRole("group", { name: t("table.status.label") });
    open();
    expect(within(dialog()).getByText(t("table.history.none"))).toBeTruthy();
    expect(within(dialog()).queryAllByRole("row")).toHaveLength(0);
  });

  describe("closing (G5)", () => {
    async function opened() {
      const room = setup();
      await room.show(playingWith(ALL));
      await screen.findByRole("group", { name: t("table.status.label") });
      open();
      return room;
    }

    it("closes on its close button, and the focus returns to History", async () => {
      await opened();
      fireEvent.click(
        within(dialog()).getByRole("button", {
          name: t("table.history.close"),
        }),
      );
      expect(noDialog()).toBeNull();
      expect(document.activeElement).toBe(historyButton());
    });

    it("closes on Escape, and the focus returns to History", async () => {
      await opened();
      fireEvent.keyDown(dialog(), { key: "Escape" });
      expect(noDialog()).toBeNull();
      expect(document.activeElement).toBe(historyButton());
    });

    it("closes on a press on the backdrop, and the focus returns to History", async () => {
      await opened();
      fireEvent.click(dialog());
      expect(noDialog()).toBeNull();
      expect(document.activeElement).toBe(historyButton());
    });

    it("stays open on a press inside the sheet", async () => {
      await opened();
      fireEvent.click(within(dialog()).getByRole("table"));
      expect(dialog()).toBeTruthy();
    });
  });

  describe("which snapshot it reads (G6)", () => {
    const LAST: TrickSpec = {
      leader: Seat.SEAT_2,
      cards: cards("QD 5D 6D 7D"),
      winner: Seat.SEAT_1,
    };
    const TRICK_A: TrickSpec = {
      leader: Seat.SEAT_3,
      cards: cards("3C AC 2C 4C"),
      winner: Seat.SEAT_2,
    };
    /** Round 3, one trick from its end. */
    const beforeRound = () =>
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        round: 3,
        dealer: Seat.SEAT_2,
        handSize: 2,
        bids: [1, 0, 1, 0],
        trump: Trump.SPADES,
        tricks: [TRICK_A],
        tricksWon: [0, 1, 0, 0],
        leader: Seat.SEAT_2,
        plays: cards("5D 6D 7D"),
        hand: cards("QD"),
        playable: cards("QD"),
        completed: [ROUND_1, ROUND_2],
        lastTrick: TRICK_A,
      });
    const bidding = (completed: typeof ALL) =>
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_4,
        round: completed.length + 1,
        dealer: Seat.SEAT_3,
        hand: cards("2C 3D 4S"),
        completed,
        lastTrick: LAST,
      });

    it("lists the completed rounds of the latest when up to date", async () => {
      const room = setup();
      await room.show(playingWith([ROUND_1, ROUND_2]));
      await screen.findByRole("group", { name: t("table.status.label") });
      open();
      expect(roundRows()).toHaveLength(2);
    });

    it("includes the round that just ended during a round hold, and takes nothing from a snapshot that arrives meanwhile until the hold ends", async () => {
      const room = setup();
      await room.show(beforeRound());
      await screen.findByRole("group", { name: t("table.status.label") });
      await room.show(bidding(ALL));
      open();
      expect(roundRows()).toHaveLength(3);

      // Later still, with a fourth round complete; it is not shown yet.
      await room.show(bidding([...ALL, ROUND_4]));
      expect(roundRows()).toHaveLength(3);

      await room.pass(2000);
      expect(roundRows()).toHaveLength(4);
    });
  });
});
