// @vitest-environment jsdom
import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { CreateGameRequest } from "../gen/nommie/v1/game_service_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

interface Answer {
  readonly gameId: bigint;
  readonly version: bigint;
}

function setup(createGame: () => Answer | Promise<Answer>) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser({ displayName: "Grace" }) }),
      watchUser: users.handler,
    },
    game: { watchGame: games.handler, createGame },
  });
  const app = renderApp({ server, path: "/" });
  return {
    ...app,
    server,
    creates: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/CreateGame"))
        .map((call) => call.message as CreateGameRequest),
  };
}

const field = () =>
  screen.getByRole<HTMLInputElement>("textbox", {
    name: t("home.newGame.name"),
  });
const create = () =>
  screen.getByRole<HTMLButtonElement>("button", {
    name: t("home.newGame.create"),
  });

async function ready() {
  await screen.findByText(t("home.welcome", { name: "Grace" }));
}

async function settled() {
  await act(async () => {
    await settle();
  });
}

describe("the new game form", () => {
  it("is under the welcome line, titled, with a labelled field and a create button", async () => {
    setup(() => ({ gameId: 42n, version: 1n }));
    await ready();

    const welcome = screen.getByText(t("home.welcome", { name: "Grace" }));
    const title = screen.getByRole("heading", {
      name: t("home.newGame.title"),
    });
    expect(
      welcome.compareDocumentPosition(title) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(field().form).not.toBeNull();
    expect(create().form).toBe(field().form);
    const form = field().form;
    expect(
      title.compareDocumentPosition(form as Node) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("calls CreateGame once with the name as typed, and opens the game it made", async () => {
    const room = setup(() => ({ gameId: 42n, version: 1n }));
    await ready();

    fireEvent.change(field(), { target: { value: "  Friday night  " } });
    fireEvent.click(create());
    await settled();

    expect(room.creates()).toHaveLength(1);
    expect(room.creates()[0]?.name).toBe("  Friday night  ");
    expect(room.history.location.pathname).toBe("/games/42");
  });

  it("sends an empty name as empty", async () => {
    const room = setup(() => ({ gameId: 9n, version: 1n }));
    await ready();

    fireEvent.click(create());
    await settled();

    expect(room.creates()).toHaveLength(1);
    expect(room.creates()[0]?.name).toBe("");
    expect(room.history.location.pathname).toBe("/games/9");
  });

  it("sends a long name as typed, applying no rule of its own", async () => {
    const room = setup(() => ({ gameId: 9n, version: 1n }));
    await ready();

    const long = "x".repeat(80);
    fireEvent.change(field(), { target: { value: long } });
    fireEvent.click(create());
    await settled();

    expect(room.creates()[0]?.name).toBe(long);
  });

  it("disables the button and says it is creating while the call is out, and sends nothing for a second submit", async () => {
    let release: (answer: Answer) => void = () => undefined;
    const pending = new Promise<Answer>((resolve) => {
      release = resolve;
    });
    const room = setup(() => pending);
    await ready();

    fireEvent.change(field(), { target: { value: "One" } });
    fireEvent.click(create());
    await settled();

    const busy = screen.getByRole<HTMLButtonElement>("button", {
      name: t("home.newGame.creating"),
    });
    expect(busy.disabled).toBe(true);
    expect(busy.form).not.toBeNull();
    fireEvent.submit(busy.form as HTMLFormElement);
    fireEvent.click(busy);
    await settled();
    expect(room.creates()).toHaveLength(1);

    await act(async () => {
      release({ gameId: 3n, version: 1n });
      await settle();
    });
    expect(room.creates()).toHaveLength(1);
    expect(room.history.location.pathname).toBe("/games/3");
  });

  it("shows an error toast when the call fails, and keeps the page, the text and the button", async () => {
    const room = setup(() => {
      throw serverError(ErrorCode.VALIDATION_ERROR);
    });
    await ready();

    fireEvent.change(field(), { target: { value: "Too long, perhaps" } });
    fireEvent.click(create());
    await settled();

    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain(t("errors.VALIDATION_ERROR"));
    expect(room.history.location.pathname).toBe("/");
    expect(field().value).toBe("Too long, perhaps");
    expect(create().disabled).toBe(false);
    expect(room.creates()).toHaveLength(1);

    // And it can be tried again.
    fireEvent.click(create());
    await settled();
    expect(room.creates()).toHaveLength(2);
  });
});
