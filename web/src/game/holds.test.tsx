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
  biddingGame,
  card,
  cards,
  finishedGame,
  playingGame,
  roundResult,
  type TrickSpec,
} from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

/** The room, with the settings `GetMe` answers with: the defaults unless given. */
function setup(settings: Settings = someSettings()) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      bid: () => ({ version: 0n }),
      chooseTrump: () => ({ version: 0n }),
      playCard: () => ({ version: 0n }),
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
    /** Lets the app's clock run on by `ms`. */
    async wait(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    actions: () =>
      server.received.filter((call) =>
        ["Bid", "ChooseTrump", "PlayCard"].some((name) =>
          call.procedure.endsWith(`/${name}`),
        ),
      ),
  };
}

type Room = ReturnType<typeof setup>;

function name(of: Card): string {
  return t("cards.name", { rank: rankKey(of.rank), suit: handSuit(of.suit) });
}

/** What follows a card's name when it won its trick. */
const WINNING_SUFFIX = t("cards.winning", { card: "" });

/**
 * The cards in the trick area, by name, without any winning mark or who
 * played them, sorted.
 */
function trickNames(): string[] {
  const list = screen.queryByRole("list", { name: t("table.trick") });
  if (!list) return [];
  return [...list.querySelectorAll("[aria-label]")]
    .map((each) =>
      (each.getAttribute("aria-label") ?? "")
        .replace(WINNING_SUFFIX, "")
        .replace(/, [^,]+$/, ""),
    )
    .sort();
}

function names(text: string): string[] {
  return cards(text).map(name).sort();
}

function namesOf(spec: TrickSpec): string[] {
  return spec.cards.map(name).sort();
}

const hand = () => screen.getByRole("list", { name: t("table.hand") });
const inHand = (of: string) => within(hand()).getByLabelText(name(card(of)));
const playButton = () => {
  const button = hand().previousElementSibling?.querySelector("button");
  if (!button) throw new Error("no play button");
  return button;
};
const press = (element: Element) => fireEvent.click(element, { detail: 1 });
/** A card marked as winning in the trick area (not in the last-trick panel). */
const anyWinningMark = () =>
  screen
    .queryByRole("list", { name: t("table.trick") })
    ?.querySelector("[data-winning]") ?? null;

const TRICKS: readonly TrickSpec[] = [
  { leader: Seat.SEAT_1, cards: cards("2S 3S 4S 5S"), winner: Seat.SEAT_4 },
  { leader: Seat.SEAT_4, cards: cards("2D 3D 4D 5D"), winner: Seat.SEAT_3 },
  { leader: Seat.SEAT_3, cards: cards("6S 7S 8S 9S"), winner: Seat.SEAT_1 },
];
const [T1, T2, T3] = TRICKS as [TrickSpec, TrickSpec, TrickSpec];

type PlayingOptions = NonNullable<Parameters<typeof playingGame>[0]>;

/** Round 1 of five cards each, with `done` tricks complete; the viewer is Sam. */
function playing(done: number, extra: PlayingOptions = {}): GameSnapshot {
  return playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 5,
    hand: cards("2H 3H"),
    tricks: TRICKS.slice(0, done),
    ...extra,
  });
}

/** The latest of a trick hold: three tricks done, and a card led. */
const LATER = () =>
  playing(3, {
    leader: Seat.SEAT_1,
    plays: cards("6C 7C"),
    toAct: Seat.SEAT_3,
  });

function results(count: number, handSize: number) {
  return Array.from({ length: count }, () =>
    roundResult({
      dealer: Seat.SEAT_4,
      bids: [1, 1, 1, 0],
      tricks: [1, 1, 1, 0],
      scores: [11, 11, 11, 10],
      handSize,
      trumpChooser: Seat.SEAT_1,
      made: [true, true, true, true],
    }),
  );
}

/** The last trick of a round of three, still to be completed. */
function endingRound(): GameSnapshot {
  return playingGame({
    viewer: Seat.SEAT_1,
    round: 1,
    handSize: 3,
    hand: cards("2H"),
    tricks: [T1, T2],
    leader: Seat.SEAT_2,
    plays: cards("9C 10C JC"),
    toAct: Seat.SEAT_1,
    playable: cards("2H"),
  });
}

const AFTER = {
  bidding: (completed = 1) =>
    biddingGame({
      viewer: Seat.SEAT_1,
      round: completed + 1,
      handSize: 5,
      hand: cards("2H 3H 4H 5H 6H"),
      completed: results(completed, 3),
      lastTrick: T3,
    }),
  finished: (completed = 1) =>
    finishedGame({
      viewer: Seat.SEAT_1,
      completed: results(completed, 3),
      lastTrick: T3,
    }),
};

/** Whether the bid panel, which a round being bid shows, is on the page. */
const biddingPanel = () =>
  screen.queryByRole("region", { name: t("table.panel.bidding.title") });

/** Shows the first of two snapshots, and then the second. */
async function twice(room: Room, first: GameSnapshot, second: GameSnapshot) {
  await room.show(first);
  await screen.findByRole("group", { name: t("table.status.label") });
  await room.show(second);
}

describe("the first snapshot", () => {
  it("is shown as it is, even with completed tricks", async () => {
    const room = setup();
    await room.show(
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C"),
        toAct: Seat.SEAT_4,
      }),
    );
    await screen.findByRole("group", { name: t("table.status.label") });

    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
    await room.wait(10_000);
    expect(trickNames()).toEqual(names("6C"));
  });
});

describe("a trick hold", () => {
  const next = () =>
    playing(2, { leader: Seat.SEAT_3, plays: cards("6C"), toAct: Seat.SEAT_4 });

  it("ends after two seconds by default, and then shows the latest", async () => {
    const room = setup();
    await twice(room, playing(1), next());

    await room.wait(1999);
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(1);
    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("is not changed, lengthened or shortened by a snapshot that arrives during it", async () => {
    const room = setup();
    await twice(room, playing(1), next());

    await room.wait(1000);
    await room.show(LATER());
    expect(trickNames()).toEqual(namesOf(T2));

    await room.wait(999);
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(1);
    // The latest, with no hold of the trick that completed meanwhile.
    expect(trickNames()).toEqual(names("6C 7C"));
    expect(anyWinningMark()).toBeNull();

    await room.wait(10_000);
    expect(trickNames()).toEqual(names("6C 7C"));
  });
});

describe("a round hold", () => {
  it.each(["bidding", "finished"] as const)(
    "shows the game's last trick when the next snapshot is %s, and ends after two seconds",
    async (kind) => {
      const room = setup();
      await twice(room, endingRound(), AFTER[kind]());

      expect(trickNames()).toEqual(namesOf(T3));
      expect(biddingPanel()).toBeNull();

      await room.wait(1999);
      expect(trickNames()).toEqual(namesOf(T3));
      await room.wait(1);
      expect(trickNames()).toEqual([]);
      expect(anyWinningMark()).toBeNull();
    },
  );

  it("is followed by the latest even if it moved on during the hold", async () => {
    const room = setup();
    await twice(room, endingRound(), AFTER.bidding());
    await room.wait(500);
    await room.show(
      biddingGame({
        viewer: Seat.SEAT_1,
        round: 2,
        handSize: 5,
        hand: cards("2H 3H 4H 5H 6H"),
        completed: results(1, 3),
        lastTrick: T3,
        bids: [[Seat.SEAT_2, 3]],
      }),
    );
    expect(trickNames()).toEqual(namesOf(T3));

    await room.wait(1500);
    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
    expect(
      screen.queryByText(t("table.status.roundOver", { n: 1 })),
    ).toBeNull();
  });
});

describe("no hold", () => {
  it("ends a hold when the game is deleted", async () => {
    const room = setup();
    await twice(
      room,
      playing(1),
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C"),
        toAct: Seat.SEAT_4,
      }),
    );
    expect(trickNames()).toEqual(namesOf(T2));

    await act(async () => {
      room.games.send({ message: { case: "deleted", value: {} } });
      await settle();
    });
    await screen.findByText(t("notice.gameDeleted", { name: "Sam’s game" }));
    expect(room.history.location.pathname).toBe("/");
    expect(screen.queryByRole("list", { name: t("table.trick") })).toBeNull();
  });
});

describe("what ends a hold early", () => {
  /** The viewer, Sam, won the held trick and is to lead: they may play through. */
  const TO_LEAD = () =>
    playing(3, {
      leader: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      playable: cards("2H 3H"),
    });

  async function held(): Promise<Room> {
    const room = setup();
    await twice(room, playing(2), TO_LEAD());
    expect(trickNames()).toEqual(namesOf(T3));
    return room;
  }

  /** Fires an event, and says whether it was left alone: not cancelled, and seen by the window. */
  function untouched(fire: () => boolean, type: string): boolean {
    let seen = false;
    const listener = () => {
      seen = true;
    };
    window.addEventListener(type, listener);
    const notCancelled = fire();
    window.removeEventListener(type, listener);
    return notCancelled && seen;
  }

  describe("a pointer press", () => {
    it("ends it at once, anywhere in the document, and leaves the press alone", async () => {
      const room = await held();
      expect(
        untouched(() => fireEvent.pointerDown(document.body), "pointerdown"),
      ).toBe(true);
      expect(trickNames()).toEqual([]);

      // And no timer later changes anything.
      await room.wait(5000);
      expect(trickNames()).toEqual([]);
    });

    it("ends it and chooses the card when it falls on a card that is a button", async () => {
      await held();
      const control = inHand("2H");
      expect(control.tagName).toBe("BUTTON");

      expect(
        untouched(() => fireEvent.pointerDown(control), "pointerdown"),
      ).toBe(true);
      expect(trickNames()).toEqual([]);
      press(control);

      expect(inHand("2H").getAttribute("aria-pressed")).toBe("true");
      expect(playButton().disabled).toBe(false);
    });
  });

  describe("a key press", () => {
    it("ends it at once, and leaves the key alone", async () => {
      await held();
      expect(
        untouched(
          () => fireEvent.keyDown(document.body, { key: "a" }),
          "keydown",
        ),
      ).toBe(true);
      expect(trickNames()).toEqual([]);
    });

    it("does not end it when the key is one that moves the focus or modifies another", async () => {
      const room = await held();
      for (const key of ["Tab", "Shift"]) {
        fireEvent.keyDown(document.body, { key });
      }
      expect(trickNames()).toEqual(namesOf(T3));
      await room.wait(2000);
      expect(trickNames()).toEqual([]);
    });

    it("does not end it when a key is pressed with Control down", async () => {
      await held();
      fireEvent.keyDown(document.body, { key: "c", ctrlKey: true });
      expect(trickNames()).toEqual(namesOf(T3));
    });
  });

  describe("a move", () => {
    it("ends it before the card is sent, and sends it", async () => {
      const room = await held();
      // Choosing a card is a click, not a press, and ends nothing.
      press(inHand("2H"));
      expect(trickNames()).toEqual(namesOf(T3));
      expect(room.actions()).toHaveLength(0);

      press(playButton());
      expect(trickNames()).toEqual(names("2H"));

      await act(async () => {
        await settle();
      });
      expect(room.actions()).toHaveLength(1);
      const request = room.actions()[0]?.message as PlayCardRequest;
      expect(request.card).toMatchObject(card("2H"));
      expect(request.version).toBe(2n);
    });
  });
});
