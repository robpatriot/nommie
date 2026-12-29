// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  AiDifficulty,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { ai, biddingGame, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

interface Answer {
  readonly version: bigint;
}
type Respond = () => Answer | Promise<Answer>;

/** An answer that the test gives, or refuses, when it chooses. */
function gate() {
  let release: (version: bigint) => void = () => undefined;
  let refuse: (error: unknown) => void = () => undefined;
  const promise = new Promise<Answer>((resolve, reject) => {
    release = (version) => {
      resolve({ version });
    };
    refuse = reject;
  });
  return { respond: () => promise, release, refuse };
}

/**
 * The room of game 7 on the fake server. Every action is answered by
 * `respond`: accepted, with no version to wait for, unless it says otherwise.
 */
function setup(
  options: {
    respond?: Respond;
    user?: User;
    /** Whether a leave is answered as having deleted the game. */
    leaveDeletes?: boolean;
  } = {},
) {
  const respond = options.respond ?? (() => ({ version: 0n }));
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: options.user ?? aUser() }),
      watchUser: users.handler,
    },
    game: {
      watchGame: games.handler,
      joinGame: () => respond(),
      takeAISeat: () => respond(),
      takeSeatBack: () => respond(),
      setReady: () => respond(),
      addAI: () => respond(),
      removeAI: () => respond(),
      removePlayer: () => respond(),
      startGame: () => respond(),
      leaveGame: async () => ({
        ...(await respond()),
        deleted: options.leaveDeletes ?? false,
      }),
      deleteGame: async () => {
        await respond();
        return {};
      },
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
    /** Sends a game on the open stream, as the next version or as `at`. */
    async show(game: GameSnapshot, at?: bigint) {
      await opened();
      version = at ?? version + 1n;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    async deleted() {
      await act(async () => {
        games.send({ message: { case: "deleted", value: {} } });
        await settle();
      });
    },
    /** The requests of one procedure the server received. */
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
    /** Lets the calls and renders an action started run. */
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

type Room = ReturnType<typeof setup>;

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");
const LEE = human(3, "Lee");

/** Sam, the signed-in user, hosts and sits at seat 1. */
const HOST = () => pregameGame({ viewer: Seat.SEAT_1 });
/** Sam is Kim's guest. */
const GUEST = () =>
  pregameGame({
    seats: [SAM, KIM, null, null],
    hostUserId: 2,
    viewer: Seat.SEAT_1,
  });

/** A button of the page, not of an open dialog: both may share a name. */
function pageButton(name: string): HTMLButtonElement {
  const found = screen
    .getAllByRole<HTMLButtonElement>("button", { name })
    .find((each) => !each.closest("dialog"));
  if (!found) throw new Error(`no button ${name} on the page`);
  return found;
}
function dialog() {
  return screen.getByRole("dialog");
}
function dialogButton(name: string) {
  return within(dialog()).getByRole<HTMLButtonElement>("button", { name });
}
const button = (name: string) =>
  screen.getByRole<HTMLButtonElement>("button", { name });
const click = (element: Element) => {
  fireEvent.click(element);
};

/** The notices on screen: polite statuses with these words. */
function notices(text: string) {
  return screen
    .queryAllByRole("status")
    .filter((each) => each.textContent.includes(text));
}

interface Scenario {
  readonly name: string;
  readonly procedure: string;
  readonly game: () => GameSnapshot;
  readonly user?: User;
  /** The words of the button that sends the action. */
  readonly label: string;
  /** Pressing the button opens this dialog, whose confirm button is pressed. */
  readonly dialog?: boolean;
  /** What the request carries besides the game and its version. */
  readonly carries?: Record<string, unknown>;
}

const SCENARIOS: readonly Scenario[] = [
  {
    name: "taking a free seat",
    procedure: "JoinGame",
    game: () => pregameGame({}),
    label: t("setup.join.free"),
  },
  {
    name: "taking an AI player's seat",
    procedure: "TakeAISeat",
    game: () => pregameGame({ seats: [SAM, ai(), KIM, LEE] }),
    label: t("setup.join.ai"),
  },
  {
    name: "marking ready",
    procedure: "SetReady",
    game: () => GUEST(),
    label: t("setup.ready.mark"),
    carries: { ready: true },
  },
  {
    name: "marking not ready",
    procedure: "SetReady",
    game: () =>
      pregameGame({
        seats: [SAM, KIM, null, null],
        ready: [Seat.SEAT_1],
        hostUserId: 2,
        viewer: Seat.SEAT_1,
      }),
    label: t("setup.ready.unmark"),
    carries: { ready: false },
  },
  {
    name: "starting the game",
    procedure: "StartGame",
    game: () =>
      pregameGame({
        seats: [SAM, KIM, ai(), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    label: t("setup.start.button"),
  },
  {
    name: "adding an AI player",
    procedure: "AddAI",
    game: () => HOST(),
    label: t("setup.ai.add"),
    carries: {
      personality: "reckoner",
      difficulty: AiDifficulty.STRONG,
    },
  },
  {
    name: "removing an AI player",
    procedure: "RemoveAI",
    game: () =>
      pregameGame({ seats: [SAM, ai(), null, null], viewer: Seat.SEAT_1 }),
    label: t("setup.ai.remove", { n: 2 }),
    carries: { seat: Seat.SEAT_2 },
  },
  {
    name: "removing a player",
    procedure: "RemovePlayer",
    game: () =>
      pregameGame({ seats: [SAM, KIM, null, null], viewer: Seat.SEAT_1 }),
    label: t("setup.seats.remove", { name: "Kim" }),
    carries: { userId: 2n },
  },
  {
    name: "taking a seat back",
    procedure: "TakeSeatBack",
    game: () =>
      biddingGame({
        awayFrom: Seat.SEAT_1,
        canTakeSeatBack: true,
        hostUserId: 2,
      }),
    label: t("room.seatBack.button"),
  },
  {
    name: "leaving",
    procedure: "LeaveGame",
    game: () => GUEST(),
    label: t("room.leave.confirm"),
    dialog: true,
  },
  {
    name: "deleting",
    procedure: "DeleteGame",
    game: () => HOST(),
    label: t("room.delete.confirm"),
    dialog: true,
  },
];

/** Presses the scenario's button, confirming in its dialog if it has one. */
function press(scenario: Scenario) {
  if (scenario.dialog) {
    const opener =
      scenario.procedure === "LeaveGame"
        ? t("room.leave.button")
        : t("room.delete.button");
    click(pageButton(opener));
    click(dialogButton(scenario.label));
    return;
  }
  click(button(scenario.label));
}

describe("every action of the room", () => {
  it.each(SCENARIOS)(
    "$name carries the game's id and the version of the latest snapshot",
    async (scenario) => {
      const room = setup();
      await room.show(scenario.game(), 3n);
      await room.show(scenario.game(), 4n);
      await screen.findByRole("main");
      press(scenario);
      await room.settled();

      const calls = room.requests(scenario.procedure);
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({
        gameId: 7n,
        version: 4n,
        ...scenario.carries,
      });
    },
  );
});

// One function runs every action, so marking ready stands for them all.
describe("an action in hand", () => {
  const MARK = t("setup.ready.mark");
  const MARKING = t("setup.ready.marking");

  /** The room at version 3 with a ready call out, unanswered. */
  async function marking() {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(GUEST(), 3n);
    await screen.findByRole("main");
    click(button(MARK));
    await room.settled();
    return { room, answer };
  }

  it("is sent once for repeated presses, its button disabled and saying that it is working", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(GUEST());
    await screen.findByRole("main");
    const mark = button(MARK);
    click(mark);
    click(mark);
    await room.settled();
    expect(button(MARKING).disabled).toBe(true);

    click(button(MARKING));
    await room.settled();
    expect(room.requests("SetReady")).toHaveLength(1);
  });

  it("ends at once on a failure, with an error toast, and is not sent again", async () => {
    const { room, answer } = await marking();
    await act(async () => {
      answer.refuse(serverError(ErrorCode.VERSION_CONFLICT));
      await settle();
    });
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.VERSION_CONFLICT"),
    );
    expect(button(MARK).disabled).toBe(false);

    await act(() => room.clock.advance(120_000));
    expect(room.requests("SetReady")).toHaveLength(1);
  });

  it("stays in hand until the page holds the version the call answered", async () => {
    const { room, answer } = await marking();
    await act(async () => {
      answer.release(5n);
      await settle();
    });
    expect(button(MARKING).disabled).toBe(true);

    await room.show(GUEST(), 4n);
    expect(button(MARKING).disabled).toBe(true);

    await room.show(GUEST(), 5n);
    expect(button(MARK).disabled).toBe(false);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it.each([
    ["a later version arrives", 4n, 9n],
    ["the version was already held", 3n, null],
  ])("ends when %s", async (_n, answered, next) => {
    const { room, answer } = await marking();
    await act(async () => {
      answer.release(answered);
      await settle();
    });
    if (next) await room.show(GUEST(), next);
    expect(button(MARK).disabled).toBe(false);
  });
});

describe("one action at a time", () => {
  /** A full table that is ready to play. */
  const BUSY = () =>
    pregameGame({
      seats: [SAM, ai(), KIM, ai()],
      ready: [Seat.SEAT_1, Seat.SEAT_3],
      viewer: Seat.SEAT_1,
    });

  it("disables every other room button while one is out, and the copy button not", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(BUSY());
    await screen.findByRole("main");
    click(button(t("setup.ready.unmark")));
    await room.settled();

    for (const name of [
      t("setup.ai.remove", { n: 2 }),
      t("setup.seats.remove", { name: "Kim" }),
      t("setup.start.button"),
      t("setup.actions.rename"),
      t("room.leave.button"),
      t("room.delete.button"),
    ]) {
      expect(button(name).disabled, name).toBe(true);
    }
    expect(button(t("setup.actions.copy")).disabled).toBe(false);
  });

  it("leaves the cancel button of a dialog enabled while its confirm is out", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(GUEST());
    await screen.findByRole("main");
    click(pageButton(t("room.leave.button")));
    click(dialogButton(t("room.leave.confirm")));
    await room.settled();

    expect(dialogButton(t("room.leave.leaving")).disabled).toBe(true);
    expect(dialogButton(t("room.leave.cancel")).disabled).toBe(false);
  });

  it("leaves the leave button of a viewer with no seat enabled while an action is out", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(pregameGame({}));
    await screen.findByRole("main");
    click(button(t("setup.join.free")));
    await room.settled();

    expect(button(t("setup.join.free")).disabled).toBe(true);
    expect(button(t("room.leave.button")).disabled).toBe(false);
    expect(button(t("setup.actions.copy")).disabled).toBe(false);
    click(button(t("room.leave.button")));
    await room.settled();
    expect(room.history.location.pathname).toBe("/");
  });
});

describe("an action in hand when the game is gone", () => {
  it("does not keep the viewer in the room", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(GUEST(), 3n);
    await screen.findByRole("main");
    click(button(t("setup.ready.mark")));
    await room.settled();
    await act(async () => {
      answer.release(50n);
      await settle();
    });
    expect(button(t("setup.ready.marking")).disabled).toBe(true);

    await room.deleted();
    expect(room.history.location.pathname).toBe("/");
  });
});

describe("the leave dialog", () => {
  const LAST = () =>
    pregameGame({ viewer: Seat.SEAT_1, leaveDeletesGame: true });

  async function open(room: Room, game: GameSnapshot = GUEST()) {
    await room.show(game);
    await screen.findByRole("main");
    click(pageButton(t("room.leave.button")));
  }

  it("says what leaving does by the latest snapshot, while it is open", async () => {
    const room = setup();
    await open(room);
    expect(within(dialog()).getByText(t("room.leave.pregame"))).toBeTruthy();
    expect(document.activeElement).toBe(dialogButton(t("room.leave.cancel")));

    await room.show(LAST());
    expect(
      within(dialog()).getByText(t("room.leave.pregameLast")),
    ).toBeTruthy();
    expect(within(dialog()).queryByText(t("room.leave.pregame"))).toBeNull();
  });

  it("calls LeaveGame on confirming, then closes and goes home", async () => {
    const room = setup();
    await open(room);
    click(dialogButton(t("room.leave.confirm")));
    await room.settled();

    expect(room.requests("LeaveGame")).toHaveLength(1);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
  });

  it("is closed by Cancel, calling nothing, with the focus back on Leave", async () => {
    const room = setup();
    await open(room);
    click(dialogButton(t("room.leave.cancel")));
    await room.settled();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.requests("LeaveGame")).toHaveLength(0);
    expect(room.history.location.pathname).toBe("/games/7");
    expect(document.activeElement).toBe(pageButton(t("room.leave.button")));
  });

  it("closes on a failure, with an error toast and the address unchanged", async () => {
    const room = setup({
      respond: () => {
        throw serverError(ErrorCode.NOT_SEATED);
      },
    });
    await open(room);
    click(dialogButton(t("room.leave.confirm")));
    await room.settled();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.NOT_SEATED"),
    );
    expect(room.history.location.pathname).toBe("/games/7");
  });
});

describe("the delete dialog", () => {
  it("asks, with the focus on keeping the game, and goes home once the call has deleted it", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByRole("main");
    click(pageButton(t("room.delete.button")));
    expect(room.requests("DeleteGame")).toHaveLength(0);
    expect(within(dialog()).getByText(t("room.delete.body"))).toBeTruthy();
    expect(document.activeElement).toBe(dialogButton(t("room.delete.cancel")));

    click(dialogButton(t("room.delete.confirm")));
    await room.settled();
    expect(room.requests("DeleteGame")).toHaveLength(1);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
  });
});

describe("a game deleted under the viewer", () => {
  it("goes home with one notice, by the last name held", async () => {
    const room = setup();
    await room.show(GUEST());
    await screen.findByRole("main");
    const renamed = GUEST();
    renamed.name = "Last name held";
    await room.show(renamed);
    await room.deleted();

    expect(room.history.location.pathname).toBe("/");
    expect(
      notices(t("notice.gameDeleted", { name: "Last name held" })),
    ).toHaveLength(1);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("raises no notice for the viewer's own delete, whichever answer comes first", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(HOST());
    await screen.findByRole("main");
    click(pageButton(t("room.delete.button")));
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    // The stream says deleted before the call is answered.
    await room.deleted();
    expect(room.history.location.pathname).toBe("/");
    await act(async () => {
      answer.release(0n);
      await settle();
    });
    expect(
      notices(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toHaveLength(0);
  });

  it("raises no notice for the viewer's own leave that deleted the game, the stream first", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond, leaveDeletes: true });
    await room.show(
      pregameGame({ viewer: Seat.SEAT_1, leaveDeletesGame: true }),
    );
    await screen.findByRole("main");
    click(pageButton(t("room.leave.button")));
    click(dialogButton(t("room.leave.confirm")));
    await room.settled();

    await room.deleted();
    await act(async () => {
      answer.release(0n);
      await settle();
    });
    expect(room.history.location.pathname).toBe("/");
    expect(
      notices(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toHaveLength(0);
  });

  it("raises a notice for a deleted game even after the viewer's own failed delete", async () => {
    let attempts = 0;
    const room = setup({
      respond: () => {
        attempts++;
        throw serverError(ErrorCode.INTERNAL);
      },
    });
    await room.show(HOST());
    await screen.findByRole("main");
    click(pageButton(t("room.delete.button")));
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();
    expect(attempts).toBe(1);

    await room.deleted();
    expect(
      notices(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toHaveLength(1);
  });
});
