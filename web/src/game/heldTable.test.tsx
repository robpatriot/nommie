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
  ai,
  biddingGame as bidding,
  card,
  cards,
  finishedGame as finishing,
  human,
  playingGame as playing,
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
const biddingGame = (options: Parameters<typeof bidding>[0] = {}) =>
  bidding({ seats: TABLE(), ...options });
const playingGame = (options: Parameters<typeof playing>[0] = {}) =>
  playing({ seats: TABLE(), ...options });
const finishedGame = (options: Parameters<typeof finishing>[0] = {}) =>
  finishing({ seats: TABLE(), ...options });

const PAUSE_MS = 2000;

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
    /** Sends a game on the open stream, as the next version. */
    async show(game: GameSnapshot) {
      await opened();
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    /** Moves the app's clock on. */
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

function seat(player: string) {
  const seats = screen.getByRole("list", { name: t("table.seats") });
  const found = within(seats)
    .getAllByRole("listitem")
    .find((item) => item.textContent.startsWith(player));
  if (!found) throw new Error(`no seat for ${player}`);
  return found;
}

const hand = () => screen.getByRole("list", { name: t("table.hand") });
const trick = () => screen.getByRole("list", { name: t("table.trick") });
const labelsIn = (list: HTMLElement) =>
  [...list.querySelectorAll("[aria-label]")]
    .map((each) => each.getAttribute("aria-label") ?? "")
    .sort();
/** The trick's cards by name, without who played each. */
const trickCards = () =>
  labelsIn(trick()).map((label) => label.replace(/, [^,]+$/, ""));
const sorted = (labels: string[]) => [...labels].sort();
const playButton = () => {
  const button = hand().previousElementSibling?.querySelector("button");
  if (!button) throw new Error("no play button");
  return button;
};
const status = () =>
  screen.getByRole("group", { name: t("table.status.label") }).textContent;
const plain = { who: (chunks: string) => chunks };
const trickPlay = t("table.status.phase", { phase: "playing" });
/** The value shown under a label in the side card's facts. */
const factOf = (label: string) =>
  screen.getByText(label, { selector: "dt" }).nextElementSibling?.textContent;

// Trick holds: round 1 of 4 cards each, two tricks complete.

const BIDS = [1, 0, 1, 1];
const HAND = "7C 9D";
const FIRST: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("2S 3S 4S 5S"),
  winner: Seat.SEAT_4,
};

/** The second trick, led by seat 4, won by `winner` with the queen. */
function second(winner: Seat): TrickSpec {
  const rest = ["2H", "3H", "4H"];
  const winnerSeat: number = winner;
  const names = [1, 2, 3, 4].map((s) =>
    s === winnerSeat ? "QH" : (rest.shift() ?? ""),
  );
  return { leader: Seat.SEAT_4, cards: cards(names.join(" ")), winner };
}

type PlayingOptions = Parameters<typeof playingGame>[0];

/** The page up to date, with the second trick of the round half played. */
function beforeTrick(winner: Seat): GameSnapshot {
  const trick2 = second(winner);
  const plays = [Seat.SEAT_4, Seat.SEAT_1, Seat.SEAT_2].map(
    (s) => trick2.cards[s - 1] as Card,
  );
  return playingGame({
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_3,
    round: 1,
    dealer: Seat.SEAT_4,
    handSize: 4,
    bids: BIDS,
    trump: Trump.HEARTS,
    tricks: [FIRST],
    tricksWon: [0, 0, 0, 1],
    leader: Seat.SEAT_4,
    plays,
    hand: cards(HAND),
  });
}

/** The snapshot that completes the second trick, won by `winner`. */
function afterTrick(winner: Seat, extra: PlayingOptions = {}): GameSnapshot {
  const won = [0, 0, 0, 1];
  won[winner - 1] = (won[winner - 1] ?? 0) + 1;
  return playingGame({
    viewer: Seat.SEAT_1,
    toAct: winner,
    round: 1,
    dealer: Seat.SEAT_4,
    handSize: 4,
    bids: BIDS,
    trump: Trump.HEARTS,
    tricks: [FIRST, second(winner)],
    tricksWon: won,
    leader: winner,
    plays: [],
    hand: cards(HAND),
    ...extra,
  });
}

/** The room, up to date and then holding a trick won by `winner`. */
async function holding(winner: Seat, extra: PlayingOptions = {}) {
  const room = setup();
  await room.show(beforeTrick(winner));
  await screen.findByRole("group", { name: t("table.status.label") });
  await room.show(afterTrick(winner, extra));
  return room;
}

describe("a trick hold", () => {
  it("marks the winning card, and no other, in the trick (T1)", async () => {
    await holding(Seat.SEAT_3);
    expect(trickCards()).toEqual(
      sorted([named("4H"), named("2H"), named("3H"), winning("QH")]),
    );
    expect(winning("QH")).toBe("Queen of hearts, winning card");
  });

  it("marks the winner's seat and no seat as the one to act (T2)", async () => {
    await holding(Seat.SEAT_3);
    const marked = ["Sam", "Bruno", "Kim", "Dario"].filter((player) =>
      seat(player).textContent.includes(t("table.wonTrick")),
    );
    expect(marked).toEqual(["Kim"]);
    const seats = screen.getByRole("list", { name: t("table.seats") });
    expect(seats.querySelectorAll("[aria-current]")).toHaveLength(0);
  });

  it("names the winner in the status line, or says 'You' for the viewer (T3)", async () => {
    await holding(Seat.SEAT_3);
    expect(status()).toBe(
      `${trickPlay} ${t.markup("table.status.wonTrick", { ...plain, name: "Kim" })}`,
    );
    expect(status()).toBe("Trick play Won by Kim");
  });

  it("says 'Won by you' when the viewer's seat won (T3)", async () => {
    await holding(Seat.SEAT_1);
    expect(status()).toBe("Trick play Won by you");
  });

  it("counts the held trick in each seat's tricks won (T4)", async () => {
    await holding(Seat.SEAT_3);
    expect(seat("Sam").textContent).toContain(t("table.won", { n: 0 }));
    expect(seat("Bruno").textContent).toContain(t("table.won", { n: 0 }));
    expect(seat("Kim").textContent).toContain(t("table.won", { n: 1 }));
    expect(seat("Dario").textContent).toContain(t("table.won", { n: 1 }));
  });

  describe("playing through (T5)", () => {
    it("makes the listed cards buttons and dims the others", async () => {
      await holding(Seat.SEAT_1, { playable: cards("9D") });
      expect(
        within(hand())
          .getAllByRole("button")
          .map((each) => each.getAttribute("aria-label")),
      ).toEqual([named("9D")]);
      const dimmed = [...hand().querySelectorAll("[data-dimmed]")];
      expect(dimmed).toHaveLength(1);
      expect(dimmed[0]?.getAttribute("aria-label")).toBe(named("7C"));
      expect(playButton().textContent).toBe(t("table.play.button"));
      expect(
        screen.queryByRole("img", { name: t("table.play.anyCardFull") }),
      ).toBeNull();
    });

    it("says any card may be played, and puts the focus on the first playable card", async () => {
      await holding(Seat.SEAT_1, { playable: cards(HAND) });
      expect(
        within(hand())
          .getAllByRole("button")
          .map((each) => each.getAttribute("aria-label")),
      ).toEqual(cards(HAND).map(name));
      expect(hand().querySelectorAll("[data-dimmed]")).toHaveLength(0);
      expect(
        screen.getByRole("img", { name: t("table.play.anyCardFull") }),
      ).toBeTruthy();
      expect(document.activeElement).toBe(
        within(hand()).getAllByRole("button")[0],
      );
    });

    it("leaves the prompts on the held trick", async () => {
      await holding(Seat.SEAT_1, { playable: cards(HAND) });
      expect(status()).toBe("Trick play Won by you");
      expect(seat("Sam").textContent).toContain(t("table.wonTrick"));
      const seats = screen.getByRole("list", { name: t("table.seats") });
      expect(seats.querySelectorAll("[aria-current]")).toHaveLength(0);
    });
  });

  describe("pausing (T6)", () => {
    /** Dario won; by the time the next snapshot comes the viewer is to act. */
    async function pausing() {
      const room = await holding(Seat.SEAT_4);
      await room.show(
        afterTrick(Seat.SEAT_4, {
          toAct: Seat.SEAT_1,
          plays: cards("KC"),
          playable: cards("7C"),
        }),
      );
      return room;
    }

    it("shows a disabled 'Pausing…' and no live or dimmed card", async () => {
      await pausing();
      expect(playButton().textContent).toBe(t("table.play.pausing"));
      expect(playButton().disabled).toBe(true);
      expect(within(hand()).queryAllByRole("button")).toHaveLength(0);
      expect(hand().querySelectorAll("[data-dimmed]")).toHaveLength(0);
    });

    it("still shows the held trick's status and winner", async () => {
      await pausing();
      expect(status()).toBe("Trick play Won by Dario");
      expect(seat("Dario").textContent).toContain(t("table.wonTrick"));
    });

    it("gives way to 'Play card' and live cards when the hold ends (T8)", async () => {
      const room = await pausing();
      await room.pass(PAUSE_MS);
      expect(playButton().textContent).toBe(t("table.play.button"));
      expect(
        within(hand())
          .getAllByRole("button")
          .map((each) => each.getAttribute("aria-label")),
      ).toEqual([named("7C")]);
      expect(screen.queryByText(t("table.play.pausing"))).toBeNull();
    });
  });

  it("says who is waited for when neither T5 nor T6 applies (T7)", async () => {
    await holding(Seat.SEAT_3);
    expect(playButton().textContent).toBe(
      t("table.play.waiting", { name: "Kim" }),
    );
    expect(playButton().disabled).toBe(true);
    expect(within(hand()).queryAllByRole("button")).toHaveLength(0);
    expect(hand().querySelectorAll("[data-dimmed]")).toHaveLength(0);
  });

  it("shows the facts of the round the held trick belongs to, though the latest is another (T9)", async () => {
    const room = await holding(Seat.SEAT_3);
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        round: 2,
        dealer: Seat.SEAT_1,
        handSize: 5,
      }),
    );
    expect(
      screen.getByRole("img", {
        name: t("table.bids", { bids: 3, tricks: 4 }),
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("img", { name: t("table.trumps", { suit: "hearts" }) }),
    ).toBeTruthy();
    expect(factOf(t("table.facts.round"))).toBe("1");
    expect(factOf(t("table.facts.dealer"))).toBe("Dario");
  });
});

// Round holds: round 3 of 2 cards each ends, in a game of earlier rounds.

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
const TRICK_A: TrickSpec = {
  leader: Seat.SEAT_3,
  cards: cards("3C AC 2C 4C"),
  winner: Seat.SEAT_2,
};
const ROUND_2_LAST: TrickSpec = {
  leader: Seat.SEAT_1,
  cards: cards("8S 9S 10S JS"),
  winner: Seat.SEAT_4,
};
/** The last trick of round 3, won by the viewer. */
const LAST: TrickSpec = {
  leader: Seat.SEAT_2,
  cards: cards("QD 5D 6D 7D"),
  winner: Seat.SEAT_1,
};
const TOTALS = [22, 13, 12, 30];

/** Round 3, one trick from its end, the viewer to play it. */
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
    lastTrick: ROUND_2_LAST,
    totals: [11, 12, 12, 20],
  });

const afterRound = (totals = TOTALS) =>
  biddingGame({
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_4,
    round: 4,
    dealer: Seat.SEAT_3,
    hand: cards("2C 3D 4S"),
    completed: [ROUND_1, ROUND_2, ROUND_3],
    lastTrick: LAST,
    totals,
  });

async function holdingRound(after: GameSnapshot = afterRound()) {
  const room = setup();
  await room.show(beforeRound());
  await screen.findByRole("group", { name: t("table.status.label") });
  await room.show(after);
  return room;
}

describe("a round hold", () => {
  it("marks the last trick's winning card and winner's seat (R1)", async () => {
    await holdingRound();
    expect(trickCards()).toEqual(
      sorted([winning("QD"), named("5D"), named("6D"), named("7D")]),
    );
    const marked = ["Sam", "Bruno", "Kim", "Dario"].filter((player) =>
      seat(player).textContent.includes(t("table.wonTrick")),
    );
    expect(marked).toEqual(["Sam"]);
  });

  it("shows each seat's bid, tricks, result and points for the round (R2)", async () => {
    await holdingRound();
    const expected = [
      ["Sam", 1, 1, true, 11],
      ["Bruno", 0, 1, false, 1],
      ["Kim", 1, 0, false, 0],
      ["Dario", 0, 0, true, 10],
    ] as const;
    for (const [player, bid, won, made, points] of expected) {
      const text = seat(player).textContent;
      expect(text).toContain(t("table.bid", { n: bid }));
      expect(text).toContain(t("table.won", { n: won }));
      expect(text).toContain(made ? t("table.madeBid") : t("table.missedBid"));
      expect(text).not.toContain(
        made ? t("table.missedBid") : t("table.madeBid"),
      );
      expect(text).toMatch(new RegExp(`\\+${String(points)}(?!\\d)`));
    }
  });

  it("says which round is over (R3)", async () => {
    await holdingRound();
    expect(status()).toContain("Round 3 is over");
    expect(status()).toContain(t("table.status.roundOver", { n: 3 }));
  });

  it("shows the round that ended in the pills and the facts, not the next (R4)", async () => {
    await holdingRound();
    expect(
      screen.getByRole("img", {
        name: t("table.bids", { bids: 2, tricks: 2 }),
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole("img", { name: t("table.trumps", { suit: "spades" }) }),
    ).toBeTruthy();
    expect(factOf(t("table.facts.round"))).toBe("3");
    expect(factOf(t("table.facts.dealer"))).toBe("Bruno");
  });

  it("empties the hand, keeping its place, and shows no strip button (R5)", async () => {
    await holdingRound();
    expect(within(hand()).queryAllByRole("listitem")).toHaveLength(0);
    expect(
      hand().previousElementSibling?.querySelector("button") ?? null,
    ).toBeNull();
  });

  it("hides the bid panel, and shows it with the new hand when the hold ends (R6)", async () => {
    const room = await holdingRound();
    expect(
      screen.queryByRole("region", { name: t("table.panel.bidding.title") }),
    ).toBeNull();

    await room.pass(PAUSE_MS);
    expect(
      screen.getByRole("region", { name: t("table.panel.bidding.title") }),
    ).toBeTruthy();
    expect(labelsIn(hand())).toEqual(sorted(cards("2C 3D 4S").map(name)));
  });

  it("shows the totals of the snapshot that started the hold (R7)", async () => {
    const room = await holdingRound();
    await room.show(afterRound([1, 2, 3, 4]));
    const rows = within(
      screen.getByRole("table", { name: t("table.scores") }),
    ).getAllByRole("row");
    expect(rows.map((row) => row.querySelector("td")?.textContent)).toEqual([
      "22",
      "13",
      "12",
      "30",
    ]);
    expect(rows.map((row) => row.textContent.slice(0, 3))).toEqual([
      "Sam",
      "Bru",
      "Kim",
      "Dar",
    ]);
  });

  describe("after the game's last round (R8)", () => {
    const finished = () =>
      finishedGame({
        viewer: Seat.SEAT_1,
        completed: [ROUND_1, ROUND_2, ROUND_3],
        lastTrick: LAST,
        totals: TOTALS,
        winners: [Seat.SEAT_4],
      });

    it("shows the round as R1 to R7 over the finished snapshot", async () => {
      await holdingRound(finished());
      expect(status()).toContain(t("table.status.roundOver", { n: 3 }));
      expect(trickCards()).toEqual(
        sorted([winning("QD"), named("5D"), named("6D"), named("7D")]),
      );
      expect(seat("Sam").textContent).toContain(t("table.wonTrick"));
      expect(seat("Dario").textContent).toContain(t("table.madeBid"));
      expect(within(hand()).queryAllByRole("listitem")).toHaveLength(0);
      const rows = within(
        screen.getByRole("table", { name: t("table.scores") }),
      ).getAllByRole("row");
      expect(rows.map((row) => row.querySelector("td")?.textContent)).toEqual([
        "22",
        "13",
        "12",
        "30",
      ]);
    });

    it("shows the finished game's room when the hold ends", async () => {
      const room = await holdingRound(finished());
      await room.pass(PAUSE_MS);
      expect(screen.getByText(t("gameOver.kicker"))).toBeTruthy();
      expect(
        screen.getByRole("button", { name: t("room.leave.button") }),
      ).toBeTruthy();
      expect(screen.queryByRole("list", { name: t("table.trick") })).toBeNull();
    });
  });
});
