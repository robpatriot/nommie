// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Seat, type Card, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { PlayCardRequest } from "../gen/nommie/v1/game_service_pb";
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
  card,
  cards,
  playingGame,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

function setup(settings: Settings = someSettings({ confirmCardPlay: false })) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      playCard: () => ({ version: 0n }),
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
    ...app,
    server,
    users,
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
    async account(settings: Settings) {
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: { case: "account", value: { user: aUser(), settings } },
        });
        await settle();
      });
    },
    async flush() {
      await act(async () => {
        await settle();
      });
    },
    plays: () =>
      server.received.filter((call) => call.procedure.endsWith("/PlayCard")),
  };
}

function nameOf(of: Card): string {
  return t("cards.name", { rank: rankKey(of.rank), suit: handSuit(of.suit) });
}

const hand = () => screen.getByRole("list", { name: t("table.hand") });
const inHand = (of: string) => within(hand()).getByLabelText(nameOf(card(of)));
const strip = () => {
  const element = hand().previousElementSibling;
  if (!element) throw new Error("no strip");
  return element;
};
const stripButton = () => strip().querySelector("button");
const statusLine = () => strip().querySelector("p");
const chosenCards = () => hand().querySelectorAll('[aria-pressed="true"]');
const press = (element: Element) => fireEvent.click(element, { detail: 1 });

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

/** The viewer, Sam, is to play, and may play 2H and 3H. */
const myTurn = (playable = "2H 3H") =>
  playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 5,
    hand: cards("2H 3H"),
    tricks: [T1],
    leader: Seat.SEAT_1,
    toAct: Seat.SEAT_1,
    playable: cards(playable),
  });

describe("playing a card with confirmation off", () => {
  it("plays a card at once when it is pressed, and draws it in the trick as a pending move", async () => {
    const room = setup();
    await room.show(myTurn());
    press(inHand("2H"));
    await room.flush();

    expect(room.plays()).toHaveLength(1);
    const request = room.plays()[0]?.message as PlayCardRequest;
    expect(request.card).toMatchObject(card("2H"));
    const trick = screen.getByRole("list", { name: t("table.trick") });
    expect(
      within(trick).getByLabelText(`${nameOf(card("2H"))}, ${t("table.you")}`),
    ).toBeTruthy();
    expect(chosenCards()).toHaveLength(0);
  });

  it("sends nothing for a card the viewer may not play", async () => {
    const room = setup();
    await room.show(myTurn("2H"));
    press(inHand("3H"));
    await room.flush();
    expect(room.plays()).toHaveLength(0);
    expect(chosenCards()).toHaveLength(0);
  });

  describe("the status line in the button's place", () => {
    it("reads Tap a legal card to play immediately when the viewer may play, and is no live region", async () => {
      const room = setup();
      await room.show(myTurn());
      const line = statusLine();
      expect(line?.textContent).toBe(t("table.play.tapToPlay"));
      expect(line?.getAttribute("aria-live")).toBeNull();
    });

    it("reads Pausing… where the button would, during a hold when the viewer is to act but cannot play through", async () => {
      const room = setup();
      await room.show(
        playingGame({
          viewer: Seat.SEAT_1,
          round: 1,
          handSize: 5,
          hand: cards("2H 3H"),
          tricks: [T1],
        }),
      );
      await screen.findByRole("group", { name: t("table.status.label") });
      // The held trick was won by Seat 3, who led the next; the viewer is
      // to act in it.
      await room.show(
        playingGame({
          viewer: Seat.SEAT_1,
          round: 1,
          handSize: 5,
          hand: cards("2H 3H"),
          tricks: [T1, T2],
          leader: Seat.SEAT_3,
          plays: cards("6C 7C"),
          toAct: Seat.SEAT_1,
          playable: cards("2H 3H"),
        }),
      );
      expect(statusLine()?.textContent).toBe(t("table.play.pausing"));
    });
  });
});

describe("playing a card with confirmation on", () => {
  const on = () => someSettings({ confirmCardPlay: true });

  it("raises a card when it is pressed, and plays it with the button", async () => {
    const room = setup(on());
    await room.show(myTurn());
    press(inHand("2H"));
    await room.flush();
    expect(room.plays()).toHaveLength(0);
    expect(inHand("2H").getAttribute("aria-pressed")).toBe("true");

    const button = stripButton() as HTMLButtonElement;
    expect(button.disabled).toBe(false);
    press(button);
    await room.flush();
    expect(room.plays()).toHaveLength(1);
  });
});

describe("a change of the setting while the table is on screen", () => {
  it("makes the hand play at once when confirmation goes off", async () => {
    const room = setup(someSettings({ confirmCardPlay: true }));
    await room.show(myTurn());
    expect(stripButton()).not.toBeNull();

    await room.account(someSettings({ confirmCardPlay: false }));
    expect(stripButton()).toBeNull();
    expect(statusLine()?.textContent).toBe(t("table.play.tapToPlay"));
    press(inHand("2H"));
    await room.flush();
    expect(room.plays()).toHaveLength(1);
  });

  it("puts a chosen card back when confirmation goes off, and does not choose it again when it comes on", async () => {
    const room = setup(someSettings({ confirmCardPlay: true }));
    await room.show(myTurn());
    press(inHand("2H"));
    expect(inHand("2H").getAttribute("aria-pressed")).toBe("true");

    await room.account(someSettings({ confirmCardPlay: false }));
    expect(chosenCards()).toHaveLength(0);

    await room.account(someSettings({ confirmCardPlay: true }));
    expect(chosenCards()).toHaveLength(0);
    expect(room.plays()).toHaveLength(0);
  });
});
