// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { act, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  GameSnapshotSchema,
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
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import {
  ai,
  biddingGame,
  cards,
  human,
  playingGame,
  pregameGame,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";
import { setObservedSize } from "../test/resizeObserver";

function setup(path = "/games/7") {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: { watchGame: games.handler },
  });
  const app = renderApp({ server, path });
  let version = 0n;
  /** Waits for the room to open the game's stream. */
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  return {
    ...app,
    games,
    opened,
    /** Sends a game on the open stream, as the next version. */
    async show(game: GameSnapshot) {
      await opened();
      version++;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await Promise.resolve();
      });
    },
  };
}

function label(card: Card): string {
  return t("cards.name", {
    rank: rankKey(card.rank),
    suit: handSuit(card.suit),
  });
}

function seat(name: string) {
  const seats = screen.getByRole("list", { name: t("table.seats") });
  const found = within(seats)
    .getAllByRole("listitem")
    .find((item) => item.textContent.startsWith(name));
  if (!found) throw new Error(`no seat for ${name}`);
  return found;
}

function handLabels(): (string | null)[] {
  const hand = screen.getByRole("list", { name: t("table.hand") });
  return within(hand)
    .getAllByRole("img")
    .map((card) => card.getAttribute("aria-label"));
}

describe("the game room", () => {
  it("opens one stream for the game, and closes it when the room is left", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(room.games.requests.map((r) => r.gameId)).toEqual([7n]);
    expect(room.games.open()).toBe(1);

    act(() => {
      room.history.push("/");
    });
    await vi.waitFor(() => {
      expect(room.games.open()).toBe(0);
    });
    expect(room.games.requests).toHaveLength(1);
  });

  it("says whose turn it is", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_2 }));
    const plain = { who: (chunks: string) => chunks };
    expect(
      (await screen.findByRole("group", { name: t("table.status.label") }))
        .textContent,
    ).toBe(
      `${t("table.status.phase", { phase: "bidding" })} ${t.markup("table.status.turn", { ...plain, name: "HAL" })}`,
    );

    await room.show(playingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    expect(
      screen.getByRole("group", { name: t("table.status.label") }).textContent,
    ).toBe(
      `${t("table.status.phase", { phase: "playing" })} ${t.markup("table.status.yourTurn", plain)}`,
    );
  });

  it("names every seat, and marks the viewer, the AI players and the dealer", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_3,
        seats: [
          human(1, "Sam"),
          ai(undefined, { displayName: "Bruno" }),
          human(3, "Kim"),
          ai("Sam", { displayName: "Dario" }),
        ],
        dealer: Seat.SEAT_2,
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });

    expect(seat("Kim").textContent).toContain(t("table.you"));
    expect(seat("Bruno").textContent).toContain(t("table.ai"));
    expect(seat("Bruno").textContent).toContain(t("table.dealerShort"));
    expect(seat("Dario").textContent).toContain(t("table.ai"));
    expect(seat("Sam").textContent).not.toContain(t("table.ai"));
    expect(seat("Sam").textContent).not.toContain(t("table.you"));
  });

  it("names a stand-in by its own name, and says whom it stands in for in the scores and on hover", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_3,
        seats: [
          human(1, "Sam"),
          ai(undefined, { displayName: "Bruno", major: 2, minor: 0 }),
          human(3, "Kim"),
          ai("Sam", { displayName: "Dario", major: 2, minor: 0 }),
        ],
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });

    const scores = within(
      await screen.findByRole("table", { name: t("table.scores") }),
    );
    expect(
      scores.getByText("Reckoner 2.0 · standing in for Sam (2)"),
    ).toBeTruthy();
    expect(scores.getByText("Reckoner 2.0")).toBeTruthy();
    expect(within(seat("Dario")).getByText("Dario").getAttribute("title")).toBe(
      "Standing in for Sam (2)",
    );
    expect(
      within(seat("Bruno")).getByText("Bruno").getAttribute("title"),
    ).toBeNull();
  });

  it("shows each seat's bid for this round once it is made", async () => {
    const room = setup();
    await room.show(
      biddingGame({ viewer: Seat.SEAT_1, bids: [[Seat.SEAT_2, 4]] }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });

    expect(seat("HAL").textContent).toContain(t("table.bid", { n: 4 }));
    expect(seat("Kim").textContent).not.toMatch(/\d/);
  });

  it("shows the bids and the trump in the trick area's pills, and in full with the dealer and round in the side card", async () => {
    const room = setup();
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        round: 3,
        handSize: 11,
        dealer: Seat.SEAT_3,
        bids: [[Seat.SEAT_2, 4]],
      }),
    );
    const status = await screen.findByRole("group", {
      name: t("table.status.label"),
    });
    const card = status.parentElement;
    if (!card) throw new Error("no side card");

    const bids = t("table.bids", { bids: 4, tricks: 11 });
    expect(screen.getByRole("img", { name: bids }).textContent).toBe("4/11");
    expect(
      screen.getByRole("img", { name: t("table.trumpsUndecided") }),
    ).toBeTruthy();
    const factOf = (label: string) =>
      within(card).getByText(label, { selector: "dt" }).nextElementSibling
        ?.textContent;
    expect(factOf(t("table.facts.round"))).toBe("3");
    expect(factOf(t("table.facts.dealer"))).toBe("Kim");
    expect(factOf(t("table.facts.trumps"))).toBe(
      t("table.facts.trumpsUndecided"),
    );
    expect(factOf(t("table.facts.bids"))).toBe(
      t("table.facts.bidsValue", { bids: 4, tricks: 11 }),
    );

    await room.show(playingGame({ viewer: Seat.SEAT_1, trump: Trump.SPADES }));
    expect(
      screen.getByRole("img", {
        name: t("table.trumps", { suit: "spades" }),
      }).textContent,
    ).toBe("\u2660");

    await room.show(playingGame({ viewer: Seat.SEAT_1, trump: Trump.NONE }));
    expect(
      screen.getByRole("img", { name: t("table.noTrumps") }).textContent,
    ).toBe(t("table.noTrumpsShort"));
  });

  it("shows the viewer's hand, and no hand to a spectator", async () => {
    const room = setup();
    await room.show(
      biddingGame({ viewer: Seat.SEAT_1, hand: cards("2S 9H KC") }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(handLabels()).toEqual(cards("2S 9H KC").map(label));

    await room.show(biddingGame({}));
    expect(screen.queryByRole("list", { name: t("table.hand") })).toBeNull();
  });

  it("dims the cards that may not be played, only on the viewer's turn to play", async () => {
    const room = setup();
    const hand = cards("2S 9H KH");
    await room.show(biddingGame({ viewer: Seat.SEAT_1, hand }));
    await screen.findByRole("group", { name: t("table.status.label") });
    expect(document.querySelectorAll("[data-dimmed]")).toHaveLength(0);

    await room.show(
      playingGame({
        viewer: Seat.SEAT_1,
        hand,
        toAct: Seat.SEAT_1,
        playable: cards("9H KH"),
      }),
    );
    const dimmed = [...document.querySelectorAll("[data-dimmed]")];
    expect(dimmed.map((card) => card.getAttribute("aria-label"))).toEqual([
      label(cards("2S")[0] as Card),
    ]);
  });

  it("gives each seat's bid its position only where the table is a cross", async () => {
    const word = (position: string) => t("table.panel.position", { position });
    setObservedSize({ width: 375, height: 640 });
    const phone = setup();
    await phone.show(biddingGame({ viewer: Seat.SEAT_1 }));
    const stacked = await screen.findByRole("region", {
      name: t("table.panel.bidding.title"),
    });
    expect(within(stacked).getByText(t("table.panel.tableBids"))).toBeTruthy();
    expect(within(stacked).queryByText(word("left"))).toBeNull();
    phone.unmount();

    setObservedSize({ width: 1024, height: 700 });
    const desktop = setup();
    await desktop.show(biddingGame({ viewer: Seat.SEAT_1 }));
    const cross = await screen.findByRole("region", {
      name: t("table.panel.bidding.title"),
    });
    expect(within(cross).getByText(word("left"))).toBeTruthy();
  });

  it("keeps a hand's two rows as it is played, until the next round", async () => {
    setObservedSize({ width: 375, height: 640 });
    const room = setup();
    const hand = cards("2S 7S 9S QS 3H 10H KH 4C 8C JC 5D 9D KD");
    await room.show(biddingGame({ viewer: Seat.SEAT_1, hand }));
    await screen.findByRole("group", { name: t("table.status.label") });
    const rows = cards("2S 7S 9S QS 5D 9D KD 3H 10H KH 4C 8C JC");
    expect(handLabels()).toEqual(rows.map(label));

    // Split afresh, the rest would pair spades with hearts: kept, the rows
    // only lose the card played.
    const rest = hand.filter(
      (card) => label(card) !== label(cards("3H")[0] as Card),
    );
    await room.show(playingGame({ viewer: Seat.SEAT_1, hand: rest }));
    expect(handLabels()).toEqual(
      cards("2S 7S 9S QS 5D 9D KD 10H KH 4C 8C JC").map(label),
    );

    await room.show(playingGame({ viewer: Seat.SEAT_1, hand: rest, round: 2 }));
    expect(handLabels()).toEqual(
      cards("2S 7S 9S QS 10H KH 4C 8C JC 5D 9D KD").map(label),
    );
  });

  it("draws the table once a game can be shown, after one that could not", async () => {
    const room = setup();
    const partial = biddingGame({ viewer: Seat.SEAT_1 });
    if (partial.state.case === "bidding") partial.state.value.game = undefined;
    await room.show(partial);
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();

    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    await screen.findByRole("list", { name: t("table.seats") });
  });

  it("shows the scores beside the table", async () => {
    const room = setup();
    await room.show(
      playingGame({ viewer: Seat.SEAT_1, totals: [12, 7, 0, 23] }),
    );
    const scores = await screen.findByRole("table", {
      name: t("table.scores"),
    });
    expect(within(scores).getByText("23")).toBeTruthy();
  });

  it("shows the setup screen in place of the table for a pregame", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
  });

  it.each([
    ["unknown", { case: undefined }],
    ["unknown", { case: "finished", value: {} }],
  ] as const)(
    "shows the %s message in place of the table",
    async (text, state) => {
      const room = setup();
      await room.show(create(GameSnapshotSchema, { gameId: 7n, state }));
      await screen.findByText(t(`game.${text}.body`));
      expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
    },
  );

  it("says when the game does not exist", async () => {
    const room = setup();
    await room.opened();
    await act(async () => {
      room.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
      await Promise.resolve();
    });
    await screen.findByText(t("game.notFound.body"));
  });

  it("sends the viewer home with a notice when the game is deleted", async () => {
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1 }));
    await act(async () => {
      room.games.send({ message: { case: "deleted", value: {} } });
      await Promise.resolve();
    });
    await screen.findByText(t("notice.gameDeleted", { name: "Sam’s game" }));
    expect(room.history.location.pathname).toBe("/");
  });

  it.each(["seven", "0", "9223372036854775808"])(
    "opens no stream for %s, which is no game id",
    async (id) => {
      const room = setup(`/games/${id}`);
      await screen.findByText(t("game.notFound.body"));
      expect(room.games.requests).toHaveLength(0);
    },
  );
});
