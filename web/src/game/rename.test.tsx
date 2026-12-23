// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { RenameGameRequest } from "../gen/nommie/v1/game_service_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import {
  driveStreams,
  emptyLobby,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

interface Answer {
  readonly version: bigint;
}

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

/** The room of game 7 on the fake server; `respond` answers each rename. */
function setup(
  options: {
    respond?: () => Answer | Promise<Answer>;
    user?: User;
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
      renameGame: () => respond(),
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
    ...app,
    server,
    /** Sends a game on the open stream, as the next version or as `at`. */
    async show(game: GameSnapshot, at?: bigint) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version = at ?? version + 1n;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    requests: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/RenameGame"))
        .map((call) => call.message as RenameGameRequest),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");

const HOST = (name?: string) => {
  const game = pregameGame({ viewer: Seat.SEAT_1 });
  if (name !== undefined) game.name = name;
  return game;
};

const TILE = t("setup.actions.rename");

function tile(): HTMLButtonElement {
  const found = screen
    .getAllByRole<HTMLButtonElement>("button", { name: TILE })
    .find((each) => !each.closest("dialog"));
  if (!found) throw new Error("no rename tile");
  return found;
}
const maybeTile = () =>
  screen
    .queryAllByRole<HTMLButtonElement>("button", { name: TILE })
    .find((each) => !each.closest("dialog")) ?? null;

const dialog = () => screen.getByRole("dialog");
const maybeDialog = () => screen.queryByRole("dialog");
const field = () => within(dialog()).getByRole<HTMLInputElement>("textbox");
const dialogButton = (name: string) =>
  within(dialog()).getByRole<HTMLButtonElement>("button", { name });
/** Save, under whichever words it has: "Saving…" while the action is out. */
const save = () => {
  const found = [
    ...within(dialog()).getAllByRole<HTMLButtonElement>("button"),
  ].find((each) => each.type === "submit");
  if (!found) throw new Error("no Save button");
  return found;
};
const heading = () => screen.getByRole("heading", { level: 1 });

function type(text: string) {
  fireEvent.change(field(), { target: { value: text } });
}
function submit() {
  const form = field().closest("form");
  if (!form) throw new Error("no form");
  fireEvent.submit(form);
}

/** A room at version 3 with the dialog open. */
async function opened(options: Parameters<typeof setup>[0] = {}) {
  const room = setup(options);
  await room.show(HOST(), 3n);
  await screen.findByRole("main");
  fireEvent.click(tile());
  await room.settled();
  return room;
}

describe("the rename tile", () => {
  it.each([
    {
      name: "the host",
      user: aUser(),
      game: () => HOST(),
      shown: true,
    },
    {
      name: "a seated player who is not the host",
      user: aUser(),
      game: () =>
        pregameGame({
          seats: [SAM, KIM, null, null],
          hostUserId: 2,
          viewer: Seat.SEAT_1,
        }),
      shown: false,
    },
    {
      name: "a viewer with no seat",
      user: aUser(),
      game: () => pregameGame({}),
      shown: false,
    },
    {
      name: "an admin who is not the host",
      user: aUser({ admin: true }),
      game: () =>
        pregameGame({
          seats: [SAM, KIM, null, null],
          hostUserId: 2,
          viewer: Seat.SEAT_1,
        }),
      shown: false,
    },
    {
      name: "an admin with no seat",
      user: aUser({ admin: true }),
      game: () => pregameGame({}),
      shown: false,
    },
  ])("is shown to $name: $shown", async (c) => {
    const room = setup({ user: c.user });
    await room.show(c.game());
    await screen.findByText(t("setup.kicker"));
    expect(maybeTile() !== null).toBe(c.shown);
  });

  it("is among the quick actions", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByRole("heading", { name: t("setup.actions.title") });
    expect(tile()).toBeTruthy();
  });
});

describe("the rename dialog", () => {
  it("opens as a modal dialog with the focus in a field holding the name", async () => {
    const room = setup();
    await room.show(HOST("Friday night"));
    await screen.findByRole("main");
    fireEvent.click(tile());

    expect(
      screen.getByRole("dialog", { name: t("room.rename.title") }),
    ).toBeTruthy();
    expect(field().value).toBe("Friday night");
    expect(document.activeElement).toBe(field());
    expect(room.requests()).toHaveLength(0);
  });

  it("closes on Cancel, calling nothing, with the focus back on the tile", async () => {
    const room = await opened();
    fireEvent.click(dialogButton(t("room.rename.cancel")));
    await room.settled();

    expect(maybeDialog()).toBeNull();
    expect(document.activeElement).toBe(tile());
    expect(room.requests()).toHaveLength(0);
  });

  it("closes on Escape, calling nothing, with the focus back on the tile", async () => {
    const room = await opened();
    fireEvent.keyDown(dialog(), { key: "Escape" });
    await room.settled();

    expect(maybeDialog()).toBeNull();
    expect(document.activeElement).toBe(tile());
    expect(room.requests()).toHaveLength(0);
  });

  it("closes on a press on the backdrop, calling nothing, with the focus back on the tile", async () => {
    const room = await opened();
    fireEvent.click(dialog());
    await room.settled();

    expect(maybeDialog()).toBeNull();
    expect(document.activeElement).toBe(tile());
    expect(room.requests()).toHaveLength(0);
  });

  it("shows a helper line saying a blank name names the game after its host", async () => {
    await opened();
    expect(within(dialog()).getByText(t("room.rename.helper"))).toBeTruthy();
  });
});

describe("Save's enabled state", () => {
  it("is disabled while the text is the game's name", async () => {
    await opened();
    expect(save().disabled).toBe(true);
  });

  it("is disabled while the text, trimmed at its ends, is the game's name", async () => {
    await opened();
    type("  Sam’s game \t");
    expect(save().disabled).toBe(true);
  });

  it("is enabled for another name, and disabled again when it is put back", async () => {
    await opened();
    type("Friday");
    expect(save().disabled).toBe(false);
    type("Sam’s game");
    expect(save().disabled).toBe(true);
  });

  it("is enabled for a blank text", async () => {
    await opened();
    type("   ");
    expect(save().disabled).toBe(false);
    type("");
    expect(save().disabled).toBe(false);
  });

  it.each([
    { name: "40 letters", text: "a".repeat(40) },
    { name: "40 accented letters", text: "é".repeat(40) },
    { name: "40 characters of two code units each", text: "😀".repeat(40) },
    {
      name: "40 characters with spaces at the ends",
      text: ` ${"a".repeat(40)} `,
    },
  ])("is enabled for $name, and the field is not flagged", async (c) => {
    await opened();
    type(c.text);
    expect(save().disabled).toBe(false);
    expect(field().getAttribute("aria-invalid")).not.toBe("true");
    expect(within(dialog()).queryByText(t("room.rename.tooLong"))).toBeNull();
  });

  it.each([
    { name: "41 letters", text: "a".repeat(41) },
    { name: "41 accented letters", text: "é".repeat(41) },
    { name: "41 characters of two code units each", text: "😀".repeat(41) },
  ])("is disabled for $name, and the field is flagged", async (c) => {
    const room = await opened();
    type(c.text);
    expect(save().disabled).toBe(true);
    expect(field().getAttribute("aria-invalid")).toBe("true");

    const message = within(dialog()).getByText(t("room.rename.tooLong"));
    expect(message.id).not.toBe("");
    expect(field().getAttribute("aria-describedby")?.split(" ")).toContain(
      message.id,
    );

    submit();
    await room.settled();
    expect(room.requests()).toHaveLength(0);
  });
});

describe("saving", () => {
  it("sends RenameGame with the text as typed, the game's id and the latest version", async () => {
    const room = setup();
    await room.show(HOST(), 3n);
    await room.show(HOST(), 4n);
    await screen.findByRole("main");
    fireEvent.click(tile());
    type("  Friday  ");
    fireEvent.click(save());
    await room.settled();

    const calls = room.requests();
    expect(calls).toHaveLength(1);
    expect(calls[0]).toMatchObject({
      gameId: 7n,
      version: 4n,
      name: "  Friday  ",
    });
  });

  it("sends a blank text as typed", async () => {
    const room = await opened();
    type("  ");
    fireEvent.click(save());
    await room.settled();

    expect(room.requests()).toHaveLength(1);
    expect(room.requests()[0]?.name).toBe("  ");
  });

  it("sends once from Enter in the field, however often it is pressed", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    type("Friday");
    submit();
    submit();
    await room.settled();
    expect(room.requests()).toHaveLength(1);
    expect(room.requests()[0]?.name).toBe("Friday");
  });

  it("sends nothing from Enter while Save is disabled", async () => {
    const room = await opened();
    submit();
    await room.settled();
    expect(room.requests()).toHaveLength(0);
    expect(maybeDialog()).not.toBeNull();
  });

  it("while out, reads Saving…, disables both buttons and the tile, and cannot be dismissed", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    type("Friday");
    fireEvent.click(save());
    await room.settled();

    expect(room.requests()).toHaveLength(1);
    expect(save().textContent).toBe(t("room.rename.saving"));
    expect(save().disabled).toBe(true);
    expect(dialogButton(t("room.rename.cancel")).disabled).toBe(true);
    expect(tile().disabled).toBe(true);

    fireEvent.keyDown(dialog(), { key: "Escape" });
    fireEvent.click(dialog());
    fireEvent.click(dialogButton(t("room.rename.cancel")));
    await room.settled();
    expect(maybeDialog()).not.toBeNull();
    expect(room.requests()).toHaveLength(1);
  });

  it("after a success stays open until a snapshot at or past the answered version arrives, then closes onto the new name", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    expect(heading().textContent).toBe("Sam’s game");
    type("Friday");
    fireEvent.click(save());
    await room.settled();
    await act(async () => {
      answer.release(5n);
      await settle();
    });

    // Answered, but the stream has not yet shown the version.
    expect(maybeDialog()).not.toBeNull();
    expect(save().textContent).toBe(t("room.rename.saving"));
    expect(tile().disabled).toBe(true);
    expect(heading().textContent).toBe("Sam’s game");

    await room.show(HOST(), 4n);
    expect(maybeDialog()).not.toBeNull();
    expect(heading().textContent).toBe("Sam’s game");

    await room.show(HOST("Friday"), 5n);
    expect(maybeDialog()).toBeNull();
    expect(heading().textContent).toBe("Friday");
    expect(tile().disabled).toBe(false);
    expect(document.activeElement).toBe(tile());
    expect(room.requests()).toHaveLength(1);
  });

  it("after a success closes when the answered version was already held", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    type("Friday");
    fireEvent.click(save());
    await room.settled();
    await act(async () => {
      answer.release(3n);
      await settle();
    });

    expect(maybeDialog()).toBeNull();
    expect(tile().disabled).toBe(false);
    expect(document.activeElement).toBe(tile());
  });

  it("after a failure closes at once, with the error toast and the focus on the enabled tile", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    type("Friday");
    fireEvent.click(save());
    await room.settled();

    await act(async () => {
      answer.refuse(serverError(ErrorCode.VERSION_CONFLICT));
      await settle();
    });

    expect(maybeDialog()).toBeNull();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.VERSION_CONFLICT"),
    );
    expect(tile().disabled).toBe(false);
    expect(document.activeElement).toBe(tile());
    expect(heading().textContent).toBe("Sam’s game");
    expect(room.requests()).toHaveLength(1);
  });

  it("reopens with the game's name, not the text lost by a failure", async () => {
    const answer = gate();
    const room = await opened({ respond: answer.respond });
    type("Friday");
    fireEvent.click(save());
    await room.settled();
    await act(async () => {
      answer.refuse(serverError(ErrorCode.VERSION_CONFLICT));
      await settle();
    });

    fireEvent.click(tile());
    expect(field().value).toBe("Sam’s game");
  });
});

describe("the title", () => {
  it("shows the new name when the snapshot that carries it arrives, and not before", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByRole("main");
    expect(heading().textContent).toBe("Sam’s game");

    await room.show(HOST("Friday"));
    expect(heading().textContent).toBe("Friday");
  });
});

describe("the room actions' tile while another action is in hand", () => {
  it("is disabled while the ready action is out", async () => {
    const answer = gate();
    const games: GameStreams = driveStreams();
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
      game: {
        watchGame: games.handler,
        setReady: answer.respond,
        renameGame: () => ({ version: 0n }),
      },
      lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    });
    renderApp({ server, path: "/games/7" });
    await vi.waitFor(() => {
      expect(games.open()).toBe(1);
    });
    const game = HOST();
    game.version = 1n;
    await act(async () => {
      games.send({ message: { case: "snapshot", value: game } });
      await settle();
    });
    await screen.findByRole("main");
    expect(tile().disabled).toBe(false);

    fireEvent.click(
      screen.getByRole("button", { name: t("setup.ready.mark") }),
    );
    await act(async () => {
      await settle();
    });
    expect(tile().disabled).toBe(true);
  });
});
