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
  biddingGame,
  cards,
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
    const who = { who: (chunks: string) => chunks };
    const room = setup();
    await room.show(biddingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_2 }));
    const status = await screen.findByRole("group", {
      name: t("table.status.label"),
    });
    expect(status.textContent).toBe(
      `${t("table.status.phase", { phase: "bidding" })} ${t.markup("table.status.turn", { ...who, name: "HAL" })}`,
    );

    await room.show(playingGame({ viewer: Seat.SEAT_1, toAct: Seat.SEAT_1 }));
    expect(status.textContent).toBe(
      `${t("table.status.phase", { phase: "playing" })} ${t.markup("table.status.yourTurn", who)}`,
    );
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

  it("shows the setup screen in place of the table for a pregame", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
  });

  it("says when it cannot show the game's state, with a link to the lobby", async () => {
    const room = setup();
    await room.show(create(GameSnapshotSchema, { gameId: 7n }));
    await screen.findByText(t("game.unknown.body"));
    expect(screen.queryByRole("list", { name: t("table.seats") })).toBeNull();
    expect(
      screen.getByRole("link", { name: t("game.lobby") }).getAttribute("href"),
    ).toBe("/");
  });

  it("says when the game does not exist, with a link to the lobby", async () => {
    const room = setup();
    await room.opened();
    await act(async () => {
      room.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
      await Promise.resolve();
    });
    await screen.findByText(t("game.notFound.body"));
    expect(
      screen.getByRole("link", { name: t("game.lobby") }).getAttribute("href"),
    ).toBe("/");
  });

  it("describes the delete button by its warning", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    const button = await screen.findByRole("button", {
      name: t("room.delete.button"),
    });
    const id = button.getAttribute("aria-describedby") ?? "";
    expect(document.getElementById(id)?.textContent).toBe(
      t("room.delete.kicker"),
    );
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
