// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { describe, expect, it, vi } from "vitest";
import { ApiError, type ApiErrorCode } from "../api/apiError";
import { LOCALES } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, someSettings } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const TRACE = "fedcba9876543210fedcba9876543210";

interface Call {
  readonly succeed: () => void;
  readonly fail: (code: ApiErrorCode) => void;
}

async function setup() {
  const users: UserStreams = driveStreams();
  const calls: Call[] = [];
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings: someSettings() }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
  });
  const app = renderApp({
    server,
    path: "/settings",
    signOutEverywhere: () =>
      new Promise<void>((resolve, reject) => {
        calls.push({
          succeed: resolve,
          fail: (code) => {
            reject(new ApiError(code, {}, TRACE));
          },
        });
      }),
  });
  const flush = () =>
    act(async () => {
      await settle();
    });
  await screen.findByRole("heading", { level: 1 });
  await vi.waitFor(() => {
    expect(users.open()).toBe(1);
  });
  return {
    ...app,
    calls,
    flush,
    async press(element: HTMLElement) {
      // As a browser does, a press gives the button the focus.
      element.focus();
      fireEvent.click(element);
      await flush();
    },
    async succeed(index = 0) {
      calls[index]?.succeed();
      await flush();
    },
    async fail(code: ApiErrorCode, index = 0) {
      calls[index]?.fail(code);
      await flush();
    },
    async go(path: string) {
      await act(async () => {
        app.history.push(path);
        await settle();
      });
    },
  };
}

type Setup = Awaited<ReturnType<typeof setup>>;

const card = () => {
  const section = screen
    .getByRole("heading", {
      level: 2,
      name: t("settings.signOutEverywhere.title"),
    })
    .closest("section");
  if (!section) throw new Error("the card is no section");
  return section;
};

const dialog = () => screen.queryByRole("dialog");
const openDialog = () => screen.getByRole("dialog");

/** The card's own button, whatever it reads; not the dialog's or a copy. */
const cardButton = () => {
  const names = [
    t("settings.signOutEverywhere.button"),
    t("settings.signOutEverywhere.working"),
  ];
  const found = [...card().querySelectorAll("button")].filter(
    (each) => !each.closest("dialog") && names.includes(each.textContent),
  );
  expect(found).toHaveLength(1);
  return found[0] as HTMLButtonElement;
};

const dialogButton = (name: string) =>
  within(openDialog()).getByRole<HTMLButtonElement>("button", { name });
const confirmButton = () =>
  dialogButton(t("settings.signOutEverywhere.button"));
const cancelButton = () => dialogButton(t("settings.signOutEverywhere.cancel"));

async function confirm(s: Setup) {
  await s.press(cardButton());
  await s.press(confirmButton());
}

const corner = () => screen.getByRole("region", { name: t("toast.region") });
const errorToasts = () => within(corner()).queryAllByRole("alert");
const alerts = () => screen.queryAllByRole("alert");
const signInShown = () => screen.queryByText(t("signIn.prompt")) !== null;
const settingsShown = () =>
  screen.queryByRole("heading", { name: t("settings.title") }) !== null;

function expectReady() {
  expect(cardButton().textContent).toBe(t("settings.signOutEverywhere.button"));
  expect(cardButton().disabled).toBe(false);
}

function expectWorking(button: HTMLButtonElement) {
  expect(button.textContent).toBe(t("settings.signOutEverywhere.working"));
  expect(button.disabled).toBe(true);
}

/** Sign-in in place of the page, with no toast, notice or failure. */
function expectSignedOut(s: Setup, path: string) {
  expect(signInShown()).toBe(true);
  expect(settingsShown()).toBe(false);
  expect(dialog()).toBeNull();
  expect(alerts()).toHaveLength(0);
  expect(corner().textContent).toBe("");
  expect(s.history.location.pathname).toBe(path);
}

describe("the signed-in devices card", () => {
  it("ends the settings page, with its words and a button that works", async () => {
    await setup();
    const sections = screen.getByRole("main").querySelectorAll("section");
    expect(sections[sections.length - 1]).toBe(card());
    for (const key of ["kicker", "title", "description"] as const) {
      expect(
        within(card()).getByText(t(`settings.signOutEverywhere.${key}`)),
      ).toBeTruthy();
    }
    expectReady();
    expect(dialog()).toBeNull();
  });

  it("opens a dialog that asks, and calls nothing, when pressed", async () => {
    const s = await setup();
    await s.press(cardButton());
    const asked = openDialog();
    expect(
      within(asked).getByText(t("settings.signOutEverywhere.confirmTitle")),
    ).toBeTruthy();
    expect(
      within(asked).getByText(t("settings.signOutEverywhere.confirmBody")),
    ).toBeTruthy();
    expect(confirmButton().disabled).toBe(false);
    expect(cancelButton().disabled).toBe(false);
    expect(s.signOutEverywhere).not.toHaveBeenCalled();
  });

  it.each([
    ["the cancel button", () => fireEvent.click(cancelButton())],
    ["Escape", () => fireEvent.keyDown(cancelButton(), { key: "Escape" })],
    ["a press on the backdrop", () => fireEvent.click(openDialog())],
  ])("calls nothing when cancelled by %s", async (_how, cancel) => {
    const s = await setup();
    await s.press(cardButton());
    cancel();
    await s.flush();
    expect(dialog()).toBeNull();
    expect(s.signOutEverywhere).not.toHaveBeenCalled();
    expectReady();
    expect(corner().textContent).toBe("");
    expect(alerts()).toHaveLength(0);
    expect(document.activeElement).toBe(cardButton());
  });
});

describe("while the call is out", () => {
  it("calls once on confirm, and both buttons read that it is working and are disabled", async () => {
    const s = await setup();
    await confirm(s);
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
    expectWorking(cardButton());
    expectWorking(dialogButton(t("settings.signOutEverywhere.working")));
    expect(cancelButton().disabled).toBe(false);
    expect(signInShown()).toBe(false);
  });

  it("calls once when confirm is pressed twice before the page is drawn again", async () => {
    const s = await setup();
    await s.press(cardButton());
    const button = confirmButton();
    act(() => {
      button.click();
      button.click();
    });
    await s.flush();
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
  });

  it("calls no more for presses of the disabled buttons", async () => {
    const s = await setup();
    await confirm(s);
    await s.press(dialogButton(t("settings.signOutEverywhere.working")));
    await s.press(cardButton());
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["the cancel button", () => fireEvent.click(cancelButton())],
    ["Escape", () => fireEvent.keyDown(cancelButton(), { key: "Escape" })],
  ])(
    "closes on %s and leaves the call running, the card still working",
    async (_how, cancel) => {
      const s = await setup();
      await confirm(s);
      cancel();
      await s.flush();
      expect(dialog()).toBeNull();
      expectWorking(cardButton());
      await s.press(cardButton());
      expect(dialog()).toBeNull();
      expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
    },
  );
});

describe.each([
  ["the call succeeds", (s: Setup) => s.succeed()],
  ["the call answers UNAUTHENTICATED", (s: Setup) => s.fail("UNAUTHENTICATED")],
])("when %s", (_what, answer) => {
  it("shows sign-in at the same address, with no toast and no notice", async () => {
    const s = await setup();
    await confirm(s);
    await answer(s);
    expectSignedOut(s, "/settings");
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
    expect(s.signOut).not.toHaveBeenCalled();
  });

  it("shows sign-in when the dialog was cancelled", async () => {
    const s = await setup();
    await confirm(s);
    await s.press(cancelButton());
    await answer(s);
    expectSignedOut(s, "/settings");
  });

  it("shows sign-in where the person is when they have left the page", async () => {
    const s = await setup();
    await confirm(s);
    await s.go("/");
    expect(settingsShown()).toBe(false);
    await answer(s);
    expectSignedOut(s, "/");
  });

  it("shows sign-in when they have left the page and returned", async () => {
    const s = await setup();
    await confirm(s);
    await s.go("/");
    await s.go("/settings");
    await answer(s);
    expectSignedOut(s, "/settings");
  });
});

describe("when the call fails otherwise", () => {
  it.each(["SERVICE_UNAVAILABLE", "NETWORK_ERROR", "UNKNOWN"] as const)(
    "shows %s on the card with its trace id, raises no toast and stays signed in",
    async (code) => {
      const s = await setup();
      await confirm(s);
      await s.fail(code);

      expect(dialog()).toBeNull();
      expect(alerts()).toHaveLength(1);
      const alert = within(card()).getByRole("alert");
      expect(within(alert).getByText(t(`errors.${code}`))).toBeTruthy();
      expect(within(alert).getByText(TRACE)).toBeTruthy();
      expect(
        within(alert).getByRole("button", { name: t("traceId.copy") }),
      ).toBeTruthy();
      expect(errorToasts()).toHaveLength(0);
      expect(signInShown()).toBe(false);
      expect(s.history.location.pathname).toBe("/settings");
      expectReady();
    },
  );

  it("returns the focus to the card's button", async () => {
    const s = await setup();
    await confirm(s);
    await s.fail("SERVICE_UNAVAILABLE");
    expect(document.activeElement).toBe(cardButton());
  });

  it("shows the failure on the card, with the focus, after the dialog was cancelled", async () => {
    const s = await setup();
    await confirm(s);
    await s.press(cancelButton());
    await s.fail("SERVICE_UNAVAILABLE");
    expect(within(card()).getByRole("alert")).toBeTruthy();
    expect(errorToasts()).toHaveLength(0);
    expectReady();
    expect(document.activeElement).toBe(cardButton());
  });

  it("takes the failure away when the button is next pressed, before anything is confirmed", async () => {
    const s = await setup();
    await confirm(s);
    await s.fail("SERVICE_UNAVAILABLE");
    await s.press(cardButton());
    expect(alerts()).toHaveLength(0);
    await s.press(cancelButton());
    expect(alerts()).toHaveLength(0);
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(1);
  });

  it("can be tried again, and then succeed", async () => {
    const s = await setup();
    await confirm(s);
    await s.fail("SERVICE_UNAVAILABLE");
    await confirm(s);
    expect(s.signOutEverywhere).toHaveBeenCalledTimes(2);
    expectWorking(cardButton());
    await s.succeed(1);
    expectSignedOut(s, "/settings");
  });
});

describe("a failure after the person has left the settings page", () => {
  async function left() {
    const s = await setup();
    await confirm(s);
    await s.go("/");
    expect(settingsShown()).toBe(false);
    return s;
  }

  it("is an error toast with the trace id", async () => {
    const s = await left();
    await s.fail("SERVICE_UNAVAILABLE");
    expect(errorToasts()).toHaveLength(1);
    const toast = errorToasts()[0] as HTMLElement;
    expect(
      within(toast).getByText(t("errors.SERVICE_UNAVAILABLE")),
    ).toBeTruthy();
    expect(within(toast).getByText(TRACE)).toBeTruthy();
    expect(signInShown()).toBe(false);
  });

  it("leaves the card ready, with no failure on it, on a return", async () => {
    const s = await left();
    await s.fail("SERVICE_UNAVAILABLE");
    await s.go("/settings");
    expectReady();
    expect(within(card()).queryByRole("alert")).toBeNull();
  });

  it("is an error toast when it comes after a return", async () => {
    const s = await left();
    await s.go("/settings");
    await s.fail("SERVICE_UNAVAILABLE");
    expect(errorToasts()).toHaveLength(1);
    expect(
      within(errorToasts()[0] as HTMLElement).getByText(TRACE),
    ).toBeTruthy();
    expect(within(card()).queryByRole("alert")).toBeNull();
    expect(signInShown()).toBe(false);
  });
});

describe.each(LOCALES)("in %s", (locale) => {
  const translate = createTranslator({ locale, messages: MESSAGES[locale] });

  it("shows the card, the dialog and the working words in that language", async () => {
    const calls: (() => void)[] = [];
    const users: UserStreams = driveStreams();
    const server = createFakeServer({
      user: {
        getMe: () => ({ user: aUser(), settings: someSettings() }),
        watchUser: users.handler,
      },
    });
    renderApp({
      server,
      path: "/settings",
      languages: [locale],
      signOutEverywhere: () =>
        new Promise<void>((resolve) => {
          calls.push(resolve);
        }),
    });
    const flush = () =>
      act(async () => {
        await settle();
      });
    const heading = await screen.findByRole("heading", {
      level: 2,
      name: translate("settings.signOutEverywhere.title"),
    });
    const section = heading.closest("section") as HTMLElement;
    for (const key of ["kicker", "description"] as const) {
      expect(
        within(section).getByText(
          translate(`settings.signOutEverywhere.${key}`),
        ),
      ).toBeTruthy();
    }
    fireEvent.click(
      within(section).getByRole("button", {
        name: translate("settings.signOutEverywhere.button"),
      }),
    );
    const asked = screen.getByRole("dialog");
    for (const key of ["confirmTitle", "confirmBody", "cancel"] as const) {
      expect(
        within(asked).getByText(translate(`settings.signOutEverywhere.${key}`)),
      ).toBeTruthy();
    }
    fireEvent.click(
      within(asked).getByRole("button", {
        name: translate("settings.signOutEverywhere.button"),
      }),
    );
    await flush();
    expect(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: translate("settings.signOutEverywhere.working"),
      }),
    ).toBeTruthy();
    calls[0]?.();
    await flush();
    expect(screen.getByText(translate("signIn.prompt"))).toBeTruthy();
  });
});
