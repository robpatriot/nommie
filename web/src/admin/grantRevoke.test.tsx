// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type {
  AdminUser,
  GrantAdminRequest,
  RevokeAdminRequest,
} from "../gen/nommie/v1/admin_pb";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAdminUser } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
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
  it("closes the dialog, sends nothing and returns the focus to the button that opened it", async () => {
    const s = setup();
    await asked(s, "grant");
    const before = s.server.received.length;
    fireEvent.click(cancel());
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(s.server.received).toHaveLength(before);
    expect(document.activeElement).toBe(rowButton("Kim", GRANT));
  });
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
      // Pressed twice before the disabled button is drawn.
      act(() => {
        confirm.click();
        confirm.click();
      });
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

  it("on a network failure closes the dialog, raises an error toast, leaves the row as it was, focuses its button and does not send again", async () => {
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
    expect(rowButton("Kim", GRANT).disabled).toBe(false);
    // Back on the network, a retry would reach the server.
    s.server.offline = false;
    await s.advance(120_000);
    expect(s.calls("GrantAdmin")).toHaveLength(0);
  });
});

describe("cancelling while the call is out", () => {
  it("closes the dialog and focuses the search box, and a success then changes the row without moving the focus", async () => {
    const s = setup();
    const held = gate({
      user: anAdminUser({ id: 2n, displayName: "Kimberly", admin: true }),
    });
    s.answers.grantAdmin = () => held.promise;
    await asked(s, "grant");
    fireEvent.click(inDialog(GRANT));
    await s.flush();

    fireEvent.click(cancel());
    await s.flush();
    expect(noDialog()).toBe(true);
    expect(document.activeElement).toBe(box());

    held.release();
    await s.flush();
    expect(rowNames()).toEqual(["Ada", "Kimberly", "Lee", "Sam"]);
    expect(document.activeElement).toBe(box());
    expect(screen.queryByRole("alert")).toBeNull();
    expect(s.calls("GrantAdmin")).toHaveLength(1);
  });
});
