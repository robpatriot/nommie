// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

afterEach(() => {
  vi.restoreAllMocks();
});

interface Answer {
  /** Accepts the call, as of the version given. */
  readonly accept: (version: bigint) => void;
  readonly refuse: () => void;
}

/** The room of game 7; each action waits for the test to answer it. */
function setup() {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const calls: Answer[] = [];
  const held = () =>
    new Promise<{ version: bigint }>((resolve, reject) => {
      calls.push({
        accept: (version) => {
          resolve({ version });
        },
        refuse: () => {
          reject(serverError(ErrorCode.GAME_NOT_FOUND));
        },
      });
    });
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      joinGame: held,
      takeAISeat: held,
      setReady: held,
      addAI: held,
      changeAI: held,
      removeAI: held,
      removePlayer: held,
      renameGame: held,
      deleteGame: () => held().then(() => ({})),
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  const opened = () =>
    vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
  const show = async (game: GameSnapshot) => {
    await opened();
    version++;
    game.version = version;
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game } });
      await settle();
    });
  };
  const pending = async () => {
    await act(async () => {
      await settle();
    });
    const call = calls.at(-1);
    if (!call) throw new Error("no call is waiting");
    return call;
  };
  return {
    ...app,
    show,
    /** Accepts the last call and shows the game it leads to. */
    async done(game: GameSnapshot) {
      const call = await pending();
      await act(async () => {
        call.accept(version + 1n);
        await settle();
      });
      await show(game);
    },
    async refused() {
      const call = await pending();
      await act(async () => {
        call.refuse();
        await settle();
      });
    },
  };
}

const heading = () =>
  screen.getByRole("heading", { level: 1, name: "Sam’s game" });
const button = (name: string) =>
  screen.getByRole<HTMLButtonElement>("button", { name });

/** Uses a button from the keyboard: it has the focus and is pressed. */
function use(element: HTMLElement) {
  act(() => {
    element.focus();
  });
  expect(document.activeElement).toBe(element);
  fireEvent.click(element);
}

/**
 * A browser takes the focus from a button that becomes disabled; jsdom
 * leaves it there, and will not blur a disabled button, so this enables it
 * for the length of the blur.
 */
function loseToDisabled(element: HTMLButtonElement) {
  expect(element.disabled).toBe(true);
  expect(document.activeElement).toBe(element);
  act(() => {
    element.disabled = false;
    element.blur();
    element.disabled = true;
  });
  expect(document.activeElement).toBe(document.body);
}

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");
const BOT = () => ai(undefined, { displayName: "Bruno" });
const BOT2 = () => ai(undefined, { displayName: "Dario" });

const host = (seats: Parameters<typeof pregameGame>[0] = {}): GameSnapshot =>
  pregameGame({ viewer: Seat.SEAT_1, ...seats });

describe("arriving in the setup room (criterion 20)", () => {
  it("gives the game's name the focus, without scrolling, and it is no tab stop", async () => {
    const focus = vi.spyOn(HTMLElement.prototype, "focus");
    const room = setup();
    await room.show(host());

    expect(document.activeElement).toBe(heading());
    expect(heading().tabIndex).toBe(-1);
    const calls = focus.mock.calls.filter(
      (_, i) => focus.mock.contexts[i] === heading(),
    );
    expect(calls.length).toBeGreaterThan(0);
    for (const [options] of calls) {
      expect(options).toEqual({ preventScroll: true });
    }
  });

  it("leaves focus the person has put elsewhere (21)", async () => {
    const room = setup();
    const account = await screen.findByRole("button", {
      name: t("header.account.menu", { name: "Ada" }),
    });
    act(() => {
      account.focus();
    });
    await room.show(host());

    expect(heading()).toBeTruthy();
    expect(document.activeElement).toBe(account);
  });
});

describe("after a room action (criterion 19)", () => {
  it("gives the control used the focus again when it is still there", async () => {
    const room = setup();
    await room.show(host());
    const ready = button(t("setup.ready.mark"));
    use(ready);
    loseToDisabled(ready);

    await room.done(host({ ready: [Seat.SEAT_1] }));

    expect(document.activeElement).toBe(button(t("setup.ready.unmark")));
  });

  it("gives it back when the action is refused", async () => {
    const room = setup();
    await room.show(host());
    const ready = button(t("setup.ready.mark"));
    use(ready);
    loseToDisabled(ready);

    await room.refused();

    expect(ready.disabled).toBe(false);
    expect(document.activeElement).toBe(ready);
  });

  it("stays on Add AI player while seats are free", async () => {
    const room = setup();
    await room.show(host());
    const add = button(t("setup.ai.add"));
    use(add);
    loseToDisabled(add);

    await room.done(host({ seats: [SAM, BOT(), null, null] }));

    expect(document.activeElement).toBe(button(t("setup.ai.add")));
  });

  it("goes to the game's name after the last free seat is filled", async () => {
    const room = setup();
    await room.show(host({ seats: [SAM, KIM, BOT(), null] }));
    const add = button(t("setup.ai.add"));
    use(add);
    loseToDisabled(add);

    await room.done(host({ seats: [SAM, KIM, BOT(), BOT2()] }));

    expect(button(t("setup.ai.add")).disabled).toBe(true);
    expect(document.activeElement).toBe(heading());
  });

  it("goes to the game's name after an AI player is removed", async () => {
    const room = setup();
    await room.show(host({ seats: [SAM, BOT(), BOT2(), null] }));
    const remove = button(t("setup.ai.remove", { n: 2 }));
    use(remove);
    loseToDisabled(remove);

    await room.done(host({ seats: [SAM, null, BOT2(), null] }));

    expect(document.activeElement).toBe(heading());
  });

  it("goes to the game's name after a free seat is taken", async () => {
    const room = setup();
    await room.show(
      pregameGame({ seats: [KIM, null, null, null], hostUserId: 2 }),
    );
    const take = button(t("setup.join.free"));
    use(take);
    loseToDisabled(take);

    await room.done(
      pregameGame({
        seats: [KIM, SAM, null, null],
        hostUserId: 2,
        viewer: Seat.SEAT_2,
      }),
    );

    expect(document.activeElement).toBe(heading());
  });

  it("gives an AI seat's menu the focus again after a change of player", async () => {
    const room = setup();
    await room.show(host({ seats: [SAM, BOT(), null, null] }));
    const menu = screen.getByRole<HTMLSelectElement>("combobox", {
      name: t("setup.ai.player.label", { n: 2 }),
    });
    act(() => {
      menu.focus();
    });
    fireEvent.change(menu, { target: { value: "random" } });
    expect(menu.disabled).toBe(true);
    // As for a button: a browser takes the focus from a disabled control.
    act(() => {
      menu.disabled = false;
      menu.blur();
      menu.disabled = true;
    });
    expect(document.activeElement).toBe(document.body);

    await room.done(
      host({
        seats: [SAM, ai(undefined, { personality: "random" }), null, null],
      }),
    );

    expect(document.activeElement).toBe(
      screen.getByRole("combobox", {
        name: t("setup.ai.player.label", { n: 2 }),
      }),
    );
  });

  it("gives Rename game the focus after its dialog's action ends", async () => {
    const room = setup();
    await room.show(host());
    const tile = () => button(t("setup.actions.rename"));
    use(tile());
    const dialog = screen.getByRole("dialog", { name: t("room.rename.title") });
    const field = within(dialog).getByLabelText(t("room.rename.name"));
    fireEvent.change(field, { target: { value: "New name" } });
    fireEvent.click(
      within(dialog).getByRole("button", { name: t("room.rename.save") }),
    );

    const renamed = host();
    renamed.name = "New name";
    await room.done(renamed);

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(tile());
  });

  it("gives Delete game the focus when deleting is refused", async () => {
    const room = setup();
    await room.show(host());
    const tile = () => button(t("room.delete.button"));
    use(tile());
    const dialog = screen.getByRole("dialog", { name: t("room.delete.title") });
    const confirm = within(dialog).getByRole<HTMLButtonElement>("button", {
      name: t("room.delete.confirm"),
    });
    act(() => {
      confirm.focus();
    });
    fireEvent.click(confirm);

    await room.refused();

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(tile());
  });

  it("gives Delete game the focus when its dialog was cancelled before the refusal", async () => {
    const room = setup();
    await room.show(host());
    const tile = () => button(t("room.delete.button"));
    use(tile());
    const dialog = screen.getByRole("dialog", { name: t("room.delete.title") });
    const confirm = within(dialog).getByRole<HTMLButtonElement>("button", {
      name: t("room.delete.confirm"),
    });
    use(confirm);
    const cancel = within(dialog).getByRole("button", {
      name: t("room.delete.cancel"),
    });
    use(cancel);

    // Closed with the action still in hand: the opener cannot take the focus.
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(tile().disabled).toBe(true);
    if (document.activeElement === tile()) loseToDisabled(tile());
    expect(document.activeElement).toBe(document.body);

    await room.refused();

    expect(tile().disabled).toBe(false);
    expect(document.activeElement).toBe(tile());
  });

  it("moves nothing when no control in the room has had the focus", async () => {
    const room = setup();
    await room.show(host());
    // The person has left the heading, and presses by pointer in a browser
    // that gives a button no focus.
    act(() => {
      heading().blur();
    });
    fireEvent.click(button(t("setup.ready.mark")));

    await room.done(host({ ready: [Seat.SEAT_1] }));

    expect(button(t("setup.ready.unmark")).disabled).toBe(false);
    expect(document.activeElement).toBe(document.body);
  });

  it("leaves focus put on another control during the action (21)", async () => {
    const room = setup();
    await room.show(host());
    const ready = button(t("setup.ready.mark"));
    use(ready);
    loseToDisabled(ready);
    const invite = button(t("setup.actions.copy"));
    act(() => {
      invite.focus();
    });

    await room.done(host({ ready: [Seat.SEAT_1] }));

    expect(document.activeElement).toBe(invite);
  });

  it("leaves focus put outside the room during the action (21)", async () => {
    const room = setup();
    await room.show(host());
    const ready = button(t("setup.ready.mark"));
    use(ready);
    loseToDisabled(ready);
    const account = button(t("header.account.menu", { name: "Ada" }));
    act(() => {
      account.focus();
    });

    await room.done(host({ ready: [Seat.SEAT_1] }));

    expect(document.activeElement).toBe(account);
  });
});
