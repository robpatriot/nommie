// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  BidReason,
  Seat,
  Trump,
  type Card,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type {
  BidRequest,
  ChooseTrumpRequest,
  PlayCardRequest,
} from "../gen/nommie/v1/game_service_pb";
import { FIRST_RETRY_MS, SENDING_DELAY_MS } from "../live/timings";
import { handSuit } from "../table/cards";
import { rankKey } from "../table/PlayingCard";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import {
  ai,
  biddingGame,
  card,
  cards,
  human,
  playingGame,
  trumpGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

type Answer = () => { version: bigint };

/**
 * The room of game 7 on the fake server. Each action is answered by the
 * next of `answers`, and accepted once they run out.
 */
function setup(...answers: Answer[]) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const answer = () => (answers.shift() ?? (() => ({ version: 0n })))();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      bid: answer,
      chooseTrump: answer,
      playCard: answer,
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  return {
    ...app,
    server,
    games,
    users,
    opened,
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
    /** The actions the server received, oldest first. */
    actions: () =>
      server.received.filter((call) =>
        ["Bid", "ChooseTrump", "PlayCard"].some((name) =>
          call.procedure.endsWith(`/${name}`),
        ),
      ),
  };
}

const refuse = (code: ErrorCode, params?: Record<string, string>) => () => {
  throw serverError(code, params);
};

/** Lets the calls and renders an action started run. */
async function settled() {
  await act(async () => {
    await settle();
  });
}

function name(of: Card): string {
  return t("cards.name", { rank: rankKey(of.rank), suit: handSuit(of.suit) });
}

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
const cardsIn = (list: HTMLElement) =>
  [...list.querySelectorAll("[aria-label]")].map((each) =>
    each.getAttribute("aria-label"),
  );
/** The trick's cards by name, without who played each. */
const trickCards = () =>
  cardsIn(trick()).map((label) => label?.replace(/, [^,]+$/, ""));
const bidField = () =>
  screen.getByRole<HTMLInputElement>("textbox", {
    name: t("table.panel.bid.label"),
  });
const submitBid = () =>
  screen.getByRole<HTMLButtonElement>("button", {
    name: t("table.panel.bid.submit"),
  });
const playButton = () => {
  const strip = hand().previousElementSibling;
  const button = strip?.querySelector("button");
  if (!button) throw new Error("no play button");
  return button;
};
/** A press by a pointer: the browser counts its clicks, a key press has none. */
const press = (element: Element) => fireEvent.click(element, { detail: 1 });
/** The click a browser sends for Enter or Space on a button. */
const pressKey = (element: Element) => fireEvent.click(element, { detail: 0 });

const TO_BID = () =>
  biddingGame({
    viewer: Seat.SEAT_1,
    toAct: Seat.SEAT_1,
    hand: cards("2S 9H KC 4D 7D"),
  });

describe("bidding", () => {
  it("sends the bid typed, on the game's version, and shows it at once", async () => {
    const room = setup();
    await room.show(TO_BID());
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(document.activeElement).toBe(bidField());

    fireEvent.change(bidField(), { target: { value: "3" } });
    press(submitBid());

    // Before the server has answered or sent anything.
    expect(seat("Sam").textContent).toContain(t("table.bid", { n: 3 }));
    expect(
      screen.queryByRole("textbox", { name: t("table.panel.bid.label") }),
    ).toBeNull();

    await settled();
    expect(room.actions()).toHaveLength(1);
    expect(room.actions()[0]?.message as BidRequest).toMatchObject({
      gameId: 7n,
      version: 1n,
      tricks: 3,
    });
    expect(screen.queryByRole("alert")).toBeNull();

    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        bids: [[Seat.SEAT_1, 3]],
      }),
    );
    expect(seat("Sam").textContent).toContain(t("table.bid", { n: 3 }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("can be made with the keyboard alone: the field has the focus, and Enter submits", async () => {
    const room = setup();
    await room.show(TO_BID());
    await screen.findByRole("group", { name: t("table.status.label") });
    const field = bidField();
    expect(document.activeElement).toBe(field);

    fireEvent.change(field, { target: { value: "0" } });
    if (!field.form) throw new Error("no form");
    fireEvent.submit(field.form);
    await settled();

    expect((room.actions()[0]?.message as BidRequest).tricks).toBe(0);
  });

  it("lets a bid be typed before the viewer's turn, and submitted only when it comes", async () => {
    const room = setup();
    await room.show(
      biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_2, handSize: 5 }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    // Before the turn the server has listed nothing, so nothing is flagged.
    fireEvent.change(bidField(), { target: { value: "99" } });
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.change(bidField(), { target: { value: "2" } });
    expect(submitBid().disabled).toBe(true);
    if (!bidField().form) throw new Error("no form");
    fireEvent.submit(bidField().form as HTMLFormElement);
    await settled();
    expect(room.actions()).toHaveLength(0);

    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        handSize: 5,
        bids: [[Seat.SEAT_2, 1]],
      }),
    );
    expect(bidField().value).toBe("2");
    expect(submitBid().disabled).toBe(false);
    press(submitBid());
    await settled();
    expect((room.actions()[0]?.message as BidRequest).tricks).toBe(2);
  });

  it.each([
    ["3", "dealerSum"],
    ["0", "zeroLimit"],
    ["9", "tooHigh"],
    ["", "empty"],
  ] as const)(
    "does not send a bid of %j, leaves it as typed and says why: %s",
    async (typed, problem) => {
      const room = setup();
      await room.show(
        biddingGame({
          viewer: Seat.SEAT_1,
          toAct: Seat.SEAT_1,
          handSize: 5,
          refused: {
            0: BidReason.ZERO_LIMIT,
            3: BidReason.DEALER_SUM,
          },
        }),
      );
      await screen.findByRole("group", { name: t("table.status.label") });
      fireEvent.change(bidField(), { target: { value: typed } });
      fireEvent.blur(bidField());
      press(submitBid());
      await settled();

      expect(room.actions()).toHaveLength(0);
      expect(bidField().value).toBe(typed);
      expect(bidField().getAttribute("aria-invalid")).toBe("true");
      expect(screen.getByRole("alert").textContent).toBe(
        t(`table.panel.bid.problem.${problem}`, { min: 0, max: 5, tricks: 5 }),
      );
    },
  );

  it("takes only digits in the field", async () => {
    const room = setup();
    await room.show(TO_BID());
    await screen.findByRole("group", { name: t("table.status.label") });
    fireEvent.change(bidField(), { target: { value: "1x-" } });
    expect(bidField().value).toBe("1");
  });

  it("gives the bid back, with the server's reason in a toast, when it is refused", async () => {
    const room = setup(
      refuse(ErrorCode.BID_NOT_ALLOWED, { reason: "BID_REASON_DEALER_SUM" }),
    );
    await room.show(TO_BID());
    await screen.findByRole("group", { name: t("table.status.label") });
    fireEvent.change(bidField(), { target: { value: "3" } });
    press(submitBid());
    await settled();

    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.BID_NOT_ALLOWED", { reason: "BID_REASON_DEALER_SUM" }),
    );
    expect(seat("Sam").textContent).not.toContain(t("table.bid", { n: 3 }));
    expect(bidField().value).toBe("3");
  });

  it("lists every seat's bid from the viewer round the table, and marks whose turn it is", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_3,
        toAct: Seat.SEAT_4,
        seats: [
          human(1, "Sam"),
          ai(undefined, { displayName: "Bruno" }),
          human(3, "Kim"),
          ai(undefined, { displayName: "Dario" }),
        ],
        bids: [
          [Seat.SEAT_1, 2],
          [Seat.SEAT_2, 0],
        ],
      }),
    );
    const panel = await screen.findByRole("region", {
      name: t("table.panel.bidding.title"),
    });
    const rows = within(panel).getAllByRole("listitem");
    expect(rows.map((row) => row.textContent.slice(0, 3))).toEqual([
      "Kim",
      "Dar",
      "Sam",
      "Bru",
    ]);
    expect(rows.map((row) => row.textContent.at(-1))).toEqual([
      "—",
      "—",
      "2",
      "0",
    ]);
    expect(rows.map((row) => row.getAttribute("aria-current"))).toEqual([
      null,
      "true",
      null,
      null,
    ]);
    expect(panel.textContent).toContain(
      t("table.panel.waiting", { name: "Dario" }),
    );
  });

  it("gives someone watching the bids and no form", async () => {
    const room = setup();
    await room.show(biddingGame({ toAct: Seat.SEAT_1 }));
    const panel = await screen.findByRole("region", {
      name: t("table.panel.bidding.title"),
    });
    expect(within(panel).queryByRole("textbox")).toBeNull();
    expect(within(panel).queryByRole("button")).toBeNull();
  });
});

describe("choosing trumps", () => {
  const tiles = () => {
    const panel = screen.getByRole("region", {
      name: t("table.panel.trump.title"),
    });
    return within(panel)
      .getAllByRole("button")
      .filter((button) => button.hasAttribute("aria-pressed"));
  };
  const tile = (label: string) => {
    const found = tiles().find((each) => each.textContent === label);
    if (!found) throw new Error(`no tile ${label}`);
    return found;
  };
  const confirm = () =>
    screen.getByRole<HTMLButtonElement>("button", {
      name: t("table.panel.trump.confirm"),
    });

  it("offers the suits in the hand's order, then no trumps", async () => {
    const room = setup();
    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(tiles().map((each) => each.textContent)).toEqual([
      "♠",
      "♥",
      "♣",
      "♦",
      t("table.noTrumps"),
    ]);
    expect(
      screen.getByRole("img", { name: t("table.suit", { suit: "hearts" }) }),
    ).toBeTruthy();
  });

  it("sends the trump chosen and confirmed, and names it at once", async () => {
    const room = setup();
    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(confirm().disabled).toBe(true);

    press(tile("♥"));
    expect(tile("♥").getAttribute("aria-pressed")).toBe("true");
    press(confirm());

    expect(
      screen.getAllByRole("img", {
        name: t("table.trumps", { suit: "hearts" }),
      }),
    ).not.toHaveLength(0);
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: t("table.panel.trump.choosing"),
      }).disabled,
    ).toBe(true);

    await settled();
    expect(room.actions()).toHaveLength(1);
    expect(room.actions()[0]?.message as ChooseTrumpRequest).toMatchObject({
      gameId: 7n,
      version: 1n,
      trump: Trump.HEARTS,
    });
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("puts a chosen suit back when it is pressed again, and sends nothing unconfirmed", async () => {
    const room = setup();
    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    press(tile(t("table.noTrumps")));
    expect(confirm().disabled).toBe(false);
    press(tile(t("table.noTrumps")));
    expect(confirm().disabled).toBe(true);
    await settled();
    expect(room.actions()).toHaveLength(0);
  });

  it("puts the focus on the first suit when the choice comes and nothing has it", async () => {
    const room = setup();
    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(document.activeElement).toBe(tile("\u2660"));
  });

  it("shows no choice to anyone but the chooser", async () => {
    const room = setup();
    await room.show(trumpGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_3 }));
    const panel = await screen.findByRole("region", {
      name: t("table.panel.trump.title"),
    });
    expect(within(panel).queryByRole("button")).toBeNull();
    expect(panel.textContent).toContain(
      t("table.panel.trump.subtitleOther", { name: "Kim" }),
    );
  });
});

describe("playing a card", () => {
  const TO_PLAY = (playable = "9H KH") =>
    playingGame({
      viewer: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      leader: Seat.SEAT_3,
      hand: cards("2S 9H KH"),
      plays: cards("4H 5H"),
      playable: cards(playable),
    });
  const inHand = (of: string) => within(hand()).getByLabelText(name(card(of)));

  it("makes controls of the cards that may be played, in the order shown, after the button that plays one", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    expect(
      within(hand())
        .getAllByRole("button")
        .map((each) => each.getAttribute("aria-label")),
    ).toEqual(cards("9H KH").map(name));
    expect(inHand("2S").getAttribute("role")).toBe("img");
    expect(
      playButton().compareDocumentPosition(inHand("9H")) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(playButton().disabled).toBe(true);
    expect(playButton().textContent).toBe(t("table.play.button"));
  });

  it("plays the card chosen when the button is pressed, and shows it in the trick at once", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    press(inHand("KH"));
    expect(inHand("KH").getAttribute("aria-pressed")).toBe("true");
    expect(playButton().disabled).toBe(false);
    // Its spoken name starts with the words it shows.
    expect(playButton().getAttribute("aria-label")).toBe(
      t("table.play.chosen", { card: name(card("KH")) }),
    );
    expect(playButton().getAttribute("aria-label")).toContain(
      t("table.play.button"),
    );
    press(playButton());

    expect(trickCards()).toEqual(cards("4H 5H KH").map(name));
    expect(cardsIn(hand())).toEqual(cards("2S 9H").map(name));
    expect(playButton().textContent).toBe(t("table.play.playing"));
    expect(playButton().disabled).toBe(true);
    expect(within(hand()).queryByRole("button")).toBeNull();

    await settled();
    expect(room.actions()).toHaveLength(1);
    const request = room.actions()[0]?.message as PlayCardRequest;
    expect(request).toMatchObject({ gameId: 7n, version: 1n });
    expect(request.card).toMatchObject(card("KH"));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("puts a chosen card back when it is pressed again, or anything else is", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    press(inHand("KH"));
    press(inHand("KH"));
    expect(inHand("KH").getAttribute("aria-pressed")).toBe("false");

    press(inHand("KH"));
    press(inHand("9H"));
    expect(inHand("KH").getAttribute("aria-pressed")).toBe("false");
    expect(inHand("9H").getAttribute("aria-pressed")).toBe("true");

    fireEvent.pointerDown(seat("Kim"));
    expect(inHand("9H").getAttribute("aria-pressed")).toBe("false");
    await settled();
    expect(room.actions()).toHaveLength(0);
  });

  it("can be done with the keyboard alone: a key on a card chooses it, and again plays it", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    pressKey(inHand("9H"));
    expect(inHand("9H").getAttribute("aria-pressed")).toBe("true");
    await settled();
    expect(room.actions()).toHaveLength(0);

    pressKey(inHand("9H"));
    await settled();
    expect((room.actions()[0]?.message as PlayCardRequest).card).toMatchObject(
      card("9H"),
    );
  });

  it("forgets a card chosen and not played, so that it is not chosen on a later turn", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });
    press(inHand("KH"));

    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S 9H KH"),
      }),
    );
    await room.show(TO_PLAY());
    expect(inHand("KH").getAttribute("aria-pressed")).toBe("false");
    expect(playButton().disabled).toBe(true);
  });

  it("puts the focus on the first card that may be played when the turn comes and nothing has it", async () => {
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S 9H KH"),
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(document.activeElement).toBe(document.body);

    await room.show(TO_PLAY());
    expect(document.activeElement).toBe(inHand("9H"));

    // Played from the keyboard, the card goes and takes the focus with it;
    // the next turn brings it back to the hand.
    pressKey(inHand("9H"));
    pressKey(inHand("9H"));
    await settled();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_1,
        hand: cards("2S KH"),
        playable: cards("2S KH"),
      }),
    );
    expect(document.activeElement).toBe(inHand("2S"));
  });

  it("leaves the focus where it is when the turn comes and something has it", async () => {
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S 9H KH"),
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    const elsewhere = screen.getByRole("button", {
      name: t("header.account.menu", { name: "Ada" }),
    });
    elsewhere.focus();

    await room.show(TO_PLAY());
    expect(document.activeElement).toBe(elsewhere);
  });

  it("says when any card may be played, and nothing when some may not", async () => {
    const room = setup();
    await room.show(TO_PLAY("2S 9H KH"));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(
      screen.getByRole("img", { name: t("table.play.anyCardFull") })
        .textContent,
    ).toBe(t("table.play.anyCard"));

    await room.show(TO_PLAY("9H KH"));
    expect(
      screen.queryByRole("img", { name: t("table.play.anyCardFull") }),
    ).toBeNull();
  });

  it("offers no card while someone else is to play, and says who", async () => {
    const room = setup();
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S 9H KH"),
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(within(hand()).queryByRole("button")).toBeNull();
    expect(playButton().disabled).toBe(true);
    expect(playButton().textContent).toBe(
      t("table.play.waiting", { name: "HAL" }),
    );
    expect(
      screen.queryByRole("img", { name: t("table.play.anyCardFull") }),
    ).toBeNull();
  });

  it("gives the card back to the hand, with a toast, when the server refuses it", async () => {
    const room = setup(refuse(ErrorCode.MUST_FOLLOW_SUIT));
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });
    press(inHand("KH"));
    press(playButton());
    await settled();

    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.MUST_FOLLOW_SUIT"),
    );
    expect(cardsIn(hand())).toEqual(cards("2S 9H KH").map(name));
    expect(trickCards()).toEqual(cards("4H 5H").map(name));
    expect(inHand("KH").tagName).toBe("BUTTON");
  });

  it("shows the server's game, not the move, once the game has moved on without it", async () => {
    const room = setup(refuse(ErrorCode.SERVICE_UNAVAILABLE));
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });
    press(inHand("KH"));
    press(playButton());
    await settled();
    expect(trickCards()).toEqual(cards("4H 5H KH").map(name));

    // An AI took the seat over and played for it.
    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        leader: Seat.SEAT_3,
        hand: cards("2S KH"),
        plays: cards("4H 5H 9H"),
      }),
    );
    expect(trickCards()).toEqual(cards("4H 5H 9H").map(name));
    expect(cardsIn(hand())).toEqual(cards("2S KH").map(name));
    await act(async () => {
      await room.clock.advance(60_000);
    });
    expect(room.actions()).toHaveLength(1);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("moves and the connection", () => {
  const TO_PLAY = () =>
    playingGame({
      viewer: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      hand: cards("2S 9H"),
      playable: cards("2S 9H"),
    });
  const inHand = (of: string) => within(hand()).getByLabelText(name(card(of)));

  it("lets the viewer play after a reconnect on their turn, on the version held", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    // The stream drops on the viewer's turn, and comes back with nothing new.
    await act(async () => {
      room.server.dropStreams();
      await room.clock.advance(FIRST_RETRY_MS);
    });
    await room.opened();
    expect(room.games.requests.at(-1)?.lastVersion).toBe(1n);
    await act(async () => {
      room.games.send({
        message: { case: "heartbeat", value: { version: 1n } },
      });
      await settle();
    });

    expect(playButton().textContent).toBe(t("table.play.button"));
    press(inHand("9H"));
    press(playButton());
    await settled();
    expect(room.actions()).toHaveLength(1);
    expect(room.actions()[0]?.message as PlayCardRequest).toMatchObject({
      version: 1n,
    });
  });

  it("keeps a move made while offline in view, and sends it as first made once the network is back", async () => {
    const room = setup();
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });

    room.server.offline = true;
    await act(async () => {
      room.server.dropStreams();
      await settle();
    });
    press(inHand("9H"));
    press(playButton());
    expect(trickCards()).toEqual([name(card("9H"))]);
    expect(cardsIn(hand())).toEqual([name(card("2S"))]);

    // It stays there, marked as slow, however long the outage lasts.
    await act(async () => {
      await room.clock.advance(SENDING_DELAY_MS);
    });
    expect(trick().querySelector("[data-dimmed]")).not.toBeNull();
    await act(async () => {
      await room.clock.advance(30_000);
    });
    expect(trickCards()).toEqual([name(card("9H"))]);
    expect(room.actions()).toHaveLength(0);
    await screen.findByText(t("connection.reconnecting"));

    room.server.offline = false;
    await act(async () => {
      room.wake.fire();
      await settle();
    });
    await room.opened();
    // The user's stream is back as well, which the indicator waits for.
    await vi.waitFor(() => {
      expect(room.users.open()).toBe(1);
    });
    await act(async () => {
      room.users.send({ message: { case: "heartbeat", value: { token: "" } } });
      await settle();
    });
    expect(room.actions()).toHaveLength(1);
    const request = room.actions()[0]?.message as PlayCardRequest;
    expect(request.version).toBe(1n);
    expect(request.card).toMatchObject(card("9H"));

    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S"),
        plays: cards("9H"),
      }),
    );
    expect(trickCards()).toEqual([name(card("9H"))]);
    expect(trick().querySelector("[data-dimmed]")).toBeNull();
    expect(cardsIn(hand())).toEqual([name(card("2S"))]);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByText(t("connection.reconnecting"))).toBeNull();
  });

  it("shows a bid that is slow to send as faint, until the server answers", async () => {
    const room = setup();
    await room.show(TO_BID());
    await screen.findByRole("group", { name: t("table.status.label") });
    room.server.offline = true;
    fireEvent.change(bidField(), { target: { value: "3" } });
    press(submitBid());
    await act(async () => {
      await room.clock.advance(SENDING_DELAY_MS);
    });
    expect(document.querySelector("[data-sending]")?.textContent).toBe("3");

    room.server.offline = false;
    await act(async () => {
      room.wake.fire();
      await settle();
    });
    expect(room.actions()).toHaveLength(1);
    expect(document.querySelector("[data-sending]")).toBeNull();
    expect(seat("Sam").textContent).toContain(t("table.bid", { n: 3 }));
  });

  it("says nothing when a move whose answer was lost turns out to have landed", async () => {
    const room = setup(
      refuse(ErrorCode.TIMEOUT),
      refuse(ErrorCode.VERSION_CONFLICT),
    );
    await room.show(TO_PLAY());
    await screen.findByRole("group", { name: t("table.status.label") });
    press(inHand("9H"));
    press(playButton());
    await act(async () => {
      await room.clock.advance(FIRST_RETRY_MS);
    });
    expect(room.actions()).toHaveLength(2);

    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        toAct: Seat.SEAT_2,
        hand: cards("2S"),
        plays: cards("9H"),
      }),
    );
    expect(trickCards()).toEqual([name(card("9H"))]);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
