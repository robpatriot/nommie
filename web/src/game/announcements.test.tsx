// @vitest-environment jsdom
import { act, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createTranslator } from "use-intl";
import {
  Seat,
  Trump,
  type Card,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type { Settings } from "../gen/nommie/v1/user_pb";
import { MESSAGES } from "../i18n/messages";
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
  ai,
  biddingGame,
  card,
  cards,
  finishedGame,
  human,
  playingGame,
  pregameGame,
  roundResult,
  trumpGame,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

// The viewer, when seated, is Sam at seat 1.
const TABLE = () => [
  human(1, "Sam"),
  ai(undefined, { displayName: "Bruno" }),
  human(3, "Kim"),
  ai(undefined, { displayName: "Dario" }),
];
const NAMES = ["Sam", "Bruno", "Kim", "Dario"] as const;
const nameAt = (seat: Seat): string => NAMES[seat - 1] ?? "";

// What the announcer says, sentence by sentence.
const cardName = (of: string) => {
  const each: Card = card(of);
  return t("cards.name", {
    rank: rankKey(each.rank),
    suit: handSuit(each.suit),
  });
};
const bid = (seat: Seat, n: number) =>
  t("table.announce.bid", { name: nameAt(seat), n });
const played = (seat: Seat, of: string) =>
  t("table.announce.played", { name: nameAt(seat), card: cardName(of) });
const won = (seat: Seat) => t("table.announce.won", { name: nameAt(seat) });
const youWon = () => t("table.announce.youWon");
const roundOver = (n: number) => t("table.announce.roundOver", { n });
const gameOver = () => t("table.announce.gameOver");
const yourTurn = () => t("table.announce.yourTurn");
const waiting = (seat: Seat) =>
  t("table.announce.waiting", { name: nameAt(seat) });
const trumpsHearts = () => t("table.announce.trumps", { suit: "hearts" });
const noTrumps = () => t("table.announce.noTrumps");
const msg = (...sentences: string[]) => sentences.join(" ");

/** The hidden live regions outside the page's main content. */
function announcers(): Element[] {
  return [
    ...document.querySelectorAll('[aria-live="polite"][aria-atomic="true"]'),
  ].filter((each) => !each.closest("main"));
}

let observer: MutationObserver | null = null;
afterEach(() => {
  observer?.disconnect();
  observer = null;
});

/**
 * Records each message as it is put in the announcer: what an atomic live
 * region reads is its whole text after a change within it.
 */
function listen(): string[] {
  const heard: string[] = [];
  observer = new MutationObserver((records) => {
    const [region] = announcers();
    if (!region) return;
    const changed = records.some(
      (record) =>
        region.contains(record.target) ||
        [...record.addedNodes].some(
          (node) => node.contains(region) || region.contains(node),
        ),
    );
    const text = region.textContent.replace(/\s+/g, " ").trim();
    if (changed && text !== "") heard.push(text);
  });
  observer.observe(document.body, {
    subtree: true,
    childList: true,
    characterData: true,
  });
  return heard;
}

function setup(
  settings: Settings = someSettings(),
  languages: readonly string[] = ["en-GB"],
) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler },
  });
  const heard = listen();
  const app = renderApp({ server, path: "/games/7", languages });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  const pass = async (ms: number) => {
    await act(async () => {
      await app.clock.advance(ms);
    });
  };
  const show = async (game: GameSnapshot) => {
    await opened();
    version++;
    game.version = version;
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game } });
      await settle();
    });
  };
  /** What has been said since the last call. */
  const said = () => heard.splice(0);
  return {
    ...app,
    show,
    pass,
    said,
    /** Opens on `game`, lets all it starts run out, and forgets what was said. */
    async open(game: GameSnapshot) {
      await show(game);
      await pass(10_000);
      said();
    },
  };
}

type Bidding = NonNullable<Parameters<typeof biddingGame>[0]>;
type Playing = NonNullable<Parameters<typeof playingGame>[0]>;
type Trumping = NonNullable<Parameters<typeof trumpGame>[0]>;

const HAND = "2H 3H 4H";

const bidding = (options: Bidding) =>
  biddingGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    handSize: 5,
    hand: cards("2H 3H 4H 5H 6H"),
    dealer: Seat.SEAT_1,
    ...options,
  });
const trumping = (options: Trumping) =>
  trumpGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    handSize: 5,
    hand: cards("2H 3H 4H 5H 6H"),
    ...options,
  });
const playing = (options: Playing) =>
  playingGame({
    seats: TABLE(),
    viewer: Seat.SEAT_1,
    handSize: 5,
    hand: cards(HAND),
    ...options,
  });

function results(count: number) {
  return Array.from({ length: count }, () =>
    roundResult({
      dealer: Seat.SEAT_4,
      bids: [1, 1, 1, 0],
      tricks: [1, 1, 1, 0],
      scores: [11, 11, 11, 10],
      handSize: 3,
      trumpChooser: Seat.SEAT_1,
      made: [true, true, true, true],
    }),
  );
}

/** A trick led by seat 1; the cards are by seat. */
const trickWonBy = (winner: Seat, of = "2S 3S 4S 5S"): TrickSpec => ({
  leader: Seat.SEAT_1,
  cards: cards(of),
  winner,
});

/** The first trick of a round with its first three cards down. */
const threeDown = () =>
  playing({
    leader: Seat.SEAT_1,
    plays: cards("2S 3S 4S"),
    toAct: Seat.SEAT_4,
  });
/** The fourth card down, the trick won by `winner`, who is to lead. */
const completed = (winner: Seat, extra: Playing = {}) =>
  playing({
    tricks: [trickWonBy(winner)],
    leader: winner,
    toAct: winner,
    ...extra,
  });

const NO_PAUSES = () => someSettings({ pauseMs: 0 });

describe("the announcer's words for each move (criteria 1 to 3)", () => {
  it("says another seat's bid (1)", async () => {
    const room = setup();
    await room.open(bidding({ toAct: Seat.SEAT_3, bids: [[Seat.SEAT_2, 1]] }));
    await room.show(
      bidding({
        toAct: Seat.SEAT_4,
        bids: [
          [Seat.SEAT_2, 1],
          [Seat.SEAT_3, 2],
        ],
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_3, 2), waiting(Seat.SEAT_4)),
    ]);
  });

  it("says a bid of nought (1)", async () => {
    const room = setup();
    await room.open(bidding({ toAct: Seat.SEAT_2 }));
    await room.show(bidding({ toAct: Seat.SEAT_3, bids: [[Seat.SEAT_2, 0]] }));
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_2, 0), waiting(Seat.SEAT_3)),
    ]);
  });

  it.each([
    [Trump.HEARTS, trumpsHearts()],
    [Trump.SPADES, t("table.announce.trumps", { suit: "spades" })],
    [Trump.CLUBS, t("table.announce.trumps", { suit: "clubs" })],
    [Trump.DIAMONDS, t("table.announce.trumps", { suit: "diamonds" })],
    [Trump.NONE, noTrumps()],
  ])("says the trumps another seat chose: %s (2)", async (trump, words) => {
    const room = setup();
    await room.open(trumping({ toAct: Seat.SEAT_3 }));
    await room.show(playing({ trump, toAct: Seat.SEAT_2 }));
    await room.pass(400);
    expect(room.said()).toEqual([msg(words, waiting(Seat.SEAT_2))]);
  });

  it("says another seat's card (3)", async () => {
    const room = setup();
    await room.open(
      playing({ leader: Seat.SEAT_2, toAct: Seat.SEAT_2, plays: [] }),
    );
    await room.show(
      playing({
        leader: Seat.SEAT_2,
        toAct: Seat.SEAT_3,
        plays: cards("7H"),
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_2, "7H"), waiting(Seat.SEAT_3)),
    ]);
  });

  it("says nothing again for a snapshot that changes nothing at the table (14)", async () => {
    const room = setup();
    await room.open(threeDown());
    await room.show(threeDown());
    await room.pass(5000);
    expect(room.said()).toEqual([]);
  });
});

describe("a completed trick (criterion 4)", () => {
  it("says the last card and the winner, with no turn during the hold, then the turn by itself", async () => {
    const room = setup();
    await room.open(threeDown());
    await room.show(completed(Seat.SEAT_3));
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5S"), won(Seat.SEAT_3)),
    ]);
    await room.pass(1599);
    expect(room.said()).toEqual([]);
    await room.pass(1);
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_3)]);
  });

  it("says the same without a hold, with the turn", async () => {
    const room = setup(someSettings({ pauseBetweenTricks: false }));
    await room.open(threeDown());
    await room.show(completed(Seat.SEAT_3));
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5S"), won(Seat.SEAT_3), waiting(Seat.SEAT_3)),
    ]);
  });

  it("says You won the trick, and Your turn during the hold, once only (7, 8)", async () => {
    const room = setup();
    await room.open(threeDown());
    await room.show(completed(Seat.SEAT_1, { playable: cards(HAND) }));
    await room.pass(0);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5S"), youWon(), yourTurn()),
    ]);
    await room.pass(10_000);
    expect(room.said()).toEqual([]);
  });

  it("speaks every card of a trick that arrive with its end (4)", async () => {
    const room = setup(NO_PAUSES());
    await room.open(
      playing({
        leader: Seat.SEAT_1,
        plays: cards("2S"),
        toAct: Seat.SEAT_2,
      }),
    );
    await room.show(completed(Seat.SEAT_4));
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(
        played(Seat.SEAT_2, "3S"),
        played(Seat.SEAT_3, "4S"),
        played(Seat.SEAT_4, "5S"),
        won(Seat.SEAT_4),
        waiting(Seat.SEAT_4),
      ),
    ]);
  });

  it("goes on to the next trick's cards when nothing is held", async () => {
    const room = setup(NO_PAUSES());
    await room.open(threeDown());
    await room.show(
      completed(Seat.SEAT_3, { plays: cards("7C"), toAct: Seat.SEAT_4 }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(
        played(Seat.SEAT_4, "5S"),
        won(Seat.SEAT_3),
        played(Seat.SEAT_3, "7C"),
        waiting(Seat.SEAT_4),
      ),
    ]);
  });
});

/** Round 3, the last of its three tricks with three cards down. */
const roundEnding = (round = 3) =>
  playing({
    round,
    handSize: 3,
    hand: [],
    completed: results(round - 1),
    tricks: [trickWonBy(Seat.SEAT_1), trickWonBy(Seat.SEAT_1, "2D 3D 4D 5D")],
    leader: Seat.SEAT_1,
    plays: cards("2C 3C 4C"),
    toAct: Seat.SEAT_4,
  });
const LAST = trickWonBy(Seat.SEAT_3, "2C 3C 4C 5C");
/** Round 4, dealt by seat 1, with Bruno's and Kim's bids made. */
const nextRound = () =>
  bidding({
    round: 4,
    completed: results(3),
    lastTrick: LAST,
    toAct: Seat.SEAT_4,
    bids: [
      [Seat.SEAT_2, 1],
      [Seat.SEAT_3, 2],
    ],
  });

describe("the end of a round (criteria 5 and 12)", () => {
  it("says the last trick and that the round is over while held, and the next round's bids after", async () => {
    const room = setup();
    await room.open(roundEnding());
    await room.show(nextRound());
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5C"), won(Seat.SEAT_3), roundOver(3)),
    ]);
    await room.pass(1599);
    expect(room.said()).toEqual([]);
    await room.pass(1);
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_2, 1), bid(Seat.SEAT_3, 2), waiting(Seat.SEAT_4)),
    ]);
  });

  it.each([
    ["no pause at a round's end", someSettings({ pauseAtRoundEnd: false })],
    ["pauses of no length", NO_PAUSES()],
  ])(
    "says only that it is over, and the next bids, with %s",
    async (_, settings) => {
      const room = setup(settings);
      await room.open(roundEnding());
      await room.show(nextRound());
      await room.pass(400);
      expect(room.said()).toEqual([
        msg(
          roundOver(3),
          bid(Seat.SEAT_2, 1),
          bid(Seat.SEAT_3, 2),
          waiting(Seat.SEAT_4),
        ),
      ]);
    },
  );
});

describe("the end of the game (criterion 6)", () => {
  const over = () =>
    finishedGame({
      seats: TABLE(),
      viewer: Seat.SEAT_1,
      completed: results(26),
      lastTrick: LAST,
    });

  it("says so once a held last round's hold ends", async () => {
    const room = setup();
    await room.open(roundEnding(26));
    await room.show(over());
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5C"), won(Seat.SEAT_3), roundOver(26)),
    ]);
    await room.pass(1600);
    await room.pass(400);
    expect(room.said()).toEqual([gameOver()]);
    await room.pass(10_000);
    expect(room.said()).toEqual([]);
  });

  it("says only that the game is over without a hold", async () => {
    const room = setup(someSettings({ pauseAtRoundEnd: false }));
    await room.open(roundEnding(26));
    await room.show(over());
    await room.pass(400);
    expect(room.said()).toEqual([gameOver()]);
  });

  it("says nothing on opening a finished game", async () => {
    const room = setup();
    await room.show(over());
    await room.pass(10_000);
    expect(room.said()).toEqual([]);
  });
});

describe("the viewer's own moves and someone watching (criterion 7)", () => {
  it("does not say the viewer's bid; the change of turn is a message by itself (8)", async () => {
    const room = setup();
    await room.open(bidding({ toAct: Seat.SEAT_1, dealer: Seat.SEAT_4 }));
    await room.show(
      bidding({
        dealer: Seat.SEAT_4,
        toAct: Seat.SEAT_2,
        bids: [[Seat.SEAT_1, 1]],
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_2)]);
  });

  it("does not say the viewer's card", async () => {
    const room = setup();
    await room.open(
      playing({
        leader: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        playable: cards(HAND),
      }),
    );
    await room.show(
      playing({
        leader: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        plays: cards("2H"),
        hand: cards("3H 4H"),
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_2)]);
  });

  it("does not say the trumps the table showed the viewer choosing", async () => {
    const room = setup();
    await room.open(trumping({ toAct: Seat.SEAT_1 }));
    await room.show(playing({ toAct: Seat.SEAT_2 }));
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_2)]);
  });

  it("says the trumps of a choice the page never saw, even the viewer's", async () => {
    const room = setup();
    await room.open(
      bidding({
        dealer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        bids: [
          [Seat.SEAT_2, 1],
          [Seat.SEAT_3, 1],
          [Seat.SEAT_4, 1],
        ],
      }),
    );
    await room.show(playing({ bids: [2, 1, 1, 1], toAct: Seat.SEAT_2 }));
    await room.pass(400);
    expect(room.said()).toEqual([msg(trumpsHearts(), waiting(Seat.SEAT_2))]);
  });

  it("says every seat's moves to someone watching, seat 1's and its winning included", async () => {
    const room = setup(someSettings({ pauseBetweenTricks: false }));
    const watching = { viewer: undefined, hand: [] } as const;
    await room.open(
      playing({ ...watching, leader: Seat.SEAT_1, toAct: Seat.SEAT_1 }),
    );
    await room.show(
      playing({
        ...watching,
        leader: Seat.SEAT_1,
        plays: cards("2S 3S 4S"),
        toAct: Seat.SEAT_4,
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(
        played(Seat.SEAT_1, "2S"),
        played(Seat.SEAT_2, "3S"),
        played(Seat.SEAT_3, "4S"),
        waiting(Seat.SEAT_4),
      ),
    ]);
    await room.show(completed(Seat.SEAT_1, watching));
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5S"), won(Seat.SEAT_1), waiting(Seat.SEAT_1)),
    ]);
  });

  it("says seat 1's bid to someone watching", async () => {
    const room = setup();
    const watching = { viewer: undefined, hand: [] } as const;
    await room.open(
      bidding({ ...watching, dealer: Seat.SEAT_4, toAct: Seat.SEAT_1 }),
    );
    await room.show(
      bidding({
        ...watching,
        dealer: Seat.SEAT_4,
        toAct: Seat.SEAT_2,
        bids: [[Seat.SEAT_1, 2]],
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_1, 2), waiting(Seat.SEAT_2)),
    ]);
  });
});

describe("gathering moves into messages (criterion 9)", () => {
  it("speaks once 400 ms pass with no further change, in the order made", async () => {
    const room = setup();
    await room.open(bidding({ toAct: Seat.SEAT_2 }));
    await room.show(bidding({ toAct: Seat.SEAT_3, bids: [[Seat.SEAT_2, 1]] }));
    await room.pass(300);
    await room.show(
      bidding({
        toAct: Seat.SEAT_4,
        bids: [
          [Seat.SEAT_2, 1],
          [Seat.SEAT_3, 2],
        ],
      }),
    );
    await room.pass(399);
    expect(room.said()).toEqual([]);
    await room.pass(1);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_2, 1), bid(Seat.SEAT_3, 2), waiting(Seat.SEAT_4)),
    ]);
    await room.pass(5000);
    expect(room.said()).toEqual([]);
  });

  it("waits no more than two seconds after the first change", async () => {
    const room = setup(NO_PAUSES());
    const watching = { viewer: undefined, hand: [] } as const;
    const first = (plays: string, toAct: Seat) =>
      playing({
        ...watching,
        leader: Seat.SEAT_1,
        plays: cards(plays),
        toAct,
      });
    const second = (plays: string, toAct: Seat) =>
      completed(Seat.SEAT_3, { ...watching, plays: cards(plays), toAct });
    await room.open(first("", Seat.SEAT_1));

    const moves = [
      first("2S", Seat.SEAT_2),
      first("2S 3S", Seat.SEAT_3),
      first("2S 3S 4S", Seat.SEAT_4),
      second("", Seat.SEAT_3),
      second("7C", Seat.SEAT_4),
      second("7C 8C", Seat.SEAT_1),
      second("7C 8C 9C", Seat.SEAT_2),
    ];
    for (const [i, move] of moves.entries()) {
      if (i > 0) await room.pass(300);
      await room.show(move);
    }
    // 1800 ms after the first.
    await room.pass(199);
    expect(room.said()).toEqual([]);
    await room.pass(1);
    expect(room.said()).toEqual([
      msg(
        played(Seat.SEAT_1, "2S"),
        played(Seat.SEAT_2, "3S"),
        played(Seat.SEAT_3, "4S"),
        played(Seat.SEAT_4, "5S"),
        won(Seat.SEAT_3),
        played(Seat.SEAT_3, "7C"),
        played(Seat.SEAT_4, "8C"),
        played(Seat.SEAT_1, "9C"),
        waiting(Seat.SEAT_2),
      ),
    ]);
  });

  it("speaks at once when the viewer may act, with what was waiting", async () => {
    const room = setup();
    await room.open(bidding({ dealer: Seat.SEAT_1, toAct: Seat.SEAT_3 }));
    await room.show(
      bidding({
        dealer: Seat.SEAT_1,
        toAct: Seat.SEAT_4,
        bids: [[Seat.SEAT_3, 1]],
      }),
    );
    await room.pass(100);
    expect(room.said()).toEqual([]);
    await room.show(
      bidding({
        dealer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        bids: [
          [Seat.SEAT_3, 1],
          [Seat.SEAT_4, 0],
        ],
      }),
    );
    await room.pass(0);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_3, 1), bid(Seat.SEAT_4, 0), yourTurn()),
    ]);
    await room.pass(5000);
    expect(room.said()).toEqual([]);
  });

  it("orders bids that arrive together from the seat after the dealer, round the table", async () => {
    const room = setup();
    const watching = { viewer: undefined, hand: [] } as const;
    await room.open(
      bidding({ ...watching, dealer: Seat.SEAT_2, toAct: Seat.SEAT_3 }),
    );
    await room.show(
      bidding({
        ...watching,
        dealer: Seat.SEAT_2,
        toAct: Seat.SEAT_2,
        bids: [
          [Seat.SEAT_1, 1],
          [Seat.SEAT_3, 2],
          [Seat.SEAT_4, 0],
        ],
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(
        bid(Seat.SEAT_3, 2),
        bid(Seat.SEAT_4, 0),
        bid(Seat.SEAT_1, 1),
        waiting(Seat.SEAT_2),
      ),
    ]);
  });
});

describe("arriving (criterion 10)", () => {
  it("says the turn alone on opening a game in play", async () => {
    const room = setup();
    await room.show(threeDown());
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_4)]);
  });

  it("says Your turn at once on opening a game where the viewer is to act", async () => {
    const room = setup();
    await room.show(
      completed(Seat.SEAT_1, { playable: cards(HAND), plays: [] }),
    );
    await room.pass(0);
    expect(room.said()).toEqual([yourTurn()]);
  });

  it("says nothing in the setup room, then the first table's bids and the turn", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await room.pass(5000);
    expect(room.said()).toEqual([]);
    await room.show(
      bidding({
        toAct: Seat.SEAT_4,
        bids: [
          [Seat.SEAT_2, 1],
          [Seat.SEAT_3, 2],
        ],
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(bid(Seat.SEAT_2, 1), bid(Seat.SEAT_3, 2), waiting(Seat.SEAT_4)),
    ]);
  });
});

describe("moves the table jumps over (criterion 11)", () => {
  it("says the turn alone when two tricks of a round were missed", async () => {
    const room = setup();
    await room.open(threeDown());
    await room.show(
      playing({
        tricks: [
          trickWonBy(Seat.SEAT_2),
          trickWonBy(Seat.SEAT_3, "2D 3D 4D 5D"),
        ],
        leader: Seat.SEAT_3,
        plays: cards("7C"),
        toAct: Seat.SEAT_2,
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_2)]);
  });

  it.each([
    ["an empty trick", "", Seat.SEAT_1],
    ["one card down", "2S", Seat.SEAT_2],
  ])(
    "says none of the current trick's cards when two tricks were missed since %s",
    async (_, plays, toAct) => {
      const room = setup();
      await room.open(
        playing({ leader: Seat.SEAT_1, plays: cards(plays), toAct }),
      );
      await room.show(
        playing({
          tricks: [
            trickWonBy(Seat.SEAT_2),
            trickWonBy(Seat.SEAT_3, "2D 3D 4D 5D"),
          ],
          leader: Seat.SEAT_3,
          plays: cards("7C 8C 9C"),
          toAct: Seat.SEAT_2,
        }),
      );
      await room.pass(400);
      expect(room.said()).toEqual([waiting(Seat.SEAT_2)]);
    },
  );

  it("says the turn alone past a round's end when its last trick was not in play", async () => {
    const room = setup();
    await room.open(
      playing({
        round: 3,
        handSize: 3,
        completed: results(2),
        tricks: [trickWonBy(Seat.SEAT_1)],
        leader: Seat.SEAT_1,
        plays: cards("2D"),
        toAct: Seat.SEAT_2,
      }),
    );
    await room.show(nextRound());
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_4)]);
  });
});

describe("during a hold (criterion 12)", () => {
  it("leaves the next trick's cards until the hold ends", async () => {
    const room = setup();
    await room.open(threeDown());
    await room.show(completed(Seat.SEAT_3));
    await room.pass(200);
    await room.show(
      completed(Seat.SEAT_3, { plays: cards("7C"), toAct: Seat.SEAT_4 }),
    );
    await room.pass(1799);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_4, "5S"), won(Seat.SEAT_3)),
    ]);
    await room.pass(1);
    await room.pass(400);
    expect(room.said()).toEqual([
      msg(played(Seat.SEAT_3, "7C"), waiting(Seat.SEAT_4)),
    ]);
  });
});

describe("repeated words (criterion 13)", () => {
  const jumped = (toAct: Seat, extra: Playing = {}) =>
    playing({
      tricks: [trickWonBy(Seat.SEAT_2), trickWonBy(Seat.SEAT_3, "2D 3D 4D 5D")],
      leader: toAct,
      toAct,
      ...extra,
    });

  it("announces Waiting for the same player twice running", async () => {
    const room = setup();
    await room.show(
      playing({ leader: Seat.SEAT_3, toAct: Seat.SEAT_3, plays: [] }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_3)]);
    await room.show(jumped(Seat.SEAT_3));
    await room.pass(400);
    expect(room.said()).toEqual([waiting(Seat.SEAT_3)]);
  });

  it("announces Your turn twice running", async () => {
    const room = setup();
    await room.show(
      playing({
        leader: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        playable: cards(HAND),
      }),
    );
    await room.pass(400);
    expect(room.said()).toEqual([yourTurn()]);
    await room.show(jumped(Seat.SEAT_1, { playable: cards(HAND) }));
    await room.pass(400);
    expect(room.said()).toEqual([yourTurn()]);
  });
});

/** Whether an element or anything round it is a live region. */
const live = (element: Element) =>
  element.closest(
    "[aria-live], [role=status], [role=alert], [role=log], output",
  );

describe("one live region (criteria 14 and 15)", () => {
  it("has exactly one announcer, outside main, with no role", async () => {
    const room = setup();
    await room.open(threeDown());
    expect(announcers()).toHaveLength(1);
    expect(announcers()[0]?.getAttribute("role")).toBeNull();
  });

  it("leaves the side card and the line in the play button's place silent", async () => {
    const room = setup(someSettings({ confirmCardPlay: false }));
    await room.open(threeDown());

    const card = screen.getByRole("group", { name: t("table.status.label") });
    expect(card.textContent).toContain(
      t("table.status.phase", { phase: "playing" }),
    );
    expect(live(card)).toBeNull();
    expect(card.querySelector("[aria-live], [role=status]")).toBeNull();

    const hand = screen.getByRole("list", { name: t("table.hand") });
    const strip = hand.previousElementSibling as HTMLElement;
    const line = within(strip).getByText(
      t("table.play.waiting", { name: "Dario" }),
    );
    expect(live(line)).toBeNull();
  });

  it("speaks German to a German page", async () => {
    const de = createTranslator({
      locale: "de-DE",
      messages: MESSAGES["de-DE"],
    });
    const room = setup(someSettings(), ["de-DE"]);
    await room.show(threeDown());
    await room.pass(400);
    expect(room.said()).toEqual([
      de("table.announce.waiting", { name: "Dario" }),
    ]);
  });

  it("has every announcement in every language, none left in English", () => {
    const english: Record<string, string> = MESSAGES["en-GB"].table.announce;
    for (const [locale, messages] of Object.entries(MESSAGES)) {
      const own: Record<string, string> = messages.table.announce;
      expect(Object.keys(own).sort(), locale).toEqual(
        Object.keys(english).sort(),
      );
      if (locale === "en-GB") continue;
      for (const key of Object.keys(english)) {
        expect(own[key], `${locale} ${key}`).not.toBe(english[key]);
      }
    }
  });
});
