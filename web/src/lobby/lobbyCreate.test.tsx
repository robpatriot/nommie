// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { CreateGameRequest } from "../gen/nommie/v1/game_service_pb";
import {
  driveStreams,
  type GameStreams,
  type LobbyStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const TRACE_ID = "fedcba9876543210fedcba9876543210";

interface Deferred {
  readonly promise: Promise<{ gameId: bigint }>;
  readonly resolve: (gameId: bigint) => void;
  readonly reject: (error: unknown) => void;
}

function deferred(): Deferred {
  let resolve: (gameId: bigint) => void = () => undefined;
  let reject: (error: unknown) => void = () => undefined;
  const promise = new Promise<{ gameId: bigint }>((res, rej) => {
    resolve = (gameId) => {
      res({ gameId });
    };
    reject = rej;
  });
  return { promise, resolve, reject };
}

type Answer = () => Promise<{ gameId: bigint }> | { gameId: bigint };

/** The lobby, empty, with a CreateGame answered by each `answers` in turn. */
async function setup(...answers: Answer[]) {
  const lobby: LobbyStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const games: GameStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      createGame: () => (answers.shift() ?? (() => ({ gameId: 42n })))(),
    },
    lobby: { watchLobby: lobby.handler, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({ server });
  await screen.findByRole("button", {
    name: t("header.account.menu", { name: "Ada" }),
  });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
    expect(lobby.open()).toBe(1);
  });
  await act(async () => {
    users.send({
      message: { case: "waitingGames", value: { gameIds: [], token: "w" } },
    });
    lobby.send({ message: { case: "lists", value: { token: "t" } } });
    await settle();
  });
  return {
    ...app,
    server,
    created: () =>
      server.received
        .filter((call) => call.procedure.endsWith("/CreateGame"))
        .map((call) => call.message as CreateGameRequest),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

const pageButton = () => {
  const found = screen
    .getAllByRole<HTMLButtonElement>("button", { name: t("lobby.create") })
    .find((each) => !each.closest("dialog"));
  if (!found) throw new Error("no Create game button on the page");
  return found;
};
const dialog = () =>
  screen.getByRole("dialog", { name: t("lobby.createDialog.title") });
const field = () =>
  within(dialog()).getByLabelText<HTMLInputElement>(
    t("lobby.createDialog.name"),
  );
const submit = () =>
  within(dialog()).getByRole<HTMLButtonElement>("button", {
    name: new RegExp(
      `^(${t("lobby.createDialog.create")}|${t("lobby.createDialog.creating")})$`,
    ),
  });
const cancel = () =>
  within(dialog()).getByRole<HTMLButtonElement>("button", {
    name: t("lobby.createDialog.cancel"),
  });
const open = () => {
  fireEvent.click(pageButton());
};
const type = (name: string) => {
  fireEvent.change(field(), { target: { value: name } });
};
const submitForm = () => {
  const form = field().form;
  if (!form) throw new Error("no form");
  fireEvent.submit(form);
};
const closed = () => screen.queryByRole("dialog") === null;

describe("the Create game dialog", () => {
  describe("submitting", () => {
    it("calls CreateGame once with the name exactly as typed", async () => {
      const s = await setup();
      open();
      type("  Friday  night ");
      submitForm();
      await s.settled();
      expect(s.created()).toHaveLength(1);
      expect(s.created()[0]?.name).toBe("  Friday  night ");
    });

    it("calls once, and cannot be dismissed, while the call is out, and then goes to the new game", async () => {
      const call = deferred();
      const s = await setup(() => call.promise);
      open();
      submitForm();
      await s.settled();
      expect(submit().disabled).toBe(true);
      expect(cancel().disabled).toBe(true);

      submitForm();
      fireEvent.keyDown(dialog(), { key: "Escape" });
      fireEvent.click(dialog());
      await s.settled();
      expect(closed()).toBe(false);
      expect(s.created()).toHaveLength(1);

      await act(async () => {
        call.resolve(9007199254740993n);
        await settle();
      });
      expect(s.history.location.pathname).toBe("/games/9007199254740993");
    });
  });

  describe("on a failure", () => {
    const refuse: Answer = () => {
      throw serverError(ErrorCode.INTERNAL, {}, TRACE_ID);
    };

    async function failed(next: Answer = () => ({ gameId: 42n })) {
      const s = await setup(refuse, next);
      open();
      type("Table");
      submitForm();
      await s.settled();
      return s;
    }

    it("keeps the dialog open with the name as typed, and shows the error inside it alone", async () => {
      await failed();
      expect(closed()).toBe(false);
      expect(field().value).toBe("Table");
      // The only alert on the page: no toast is raised too.
      const alert = screen.getByRole("alert");
      expect(dialog().contains(alert)).toBe(true);
      expect(alert.textContent).toContain(t("errors.INTERNAL"));
      expect(alert.textContent).toContain(TRACE_ID);
    });

    it("removes the error at the next submit, and succeeds", async () => {
      const call = deferred();
      const s = await failed(() => call.promise);
      expect(within(dialog()).queryByRole("alert")).toBeTruthy();

      submitForm();
      await s.settled();
      expect(within(dialog()).queryByRole("alert")).toBeNull();
      expect(s.created()).toHaveLength(2);

      await act(async () => {
        call.resolve(42n);
        await settle();
      });
      expect(s.history.location.pathname).toBe("/games/42");
    });

    it("shows nothing in the dialog for UNAUTHENTICATED, which the session handles", async () => {
      const s = await setup(() => {
        throw serverError(ErrorCode.UNAUTHENTICATED);
      });
      open();
      submitForm();
      await s.settled();
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      expect(screen.queryByRole("alert")).toBeNull();
    });
  });

  it("is empty, with no error, when opened again after a failure", async () => {
    const s = await setup(() => {
      throw serverError(ErrorCode.INTERNAL, {}, TRACE_ID);
    });
    open();
    type("Table");
    submitForm();
    await s.settled();
    expect(within(dialog()).queryByRole("alert")).toBeTruthy();

    fireEvent.click(cancel());
    await s.settled();
    expect(closed()).toBe(true);

    open();
    expect(field().value).toBe("");
    expect(within(dialog()).queryByRole("alert")).toBeNull();
  });
});
