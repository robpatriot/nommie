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

/** The players whose seats are marked as the trick's winner. */
const winnersMarked = () =>
  ["Sam", "Bruno", "Kim", "Dario"].filter((player) =>
    seat(player).textContent.includes(t("table.wonTrick")),
  );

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
  it("marks the winning card and its seat, counts the trick, and says who won and who is waited for", async () => {
    await holding(Seat.SEAT_3);
    expect(trickCards()).toEqual(
      sorted([named("4H"), named("2H"), named("3H"), winning("QH")]),
    );
    expect(winnersMarked()).toEqual(["Kim"]);
    expect(
      screen
        .getByRole("list", { name: t("table.seats") })
        .querySelectorAll("[aria-current]"),
    ).toHaveLength(0);
    expect(seat("Sam").textContent).toContain(t("table.won", { n: 0 }));
    expect(seat("Kim").textContent).toContain(t("table.won", { n: 1 }));
    expect(status()).toContain(
      t.markup("table.status.wonTrick", { who: (name) => name, name: "Kim" }),
    );
    expect(playButton().textContent).toBe(
      t("table.play.waiting", { name: "Kim" }),
    );
    expect(playButton().disabled).toBe(true);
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
    expect(factOf(t("table.facts.trick"))).toBe(
      t("table.facts.trickValue", { n: 2, of: 4 }),
    );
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
  it("shows the round that ended, with each seat's result, and not the next", async () => {
    const room = await holdingRound();
    expect(trickCards()).toEqual(
      sorted([winning("QD"), named("5D"), named("6D"), named("7D")]),
    );
    expect(winnersMarked()).toEqual(["Sam"]);
    expect(status()).toContain(t("table.status.roundOver", { n: 3 }));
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
      expect(text).toMatch(new RegExp(`\\+${String(points)}(?!\\d)`));
    }
    expect(factOf(t("table.facts.round"))).toBe("3");
    expect(factOf(t("table.facts.dealer"))).toBe("Bruno");
    expect(
      screen.getByRole("img", { name: t("table.trumps", { suit: "spades" }) }),
    ).toBeTruthy();

    // The next round's hand and bids wait for the hold to end.
    const bidPanel = () =>
      screen.queryByRole("region", { name: t("table.panel.bidding.title") });
    expect(within(hand()).queryAllByRole("listitem")).toHaveLength(0);
    expect(bidPanel()).toBeNull();
    await room.pass(PAUSE_MS);
    expect(bidPanel()).toBeTruthy();
    expect(labelsIn(hand())).toEqual(sorted(cards("2C 3D 4S").map(name)));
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
