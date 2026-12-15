// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  GameSnapshotSchema,
  Seat,
  type Card,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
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
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import {
  biddingGame,
  card,
  cards,
  finishedGame,
  playingGame,
  pregameGame,
  roundResult,
  trumpGame,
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

/** The cards in the trick area, by name, without any winning mark, sorted. */
function trickNames(): string[] {
  const list = screen.queryByRole("list", { name: t("table.trick") });
  if (!list) return [];
  return [...list.querySelectorAll("[aria-label]")]
    .map((each) =>
      (each.getAttribute("aria-label") ?? "").replace(WINNING_SUFFIX, ""),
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
const pressKey = (element: Element) => fireEvent.click(element, { detail: 0 });
/** A card marked as winning in the trick area (not in the last-trick panel). */
const anyWinningMark = () =>
  screen
    .queryByRole("list", { name: t("table.trick") })
    ?.querySelector("[data-winning]") ?? null;

const TRICKS: readonly TrickSpec[] = [
  { leader: Seat.SEAT_1, cards: cards("2S 3S 4S 5S"), winner: Seat.SEAT_4 },
  { leader: Seat.SEAT_4, cards: cards("2D 3D 4D 5D"), winner: Seat.SEAT_3 },
  { leader: Seat.SEAT_3, cards: cards("6S 7S 8S 9S"), winner: Seat.SEAT_1 },
  { leader: Seat.SEAT_1, cards: cards("6D 7D 8D 9D"), winner: Seat.SEAT_2 },
];
const [T1, T2, T3, T4] = TRICKS as [TrickSpec, TrickSpec, TrickSpec, TrickSpec];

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
  trump: (completed = 1) =>
    trumpGame({
      viewer: Seat.SEAT_1,
      toAct: Seat.SEAT_1,
      round: completed + 1,
      handSize: 5,
      hand: cards("2H 3H 4H 5H 6H"),
      completed: results(completed, 3),
      lastTrick: T3,
    }),
  playing: (completed = 1) =>
    playingGame({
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
  await screen.findByRole("status");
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
    await screen.findByRole("status");

    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
    await room.wait(10_000);
    expect(trickNames()).toEqual(names("6C"));
  });

  it("is shown as it is when it follows the end of a round", async () => {
    const room = setup();
    await room.show(AFTER.bidding());
    await screen.findByRole("status");

    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
  });
});

describe("a trick hold", () => {
  const next = () =>
    playing(2, { leader: Seat.SEAT_3, plays: cards("6C"), toAct: Seat.SEAT_4 });

  it("shows the four cards of the trick just completed, and not the trick after it", async () => {
    const room = setup();
    await twice(room, playing(1), next());

    expect(trickNames()).toEqual(namesOf(T2));
  });

  it("ends after two seconds by default, and then shows the latest", async () => {
    const room = setup();
    await twice(room, playing(1), next());

    await room.wait(1999);
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(1);
    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("lasts as long as the pause settings say", async () => {
    const room = setup(someSettings({ pauseMs: 5000 }));
    await twice(room, playing(1), next());

    await room.wait(4999);
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(1);
    expect(trickNames()).toEqual(names("6C"));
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

  it("is the same when a snapshot that arrives during it is the same trick's next card", async () => {
    const room = setup();
    await twice(room, playing(1), next());

    await room.show(
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C 7C"),
        toAct: Seat.SEAT_1,
      }),
    );
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(2000);
    expect(trickNames()).toEqual(names("6C 7C"));
  });
});

describe("a round hold", () => {
  it.each(Object.keys(AFTER) as (keyof typeof AFTER)[])(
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
  it("starts when two tricks of a round have completed since", async () => {
    const room = setup();
    await twice(room, playing(1), LATER());

    expect(trickNames()).toEqual(names("6C 7C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("starts when a round's end is reached from further back than its last trick", async () => {
    const room = setup();
    await twice(
      room,
      playingGame({
        viewer: Seat.SEAT_1,
        round: 1,
        handSize: 3,
        hand: cards("2H"),
        tricks: [T1],
      }),
      AFTER.bidding(),
    );

    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
  });

  it("starts when a round's end is followed by a completed trick of the next round", async () => {
    const room = setup();
    await twice(
      room,
      endingRound(),
      playingGame({
        viewer: Seat.SEAT_1,
        round: 2,
        handSize: 5,
        hand: cards("2H 3H 4H 5H"),
        tricks: [T4],
        completed: results(1, 3),
        lastTrick: T3,
        leader: Seat.SEAT_2,
        plays: cards("6C"),
        toAct: Seat.SEAT_3,
      }),
    );

    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
    expect(
      screen.queryByText(t("table.status.roundOver", { n: 1 })),
    ).toBeNull();
  });

  it("starts when more than one round has completed", async () => {
    const room = setup();
    await twice(room, endingRound(), AFTER.bidding(2));

    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
  });

  it("starts from a game in pregame", async () => {
    const room = setup();
    await room.show(pregameGame({ viewer: Seat.SEAT_1 }));
    await screen.findByText(t("setup.kicker"));
    await room.show(
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C"),
        toAct: Seat.SEAT_4,
      }),
    );

    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("starts from a game abandoned", async () => {
    const room = setup();
    await room.show(
      create(GameSnapshotSchema, {
        gameId: 7n,
        state: { case: "abandoned", value: {} },
      }),
    );
    await screen.findByText(t("abandoned.kicker"));
    await room.show(
      playing(2, {
        leader: Seat.SEAT_3,
        plays: cards("6C"),
        toAct: Seat.SEAT_4,
      }),
    );

    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("starts to a game abandoned: the message shows at once", async () => {
    const room = setup();
    await twice(
      room,
      playing(1),
      create(GameSnapshotSchema, {
        gameId: 7n,
        state: { case: "abandoned", value: {} },
      }),
    );

    await screen.findByText(t("abandoned.kicker"));
    expect(screen.queryByRole("list", { name: t("table.trick") })).toBeNull();
  });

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

  it("ends a hold when the game turns out to be missing", async () => {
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
      room.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
      await settle();
    });
    await screen.findByText(t("game.notFound"));
    expect(screen.queryByRole("list", { name: t("table.trick") })).toBeNull();
  });
});

describe("the pause settings", () => {
  const trickNext = () =>
    playing(2, { leader: Seat.SEAT_3, plays: cards("6C"), toAct: Seat.SEAT_4 });

  it("hold no trick with betweenTricks false, and still hold a round", async () => {
    const room = setup(someSettings({ pauseBetweenTricks: false }));
    await twice(room, playing(1), trickNext());
    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("hold a round with betweenTricks false", async () => {
    const room = setup(someSettings({ pauseBetweenTricks: false }));
    await twice(room, endingRound(), AFTER.bidding());
    expect(trickNames()).toEqual(namesOf(T3));
    await room.wait(2000);
    expect(trickNames()).toEqual([]);
  });

  it("hold no round with endOfRound false", async () => {
    const room = setup(someSettings({ pauseAtRoundEnd: false }));
    await twice(room, endingRound(), AFTER.bidding());
    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
  });

  it("hold a trick with endOfRound false", async () => {
    const room = setup(someSettings({ pauseAtRoundEnd: false }));
    await twice(room, playing(1), trickNext());
    expect(trickNames()).toEqual(namesOf(T2));
    await room.wait(2000);
    expect(trickNames()).toEqual(names("6C"));
  });

  it("hold nothing with no seconds: no trick", async () => {
    const room = setup(someSettings({ pauseMs: 0 }));
    await twice(room, playing(1), trickNext());
    expect(trickNames()).toEqual(names("6C"));
    expect(anyWinningMark()).toBeNull();
  });

  it("hold nothing with no seconds: no round", async () => {
    const room = setup(someSettings({ pauseMs: 0 }));
    await twice(room, endingRound(), AFTER.bidding());
    expect(trickNames()).toEqual([]);
    expect(biddingPanel()).not.toBeNull();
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

    it("ends it when it falls on an element that is not a control", async () => {
      await held();
      const seats = screen.getByRole("list", { name: t("table.seats") });
      fireEvent.pointerDown(
        within(seats).getAllByRole("listitem")[2] as Element,
      );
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

    it("ends it for Enter on a card, which then still chooses the card", async () => {
      await held();
      const control = inHand("3H");
      expect(
        untouched(
          () => fireEvent.keyDown(control, { key: "Enter" }),
          "keydown",
        ),
      ).toBe(true);
      expect(trickNames()).toEqual([]);
      pressKey(control);

      expect(inHand("3H").getAttribute("aria-pressed")).toBe("true");
    });

    it.each(["Tab", "Shift", "Control", "Alt", "Meta"])(
      "does not end it when the key is %s",
      async (key) => {
        const room = await held();
        expect(
          untouched(() => fireEvent.keyDown(document.body, { key }), "keydown"),
        ).toBe(true);
        expect(trickNames()).toEqual(namesOf(T3));

        await room.wait(1999);
        expect(trickNames()).toEqual(namesOf(T3));
        await room.wait(1);
        expect(trickNames()).toEqual([]);
      },
    );

    it.each([
      ["Control", { ctrlKey: true }],
      ["Alt", { altKey: true }],
      ["Meta", { metaKey: true }],
    ])(
      "does not end it when a key is pressed with %s down",
      async (_, modifier) => {
        const room = await held();
        fireEvent.keyDown(document.body, { key: "c", ...modifier });
        expect(trickNames()).toEqual(namesOf(T3));

        await room.wait(2000);
        expect(trickNames()).toEqual([]);
      },
    );

    it("ends it for a key pressed with only Shift down", async () => {
      await held();
      fireEvent.keyDown(document.body, { key: "A", shiftKey: true });
      expect(trickNames()).toEqual([]);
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
