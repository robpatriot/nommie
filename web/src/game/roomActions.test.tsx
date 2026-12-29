// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  AiDifficulty,
  Seat,
  type GameSnapshot,
} from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import controls from "../styles/controls.module.css";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { ai, biddingGame, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

afterEach(() => {
  vi.restoreAllMocks();
});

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
    path?: string;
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
  const app = renderApp({ server, path: options.path ?? "/games/7" });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  return {
    ...app,
    server,
    games,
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
const maybeButton = (name: string) =>
  screen.queryByRole<HTMLButtonElement>("button", { name });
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
  /** The button's words, then its words while the action is pending. */
  readonly labels: readonly string[];
  /** What the pressed button reads while the action is pending. */
  readonly pending?: string;
  /** The button shows an icon and no words: its label is its name alone. */
  readonly iconOnly?: boolean;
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
    labels: [t("setup.join.free")],
  },
  {
    name: "taking an AI player's seat",
    procedure: "TakeAISeat",
    game: () => pregameGame({ seats: [SAM, ai(), KIM, LEE] }),
    labels: [t("setup.join.ai")],
  },
  {
    name: "marking ready",
    procedure: "SetReady",
    game: () => GUEST(),
    labels: [t("setup.ready.mark"), t("setup.ready.marking")],
    pending: t("setup.ready.marking"),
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
    labels: [t("setup.ready.unmark"), t("setup.ready.unmarking")],
    pending: t("setup.ready.unmarking"),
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
    labels: [t("setup.start.button"), t("setup.start.starting")],
    pending: t("setup.start.starting"),
  },
  {
    name: "adding an AI player",
    procedure: "AddAI",
    game: () => HOST(),
    labels: [t("setup.ai.add")],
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
    labels: [t("setup.ai.remove", { n: 2 })],
    iconOnly: true,
    carries: { seat: Seat.SEAT_2 },
  },
  {
    name: "removing a player",
    procedure: "RemovePlayer",
    game: () =>
      pregameGame({ seats: [SAM, KIM, null, null], viewer: Seat.SEAT_1 }),
    labels: [t("setup.seats.remove", { name: "Kim" })],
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
    labels: [t("room.seatBack.button")],
  },
  {
    name: "leaving",
    procedure: "LeaveGame",
    game: () => GUEST(),
    labels: [t("room.leave.confirm"), t("room.leave.leaving")],
    pending: t("room.leave.leaving"),
    dialog: true,
  },
  {
    name: "deleting",
    procedure: "DeleteGame",
    game: () => HOST(),
    labels: [t("room.delete.confirm"), t("room.delete.deleting")],
    pending: t("room.delete.deleting"),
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
    click(dialogButton(scenario.labels[0] ?? ""));
    return;
  }
  click(button(scenario.labels[0] ?? ""));
}

/** The button that was pressed, under whichever words it now has. */
function pressed(scenario: Scenario): HTMLButtonElement {
  for (const label of scenario.labels) {
    const scope = scenario.dialog ? within(dialog()) : screen;
    const found = scope.queryByRole<HTMLButtonElement>("button", {
      name: label,
    });
    if (found) return found;
  }
  throw new Error(`no button for ${scenario.name}`);
}

describe("every action of the room", () => {
  describe.each(SCENARIOS)("$name", (scenario) => {
    it("carries the game's id and the version of the latest snapshot", async () => {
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
    });

    it("sends one call for repeated presses, and disables the button while it is out", async () => {
      const answer = gate();
      const room = setup({ respond: answer.respond });
      await room.show(scenario.game());
      await screen.findByRole("main");
      press(scenario);
      await room.settled();
      expect(pressed(scenario).disabled).toBe(true);

      click(pressed(scenario));
      click(pressed(scenario));
      await room.settled();
      expect(room.requests(scenario.procedure)).toHaveLength(1);
    });

    it("keeps its words while pending, except where it says it is working", async () => {
      const answer = gate();
      const room = setup({ respond: answer.respond });
      await room.show(scenario.game());
      await screen.findByRole("main");
      press(scenario);
      await room.settled();

      // Finding an icon's button by its name is the check of its words.
      expect(pressed(scenario).textContent).toBe(
        scenario.iconOnly ? "" : (scenario.pending ?? scenario.labels[0]),
      );
    });

    it("shows no toast for a call that succeeds", async () => {
      const room = setup();
      await room.show(scenario.game());
      await screen.findByRole("main");
      press(scenario);
      await room.settled();

      expect(screen.queryByRole("alert")).toBeNull();
      expect(maybeButton(t("toast.dismiss"))).toBeNull();
    });

    it("ends at once on a failure, with an error toast, and is not sent again", async () => {
      const answer = gate();
      const room = setup({ respond: answer.respond });
      await room.show(scenario.game());
      await screen.findByRole("main");
      press(scenario);
      await room.settled();

      await act(async () => {
        answer.refuse(serverError(ErrorCode.VERSION_CONFLICT));
        await settle();
      });
      const alert = screen.getByRole("alert");
      expect(alert.textContent).toContain(t("errors.VERSION_CONFLICT"));
      if (scenario.dialog) {
        expect(screen.queryByRole("dialog")).toBeNull();
        expect(room.history.location.pathname).toBe("/games/7");
      }
      await act(() => room.clock.advance(60_000));
      expect(room.requests(scenario.procedure)).toHaveLength(1);
      expect(room.history.location.pathname).toBe("/games/7");
    });

    it("shows no toast for a failure that signs the person out", async () => {
      const answer = gate();
      const room = setup({ respond: answer.respond });
      await room.show(scenario.game());
      await screen.findByRole("main");
      press(scenario);
      await room.settled();

      await act(async () => {
        answer.refuse(serverError(ErrorCode.UNAUTHENTICATED));
        await settle();
      });
      expect(screen.queryByRole("alert")).toBeNull();
    });
  });

  describe.each(SCENARIOS.filter((each) => !each.dialog))(
    "$name, once it succeeded",
    (scenario) => {
      it("stays disabled until the page holds the version the call answered", async () => {
        const answer = gate();
        const room = setup({ respond: answer.respond });
        await room.show(scenario.game(), 3n);
        await screen.findByRole("main");
        press(scenario);
        await room.settled();
        await act(async () => {
          answer.release(5n);
          await settle();
        });
        expect(pressed(scenario).disabled).toBe(true);

        await room.show(scenario.game(), 4n);
        expect(pressed(scenario).disabled).toBe(true);

        await room.show(scenario.game(), 5n);
        expect(pressed(scenario).disabled).toBe(false);
        expect(room.requests(scenario.procedure)).toHaveLength(1);
      });

      it("ends when a later version than the answer arrives", async () => {
        const answer = gate();
        const room = setup({ respond: answer.respond });
        await room.show(scenario.game(), 3n);
        await screen.findByRole("main");
        press(scenario);
        await room.settled();
        await act(async () => {
          answer.release(4n);
          await settle();
        });
        expect(pressed(scenario).disabled).toBe(true);

        await room.show(scenario.game(), 9n);
        expect(pressed(scenario).disabled).toBe(false);
      });

      it("ends when the answer's version was already held", async () => {
        const answer = gate();
        const room = setup({ respond: answer.respond });
        await room.show(scenario.game(), 3n);
        await screen.findByRole("main");
        press(scenario);
        await room.settled();
        await act(async () => {
          answer.release(3n);
          await settle();
        });
        expect(pressed(scenario).disabled).toBe(false);
      });
    },
  );
});

describe("one action at a time", () => {
  /** A table with a free seat, an AI player and another human, ready to play. */
  const BUSY = () =>
    pregameGame({
      seats: [SAM, ai(), KIM, null],
      ready: [Seat.SEAT_1, Seat.SEAT_3],
      viewer: Seat.SEAT_1,
    });

  const STARTERS = [
    ["ready", () => t("setup.ready.unmark")],
    ["add AI", () => t("setup.ai.add")],
    ["remove AI", () => t("setup.ai.remove", { n: 2 })],
    ["remove player", () => t("setup.seats.remove", { name: "Kim" })],
  ] as const;

  it.each(STARTERS)(
    "disables every other room button while %s is out, and the copy button not",
    async (_name, starter) => {
      const answer = gate();
      const room = setup({ respond: answer.respond });
      await room.show(BUSY());
      await screen.findByRole("main");
      // The pressed button may read differently while pending.
      const others = STARTERS.map(([, name]) => name()).filter(
        (name) => name !== starter(),
      );
      click(button(starter()));
      await room.settled();

      for (const name of others) {
        expect(button(name).disabled, name).toBe(true);
      }
      expect(button(t("room.leave.button")).disabled).toBe(true);
      expect(button(t("room.delete.button")).disabled).toBe(true);
      expect(button(t("setup.actions.copy")).disabled).toBe(false);

      // Presses on the disabled buttons send nothing and open nothing.
      click(button(t("room.leave.button")));
      click(button(t("room.delete.button")));
      click(button(t("setup.ai.add")));
      expect(screen.queryByRole("dialog")).toBeNull();
      await room.settled();
      expect(
        room.server.received.filter(
          (call) => !/\/(GetMe|WatchUser|WatchGame)$/.test(call.procedure),
        ),
      ).toHaveLength(1);
    },
  );

  it("disables the start button while another action is out", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(
      pregameGame({
        seats: [SAM, KIM, ai(), ai()],
        ready: [Seat.SEAT_1, Seat.SEAT_2],
        viewer: Seat.SEAT_1,
      }),
    );
    await screen.findByRole("main");
    expect(button(t("setup.start.button")).disabled).toBe(false);

    click(button(t("setup.ready.unmark")));
    await room.settled();
    expect(button(t("setup.start.button")).disabled).toBe(true);
  });

  it("sends one SetReady for three quick presses of the ready button", async () => {
    const answer = gate();
    const room = setup({ respond: answer.respond });
    await room.show(GUEST());
    await screen.findByRole("main");

    const mark = button(t("setup.ready.mark"));
    fireEvent.click(mark);
    fireEvent.click(mark);
    fireEvent.click(mark);
    await room.settled();
    expect(room.requests("SetReady")).toHaveLength(1);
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

  it("is not sent again after the call failed, however long the clock runs", async () => {
    let calls = 0;
    const room = setup({
      respond: () => {
        calls++;
        throw serverError(ErrorCode.INTERNAL);
      },
    });
    await room.show(GUEST());
    await screen.findByRole("main");
    click(button(t("setup.ready.mark")));
    await room.settled();
    await act(() => room.clock.advance(120_000));
    expect(calls).toBe(1);
    expect(button(t("setup.ready.mark")).disabled).toBe(false);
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

  it("is a modal dialog titled for leaving, with the focus on its cancel button", async () => {
    const showModal = vi.spyOn(HTMLDialogElement.prototype, "showModal");
    const room = setup();
    await open(room);

    expect(showModal).toHaveBeenCalled();
    expect(
      screen.getByRole("dialog", { name: t("room.leave.title") }),
    ).toBeTruthy();
    expect(document.activeElement).toBe(dialogButton(t("room.leave.cancel")));
    expect(dialogButton(t("room.leave.confirm"))).toBeTruthy();
  });

  it.each([
    [
      "the seat is freed, in a game with other humans",
      () => GUEST(),
      "pregame",
    ],
    ["the game is deleted, for the last human", LAST, "pregameLast"],
  ] as const)("says, before the start, that %s", async (_n, game, body) => {
    const room = setup();
    await open(room, game());
    expect(within(dialog()).getByText(t(`room.leave.${body}`))).toBeTruthy();
  });

  it("follows the latest snapshot while it is open", async () => {
    const room = setup();
    await open(room);
    expect(within(dialog()).getByText(t("room.leave.pregame"))).toBeTruthy();
    // The class only the danger look carries: the first its name stands for.
    const danger = (controls.danger ?? "").split(" ")[0] ?? "";
    expect(danger).not.toBe("");
    const confirm = () => dialogButton(t("room.leave.confirm"));
    expect(confirm().classList.contains(danger)).toBe(false);

    await room.show(
      pregameGame({
        seats: [SAM, null, null, null],
        hostUserId: 1,
        viewer: Seat.SEAT_1,
        leaveDeletesGame: true,
      }),
    );
    expect(
      within(dialog()).getByText(t("room.leave.pregameLast")),
    ).toBeTruthy();
    expect(within(dialog()).queryByText(t("room.leave.pregame"))).toBeNull();
    expect(confirm().classList.contains(danger)).toBe(true);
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

  const CLOSERS = [
    [
      "Cancel",
      () => {
        click(dialogButton(t("room.leave.cancel")));
      },
    ],
    [
      "Escape",
      () => {
        fireEvent.keyDown(dialog(), { key: "Escape" });
      },
    ],
    [
      "a press on the backdrop",
      () => {
        click(dialog());
      },
    ],
  ] as const;

  it.each(CLOSERS)(
    "is closed by %s, calling nothing, with the focus back on Leave",
    async (_name, close) => {
      const room = setup();
      await open(room);
      close();
      await room.settled();

      expect(screen.queryByRole("dialog")).toBeNull();
      expect(room.requests("LeaveGame")).toHaveLength(0);
      expect(room.history.location.pathname).toBe("/games/7");
      expect(document.activeElement).toBe(pageButton(t("room.leave.button")));
    },
  );

  it("is not closed by a press inside it", async () => {
    const room = setup();
    await open(room);
    click(screen.getByRole("heading", { name: t("room.leave.title") }));
    expect(screen.queryByRole("dialog")).not.toBeNull();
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
  async function open(room: Room) {
    await room.show(HOST());
    await screen.findByRole("main");
    click(pageButton(t("room.delete.button")));
  }

  it("is a modal dialog with its title, body and buttons, and the focus on keeping the game", async () => {
    const showModal = vi.spyOn(HTMLDialogElement.prototype, "showModal");
    const room = setup();
    await open(room);

    expect(showModal).toHaveBeenCalled();
    expect(
      screen.getByRole("dialog", { name: t("room.delete.title") }),
    ).toBeTruthy();
    expect(within(dialog()).getByText(t("room.delete.body"))).toBeTruthy();
    expect(dialogButton(t("room.delete.confirm"))).toBeTruthy();
    expect(document.activeElement).toBe(dialogButton(t("room.delete.cancel")));
  });

  it("calls DeleteGame on confirming, then closes and goes home", async () => {
    const room = setup();
    await open(room);
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    expect(room.requests("DeleteGame")).toHaveLength(1);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(room.history.location.pathname).toBe("/");
  });

  it.each([
    [
      "Cancel",
      () => {
        click(dialogButton(t("room.delete.cancel")));
      },
    ],
    [
      "Escape",
      () => {
        fireEvent.keyDown(dialog(), { key: "Escape" });
      },
    ],
    [
      "a press on the backdrop",
      () => {
        click(dialog());
      },
    ],
  ] as const)(
    "is closed by %s, calling nothing, with the focus back on Delete",
    async (_name, close) => {
      const room = setup();
      await open(room);
      close();
      await room.settled();

      expect(screen.queryByRole("dialog")).toBeNull();
      expect(room.requests("DeleteGame")).toHaveLength(0);
      expect(room.history.location.pathname).toBe("/games/7");
      expect(document.activeElement).toBe(pageButton(t("room.delete.button")));
    },
  );

  it("closes on a failure, with an error toast and the address unchanged", async () => {
    const room = setup({
      respond: () => {
        throw serverError(ErrorCode.NOT_HOST);
      },
    });
    await open(room);
    click(dialogButton(t("room.delete.confirm")));
    await room.settled();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.NOT_HOST"),
    );
    expect(room.history.location.pathname).toBe("/games/7");
  });
});

describe("a game deleted under the viewer", () => {
  it.each([
    ["in its pregame", () => GUEST()],
    ["on the table", () => biddingGame({ viewer: Seat.SEAT_1 })],
  ])("goes home with a notice naming the game, %s", async (_n, game) => {
    const room = setup();
    await room.show(game());
    await screen.findByRole("main");
    const renamed = game();
    renamed.name = "Last name held";
    await room.show(renamed);
    await room.deleted();

    expect(room.history.location.pathname).toBe("/");
    expect(
      notices(t("notice.gameDeleted", { name: "Last name held" })),
    ).toHaveLength(1);
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("raises the notice once, though the room mounted twice", async () => {
    const room = setup();
    await room.show(GUEST());
    await screen.findByRole("main");
    await room.deleted();
    await room.settled();

    expect(
      screen.queryAllByText(t("notice.gameDeleted", { name: "Sam’s game" })),
    ).toHaveLength(1);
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

  it("still says a game that never existed is not found, with no notice", async () => {
    const room = setup({ path: "/games/9" });
    await vi.waitFor(() => {
      expect(room.games.open()).toBe(1);
    });
    await act(async () => {
      room.games.fail(serverError(ErrorCode.GAME_NOT_FOUND));
      await settle();
    });

    await screen.findByText(t("game.notFound.body"));
    expect(room.history.location.pathname).toBe("/games/9");
    expect(screen.queryAllByRole("status")).toHaveLength(0);
  });
});
