// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type {
  AdminUser,
  GrantAdminRequest,
  RevokeAdminRequest,
} from "../gen/nommie/v1/admin_pb";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAdminUser } from "../test/admin";
import { settle } from "../test/fakeClock";
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const ME = anAdminUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = anAdminUser({ id: 2n, displayName: "Kim" });
const LEE = anAdminUser({
  id: 3n,
  displayName: "Lee",
  admin: true,
  email: "lee@example.test",
});
const SAM = anAdminUser({
  id: 4n,
  displayName: "Sam",
  email: "sam@example.test",
});
const EVERYONE = [ME, KIM, LEE, SAM];

type Answer = () => { user: AdminUser } | Promise<{ user: AdminUser }>;

function setup() {
  const users: UserStreams = driveStreams();
  const answers: {
    searchUsers: (
      query: string,
    ) => { users: AdminUser[] } | Promise<{ users: AdminUser[] }>;
    grantAdmin: Answer;
    revokeAdmin: Answer;
  } = {
    searchUsers: () => ({ users: EVERYONE }),
    grantAdmin: () => ({
      user: anAdminUser({ id: 2n, displayName: "Kim", admin: true }),
    }),
    revokeAdmin: () => ({
      user: anAdminUser({
        id: 3n,
        displayName: "Lee",
        admin: false,
        email: "lee@example.test",
      }),
    }),
  };
  const server = createFakeServer({
    user: {
      getMe: () => ({
        user: aUser({ id: 1n, displayName: "Ada", admin: true }),
      }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: {
      searchUsers: (request) =>
        Promise.resolve(answers.searchUsers(request.query)),
      grantAdmin: () => answers.grantAdmin(),
      revokeAdmin: () => answers.revokeAdmin(),
    },
  });
  const app = renderApp({ server, path: "/admin/users" });
  return {
    ...app,
    server,
    answers,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w" },
          },
        });
        await settle();
      });
      await screen.findByRole("article", { name: "Kim" });
    },
    async account(isAdmin: boolean) {
      await act(async () => {
        users.send({
          message: {
            case: "account",
            value: {
              user: { id: 1n, displayName: "Ada", admin: isAdmin },
              settings: someSettings(),
            },
          },
        });
        await settle();
      });
    },
    async advance(ms: number) {
      await act(async () => {
        await app.clock.advance(ms);
      });
    },
    async flush() {
      await act(async () => {
        await settle();
      });
    },
    calls: (method: string) =>
      server.received.filter((call) => call.procedure.endsWith(`/${method}`)),
  };
}

type Setup = ReturnType<typeof setup>;

const GRANT = t("admin.grant.button");
const REVOKE = t("admin.revoke.button");
const rowButton = (name: string, label: string) =>
  within(screen.getByRole("article", { name })).getByRole<HTMLButtonElement>(
    "button",
    { name: label },
  );
const dialog = () => screen.getByRole("dialog");
const noDialog = () => screen.queryByRole("dialog") === null;
const inDialog = (label: string) =>
  within(dialog()).getByRole<HTMLButtonElement>("button", { name: label });
const cancel = () => inDialog(t("admin.cancel"));
const box = () =>
  screen.getByRole<HTMLInputElement>("searchbox", {
    name: t("admin.users.search"),
  });
const rowNames = () =>
  screen
    .queryAllByRole("heading", { level: 2 })
    .map((each) => each.textContent);
/** Every grant and revoke button of the list, whatever the dialog hides. */
const listButtons = () =>
  [...document.querySelectorAll<HTMLButtonElement>("article button")].filter(
    (button) => button.textContent === GRANT || button.textContent === REVOKE,
  );

function gate<T>(value: T) {
  let release: () => void = () => undefined;
  const promise = new Promise<T>((resolve) => {
    release = () => {
      resolve(value);
    };
  });
  return {
    promise,
    release: () => {
      release();
    },
  };
}

function failure<T>(code: ErrorCode): Promise<T> {
  return Promise.reject(serverError(code));
}

/** Opens the dialog of a grant on Kim, or a revoke on Lee. */
async function asked(s: Setup, kind: "grant" | "revoke") {
  await s.load();
  fireEvent.click(
    kind === "grant" ? rowButton("Kim", GRANT) : rowButton("Lee", REVOKE),
  );
  await s.flush();
}

describe("opening the dialog", () => {
  it("sends nothing, and asks to make the person an admin, with the focus on Cancel", async () => {
    const s = setup();
    await s.load();
    const before = s.server.received.length;
    fireEvent.click(rowButton("Kim", GRANT));
    await s.flush();
    expect(s.server.received).toHaveLength(before);
    expect(
      screen.getByRole("dialog", {
        name: t("admin.grant.title", { name: "Kim" }),
      }),
    ).toBeTruthy();
    expect(
      within(dialog()).getByText(
        t("admin.grant.body", { email: "kim@example.test" }),
      ),
    ).toBeTruthy();
    expect(inDialog(GRANT)).toBeTruthy();
    expect(document.activeElement).toBe(cancel());
  });

  it("sends nothing, and asks to revoke the role, with the focus on Cancel", async () => {
    const s = setup();
    await s.load();
    const before = s.server.received.length;
    fireEvent.click(rowButton("Lee", REVOKE));
    await s.flush();
    expect(s.server.received).toHaveLength(before);
    expect(
      screen.getByRole("dialog", {
        name: t("admin.revoke.title", { name: "Lee" }),
      }),
    ).toBeTruthy();
    expect(
      within(dialog()).getByText(
        t("admin.revoke.body", { email: "lee@example.test" }),
      ),
    ).toBeTruthy();
    expect(inDialog(REVOKE)).toBeTruthy();
    expect(document.activeElement).toBe(cancel());
  });
});

describe("cancelling", () => {
  it.each([
    ["Cancel", () => fireEvent.click(cancel())],
    ["Escape", () => fireEvent.keyDown(dialog(), { key: "Escape" })],
  ])(
    "by %s closes the dialog, sends nothing and returns the focus to the button that opened it",
    async (_how, close) => {
      const s = setup();
      await asked(s, "grant");
      const before = s.server.received.length;
      close();
      await s.flush();
      expect(noDialog()).toBe(true);
      expect(s.server.received).toHaveLength(before);
      expect(document.activeElement).toBe(rowButton("Kim", GRANT));
    },
  );

  it.each([
    ["Cancel", () => fireEvent.click(cancel())],
    ["Escape", () => fireEvent.keyDown(dialog(), { key: "Escape" })],
  ])(
    "by %s on a revoke returns the focus to its button",
    async (_how, close) => {
      const s = setup();
      await asked(s, "revoke");
      close();
      await s.flush();
      expect(noDialog()).toBe(true);
      expect(document.activeElement).toBe(rowButton("Lee", REVOKE));
      expect(s.calls("RevokeAdmin")).toHaveLength(0);
    },
  );
});

describe("confirming", () => {
  it.each([
    ["grant", "GrantAdmin", 2n, t("admin.grant.working")],
    ["revoke", "RevokeAdmin", 3n, t("admin.revoke.working")],
  ] as const)(
    "a %s sends one %s with the row's user id however often it is pressed, and until answered keeps the dialog open with its confirm button disabled and every list button disabled",
    async (kind, method, id, working) => {
      const s = setup();
      const held = gate({ user: kind === "grant" ? KIM : LEE });
      s.answers.grantAdmin = () => held.promise;
      s.answers.revokeAdmin = () => held.promise;
      await asked(s, kind);

      const confirm = inDialog(kind === "grant" ? GRANT : REVOKE);
      fireEvent.click(confirm);
      fireEvent.click(confirm);
      await s.flush();
      fireEvent.click(inDialog(working));
      await s.flush();

      const calls = s.calls(method);
      expect(calls).toHaveLength(1);
      expect(
        (calls[0]?.message as GrantAdminRequest | RevokeAdminRequest).userId,
      ).toBe(id);
      expect(noDialog()).toBe(false);
      expect(inDialog(working).disabled).toBe(true);
      const buttons = listButtons();
      expect(buttons.length).toBe(EVERYONE.length);
      expect(buttons.every((button) => button.disabled)).toBe(true);

      held.release();
      await s.flush();
    },
  );

  it("on a grant's success closes the dialog, shows the user as the answer gives them, and focuses that row's button, now Revoke admin, with no toast and no search", async () => {
    const s = setup();
    s.answers.grantAdmin = () => ({
      user: anAdminUser({
        id: 2n,
        displayName: "Kimberly",
        admin: true,
        email: "kim@example.test",
      }),
    });
    await asked(s, "grant");
    const searches = s.calls("SearchUsers").length;

    fireEvent.click(inDialog(GRANT));
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(rowNames()).toEqual(["Ada", "Kimberly", "Lee", "Sam"]);
    const button = rowButton("Kimberly", REVOKE);
    expect(button.disabled).toBe(false);
    expect(document.activeElement).toBe(button);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("status")).toBeNull();
    expect(s.calls("SearchUsers")).toHaveLength(searches);
    expect(
      listButtons().every(
        (each) => !each.disabled || each.dataset["userId"] === "1",
      ),
    ).toBe(true);
  });

  it("on a revoke's success shows the opposite button and focuses it", async () => {
    const s = setup();
    await asked(s, "revoke");
    const searches = s.calls("SearchUsers").length;
    fireEvent.click(inDialog(REVOKE));
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(rowNames()).toEqual(["Ada", "Kim", "Lee", "Sam"]);
    const button = rowButton("Lee", GRANT);
    expect(document.activeElement).toBe(button);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(s.calls("SearchUsers")).toHaveLength(searches);
  });

  it.each([
    [
      "USER_NOT_FOUND",
      () => failure<{ user: AdminUser }>(ErrorCode.USER_NOT_FOUND),
      "errors.USER_NOT_FOUND",
    ],
  ] as const)(
    "on a failure (%s) closes the dialog, raises an error toast, leaves the row as it was, focuses its button and does not send again",
    async (_code, fail, key) => {
      const s = setup();
      s.answers.grantAdmin = fail;
      await asked(s, "grant");
      fireEvent.click(inDialog(GRANT));
      await s.flush();

      expect(noDialog()).toBe(true);
      expect(screen.getByRole("alert").textContent).toContain(t(key));
      expect(rowNames()).toEqual(["Ada", "Kim", "Lee", "Sam"]);
      expect(document.activeElement).toBe(rowButton("Kim", GRANT));
      expect(rowButton("Kim", GRANT).disabled).toBe(false);
      await s.advance(120_000);
      expect(s.calls("GrantAdmin")).toHaveLength(1);
    },
  );

  it("on a failure of a revoke does the same", async () => {
    const s = setup();
    s.answers.revokeAdmin = () => failure(ErrorCode.USER_NOT_FOUND);
    await asked(s, "revoke");
    fireEvent.click(inDialog(REVOKE));
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.USER_NOT_FOUND"),
    );
    expect(document.activeElement).toBe(rowButton("Lee", REVOKE));
    await s.advance(120_000);
    expect(s.calls("RevokeAdmin")).toHaveLength(1);
  });

  it("on a network failure does the same", async () => {
    const s = setup();
    await asked(s, "grant");
    s.server.offline = true;
    fireEvent.click(inDialog(GRANT));
    await s.flush();

    expect(noDialog()).toBe(true);
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.NETWORK_ERROR"),
    );
    expect(rowNames()).toEqual(["Ada", "Kim", "Lee", "Sam"]);
    expect(document.activeElement).toBe(rowButton("Kim", GRANT));

    s.server.offline = false;
    await s.advance(120_000);
    expect(s.calls("GrantAdmin")).toHaveLength(0);
  });

  it("on UNAUTHENTICATED raises no toast and shows sign-in", async () => {
    const s = setup();
    s.answers.grantAdmin = () => failure(ErrorCode.UNAUTHENTICATED);
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();
    expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});

describe("cancelling while the call is out", () => {
  it.each([
    ["Cancel", () => fireEvent.click(cancel())],
    ["Escape", () => fireEvent.keyDown(dialog(), { key: "Escape" })],
  ])(
    "by %s closes the dialog and focuses the search box, and a success then changes the row without moving the focus",
    async (_how, close) => {
      const s = setup();
      const held = gate({
        user: anAdminUser({ id: 2n, displayName: "Kimberly", admin: true }),
      });
      s.answers.grantAdmin = () => held.promise;
      await asked(s, "grant");
      fireEvent.click(inDialog(GRANT));
      await s.flush();

      close();
      await s.flush();
      expect(noDialog()).toBe(true);
      expect(document.activeElement).toBe(box());

      held.release();
      await s.flush();
      expect(rowNames()).toEqual(["Ada", "Kimberly", "Lee", "Sam"]);
      expect(document.activeElement).toBe(box());
      expect(screen.queryByRole("alert")).toBeNull();
      expect(s.calls("GrantAdmin")).toHaveLength(1);
    },
  );

  it("then a failure raises its toast and leaves the focus on the search box", async () => {
    const s = setup();
    let fail: (reason: unknown) => void = () => undefined;
    const held = new Promise<{ user: AdminUser }>((_, reject) => {
      fail = reject;
    });
    s.answers.grantAdmin = () => held;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();
    fireEvent.click(cancel());
    await s.flush();
    expect(document.activeElement).toBe(box());

    fail(serverError(ErrorCode.USER_NOT_FOUND));
    await s.flush();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.USER_NOT_FOUND"),
    );
    expect(rowNames()).toEqual(["Ada", "Kim", "Lee", "Sam"]);
    expect(document.activeElement).toBe(box());
  });
});

describe("a row that is not on screen when the dialog closes", () => {
  /** The dialog open on Kim, and a search for "zed" sent and left unanswered. */
  async function searchOut(s: Setup) {
    const held = gate({ users: [anAdminUser({ id: 9n, displayName: "Zed" })] });
    s.answers.searchUsers = (query) =>
      query === "" ? { users: EVERYONE } : held.promise;
    await asked(s, "grant");
    fireEvent.change(box(), { target: { value: "zed" } });
    await s.advance(300);
    expect(screen.getByText(t("loading"))).toBeTruthy();
    return held;
  }

  it("sends the focus to the search box when a search is out, and does not move it when the search is answered", async () => {
    const s = setup();
    const held = await searchOut(s);
    fireEvent.click(cancel());
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(document.activeElement).toBe(box());

    held.release();
    await s.flush();
    expect(rowNames()).toEqual(["Zed"]);
    expect(document.activeElement).toBe(box());
  });

  it("sends the focus to the search box when the call's answer closes the dialog with a search out", async () => {
    const s = setup();
    const call = gate({
      user: anAdminUser({ id: 2n, displayName: "Kim", admin: true }),
    });
    s.answers.grantAdmin = () => call.promise;
    const held = await searchOut(s);
    fireEvent.click(inDialog(GRANT));
    await s.flush();
    call.release();
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(document.activeElement).toBe(box());
    held.release();
    await s.flush();
    expect(document.activeElement).toBe(box());
  });

  it("sends the focus to the search box when the search was answered without that user", async () => {
    const s = setup();
    s.answers.searchUsers = (query) =>
      query === "" ? { users: EVERYONE } : { users: [LEE] };
    await asked(s, "grant");
    fireEvent.change(box(), { target: { value: "lee" } });
    await s.advance(300);
    await s.flush();
    expect(screen.getAllByRole("article")).toHaveLength(1);
    expect(screen.getByRole("article", { name: "Lee" })).toBeTruthy();
    expect(noDialog()).toBe(false);

    fireEvent.click(cancel());
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(document.activeElement).toBe(box());
  });
});

describe("a call still out when the page goes", () => {
  it("raises the toast of a failure wherever the person then is, when they left the page", async () => {
    const s = setup();
    let fail: (reason: unknown) => void = () => undefined;
    const held = new Promise<{ user: AdminUser }>((_, reject) => {
      fail = reject;
    });
    s.answers.grantAdmin = () => held;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();

    act(() => {
      s.history.push("/settings");
    });
    await s.flush();
    expect(screen.queryByRole("alert")).toBeNull();

    fail(serverError(ErrorCode.USER_NOT_FOUND));
    await s.flush();
    expect(s.history.location.pathname).toBe("/settings");
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.USER_NOT_FOUND"),
    );
  });

  it("shows nothing for a success, when they left the page", async () => {
    const s = setup();
    const held = gate({
      user: anAdminUser({ id: 2n, displayName: "Kim", admin: true }),
    });
    s.answers.grantAdmin = () => held.promise;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();
    act(() => {
      s.history.push("/settings");
    });
    await s.flush();

    held.release();
    await s.flush();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(s.calls("GrantAdmin")).toHaveLength(1);
  });

  it("raises the toast of a failure when the admin lost the role meanwhile", async () => {
    const s = setup();
    let fail: (reason: unknown) => void = () => undefined;
    const held = new Promise<{ user: AdminUser }>((_, reject) => {
      fail = reject;
    });
    s.answers.grantAdmin = () => held;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();

    await s.account(false);
    expect(screen.queryByRole("article")).toBeNull();
    fail(serverError(ErrorCode.NOT_ADMIN));
    await s.flush();
    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.NOT_ADMIN"),
    );
  });

  it("shows nothing for a success when the admin lost the role meanwhile", async () => {
    const s = setup();
    const held = gate({
      user: anAdminUser({ id: 2n, displayName: "Kim", admin: true }),
    });
    s.answers.grantAdmin = () => held.promise;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();
    await s.account(false);
    held.release();
    await s.flush();
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
