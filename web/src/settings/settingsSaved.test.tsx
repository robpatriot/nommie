// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  ColourScheme,
  Locale,
  Theme,
  type SetSettingRequest,
  type Settings,
  type User,
} from "../gen/nommie/v1/user_pb";
import { NOTICE_MS } from "../live/timings";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { createFakeClock, settle } from "../test/fakeClock";
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";
import { createToasts, type Toast } from "../toast/toasts";
import { createSettings, type Change } from "./settings";

interface Call {
  readonly setting: SetSettingRequest["setting"];
  readonly answer: (settings?: Settings) => void;
  readonly fail: (error: unknown) => void;
}

/** The settings store on a real toast list, with calls answered by the test. */
function storeSetup() {
  const clock = createFakeClock();
  const toasts = createToasts(clock);
  const calls: Call[] = [];
  const api = {
    user: {
      setSetting: (request: SetSettingRequest) =>
        new Promise<{ settings: Settings | undefined }>((resolve, reject) => {
          calls.push({
            setting: request.setting,
            answer: (settings) => {
              resolve({ settings });
            },
            fail: reject,
          });
        }),
    },
  } as unknown as Api;
  const store = createSettings(api, toasts, null);
  return {
    clock,
    toasts,
    calls,
    change: (change: Change) => {
      store.change(change);
    },
    failures: () => store.failures(),
    reset: () => {
      store.reset();
    },
    /** What the server says, by GetMe or an account message. */
    receive: (settings: Settings | undefined) => {
      store.receive(settings);
    },
    /** Answers the call at `index` successfully and lets the store react. */
    async answer(index: number, settings?: Settings) {
      calls[index]?.answer(settings);
      await settle();
    },
    async fail(index: number, code: ErrorCode = ErrorCode.INTERNAL) {
      calls[index]?.fail(serverError(code));
      await settle();
    },
  };
}

/** What each toast is about, oldest first. */
const shown = (list: readonly Toast[]) =>
  list.map((toast) =>
    toast.kind === "error"
      ? "error"
      : toast.notice.key === "saved"
        ? `saved:${toast.notice.setting}`
        : `notice:${toast.notice.key}`,
  );

const sample = new ApiError("INTERNAL", {}, "fedcba9876543210fedcba9876543210");

describe("a setting stored", () => {
  it.each<[string, Change]>([
    ["colourScheme", { case: "colourScheme", value: ColourScheme.DARK }],
    ["theme", { case: "theme", value: Theme.OLDTIME }],
    ["locale", { case: "locale", value: Locale.FR_FR }],
    ["confirmCardPlay", { case: "confirmCardPlay", value: false }],
    ["pauseMs", { case: "pauseMs", value: 4000 }],
    ["pauseBetweenTricks", { case: "pauseBetweenTricks", value: false }],
    ["pauseAtRoundEnd", { case: "pauseAtRoundEnd", value: false }],
  ])(
    "raises a saved notice naming %s, only once answered",
    async (name, change) => {
      const s = storeSetup();
      s.change(change);
      await settle();
      expect(shown(s.toasts.list())).toEqual([]);
      await s.answer(0);
      expect(shown(s.toasts.list())).toEqual([`saved:${name}`]);
      expect(s.toasts.list()[0]?.kind).toBe("notice");
    },
  );

  it("goes by itself after NOTICE_MS", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    await s.clock.advance(NOTICE_MS - 1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
    await s.clock.advance(1);
    expect(shown(s.toasts.list())).toEqual([]);
  });
});

describe("a newer value waiting", () => {
  it("raises no toast for the first answer, and one for the newest value's", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.answer(0);
    expect(s.calls).toHaveLength(2);
    expect(shown(s.toasts.list())).toEqual([]);
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });

  it("raises the toast at the first answer when the waiting value equals it", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    expect(s.calls).toHaveLength(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });

  it("does not hold back the toast of another setting", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    s.change({ case: "pauseAtRoundEnd", value: false });
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:pauseAtRoundEnd"]);
  });
});

describe("a failed call", () => {
  it("raises no toast and is kept by the store under its setting", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    expect(shown(s.toasts.list())).toEqual([]);
    const failures = s.failures();
    expect(Object.keys(failures)).toEqual(["theme"]);
    expect(failures.theme).toBeInstanceOf(ApiError);
    expect(failures.theme?.code).toBe("INTERNAL");
  });

  it("is kept under the failing setting only, for each setting", async () => {
    const s = storeSetup();
    s.change({ case: "pauseMs", value: 4000 });
    s.change({ case: "pauseAtRoundEnd", value: false });
    await s.fail(0);
    await s.fail(1);
    expect(Object.keys(s.failures()).sort()).toEqual([
      "pauseAtRoundEnd",
      "pauseMs",
    ]);
  });

  it("is a new object whenever a failure comes or goes", async () => {
    const s = storeSetup();
    const before = s.failures();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    const failed = s.failures();
    expect(failed).not.toBe(before);
    s.change({ case: "theme", value: Theme.OLDTIME });
    expect(s.failures()).not.toBe(failed);
  });

  it("keeps nothing and raises no toast for UNAUTHENTICATED", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0, ErrorCode.UNAUTHENTICATED);
    expect(shown(s.toasts.list())).toEqual([]);
    expect(s.failures()).toEqual({});
  });

  it("removes that setting's saved notice, and no other", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.fail(2);
    expect(shown(s.toasts.list())).toEqual(["saved:locale"]);
  });
});

describe("a kept failure", () => {
  it("stays when another setting is changed, saved or fails", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    expect(Object.keys(s.failures())).toEqual(["theme"]);
    await s.answer(1);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
    s.change({ case: "confirmCardPlay", value: false });
    await s.fail(2);
    expect(Object.keys(s.failures()).sort()).toEqual([
      "confirmCardPlay",
      "theme",
    ]);
  });

  it("stays when the setting is 'changed' to the value already shown", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    // The theme is put back to the standard one.
    s.change({ case: "theme", value: Theme.STANDARD });
    expect(Object.keys(s.failures())).toEqual(["theme"]);
    expect(s.calls).toHaveLength(1);
  });

  it("goes when the setting is changed to a different value", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    expect(s.failures()).toEqual({});
  });

  it("goes with every other on reset", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "pauseMs", value: 4000 });
    await s.fail(0);
    await s.fail(1);
    expect(Object.keys(s.failures())).toHaveLength(2);
    s.reset();
    expect(s.failures()).toEqual({});
  });
});

describe("a kept failure and the server's value", () => {
  const themeFailed = async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
    return s;
  };

  it("goes when the server's value for the setting moves, through receive", async () => {
    const s = await themeFailed();
    s.receive(someSettings({ theme: Theme.OLDTIME }));
    expect(s.failures()).toStrictEqual({});
  });

  it("stays when receive moves only another setting", async () => {
    const s = await themeFailed();
    s.receive(someSettings({ locale: Locale.FR_FR }));
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("stays when receive brings the value the server already had", async () => {
    const s = await themeFailed();
    s.receive(someSettings({ theme: Theme.STANDARD }));
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("goes for a setting whose server value moved, and stays for one that did not", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "pauseMs", value: 4000 });
    await s.fail(0);
    await s.fail(1);
    s.receive(someSettings({ pauseMs: 4000 }));
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("goes when the answer to another setting's call carries a moved value", async () => {
    const s = await themeFailed();
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(
      1,
      someSettings({ theme: Theme.OLDTIME, locale: Locale.FR_FR }),
    );
    expect(s.failures()).toStrictEqual({});
  });

  it("stays when the answer to another setting's call moves only that setting", async () => {
    const s = await themeFailed();
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1, someSettings({ locale: Locale.FR_FR }));
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("stays when an answer carries no settings", async () => {
    const s = await themeFailed();
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });
});

describe("the failures held", () => {
  it("have no key for a failure that was cleared", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.fail(2);
    expect(Object.keys(s.failures())).toEqual(["locale"]);
  });

  it("have no key for a failure cleared by the server's value", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.fail(1);
    s.receive(someSettings({ theme: Theme.OLDTIME }));
    expect(Object.keys(s.failures())).toEqual(["locale"]);
  });
});

describe("clearing a saved notice", () => {
  it("removes only that setting's saved notice", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    s.toasts.showNotice({ key: "linkCopied" });
    s.toasts.showError(sample);
    s.toasts.clearSaved("theme");
    expect(shown(s.toasts.list()).sort()).toEqual([
      "error",
      "notice:linkCopied",
      "saved:locale",
    ]);
  });

  it("does nothing when that setting has no saved notice", () => {
    const s = storeSetup();
    s.toasts.showNotice({ key: "linkCopied" });
    s.toasts.clearSaved("theme");
    expect(shown(s.toasts.list())).toEqual(["notice:linkCopied"]);
  });
});

describe("one toast for a setting", () => {
  it("shows one saved toast when the theme is stored twice in a row", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    const first = s.toasts.list()[0]?.id;
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
    expect(s.toasts.list()[0]?.id).not.toBe(first);
  });

  it("shows the saved toast and no failure when the theme fails and then saves", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
    expect(s.failures()).toEqual({});
  });

  it("shows no toast and a failure when the theme saves and then fails", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.fail(1);
    expect(shown(s.toasts.list())).toEqual([]);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("shows both when the theme and then the language are saved", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    expect(shown(s.toasts.list()).sort()).toEqual([
      "saved:locale",
      "saved:theme",
    ]);
  });

  it("shows the locale's toast and keeps the theme's failure when the locale saves after the theme fails", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:locale"]);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("shows both when pause between tricks and pause at round end are saved", async () => {
    const s = storeSetup();
    s.change({ case: "pauseBetweenTricks", value: false });
    await s.answer(0);
    s.change({ case: "pauseAtRoundEnd", value: false });
    await s.answer(1);
    expect(shown(s.toasts.list()).sort()).toEqual([
      "saved:pauseAtRoundEnd",
      "saved:pauseBetweenTricks",
    ]);
  });

  it("leaves the other setting's toast when one goes by itself", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    await s.clock.advance(NOTICE_MS / 2);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    await s.clock.advance(NOTICE_MS / 2);
    expect(shown(s.toasts.list())).toEqual(["saved:locale"]);
  });
});

describe("toasts not about a setting", () => {
  it("are not removed by a setting's saved toast or its error toast", async () => {
    const s = storeSetup();
    s.toasts.showError(sample);
    s.toasts.showNotice({ key: "linkCopied" });
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    expect(shown(s.toasts.list()).sort()).toEqual([
      "error",
      "notice:linkCopied",
      "saved:theme",
    ]);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.fail(1);
    expect(shown(s.toasts.list()).sort()).toEqual([
      "error",
      "notice:linkCopied",
    ]);
  });

  it("do not remove a setting's toast", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.toasts.showError(sample);
    s.toasts.showNotice({ key: "linkCopied" });
    expect(shown(s.toasts.list()).sort()).toEqual([
      "error",
      "notice:linkCopied",
      "saved:theme",
    ]);
  });
});

describe("a failed call whose value the server already holds", () => {
  const themeOut = () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    return s;
  };
  const themeToastId = (list: readonly Toast[]) =>
    list.find(
      (x) =>
        x.kind === "notice" &&
        x.notice.key === "saved" &&
        x.notice.setting === "theme",
    )?.id;

  it.each([ErrorCode.INTERNAL, ErrorCode.VALIDATION_ERROR])(
    "keeps no failure and raises the saved notice (code %s)",
    async (code) => {
      const s = themeOut();
      s.receive(someSettings({ theme: Theme.OLDTIME }));
      await s.fail(0, code);
      expect(s.failures()).toEqual({});
      expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
    },
  );

  it("replaces that setting's earlier saved notice, and leaves others", async () => {
    const s = storeSetup();
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(0);
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(1);
    const first = themeToastId(s.toasts.list());
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    s.receive(someSettings({ theme: Theme.HIGH_ROLLER, locale: Locale.FR_FR }));
    await s.fail(2);
    expect(shown(s.toasts.list()).sort()).toEqual([
      "saved:locale",
      "saved:theme",
    ]);
    expect(themeToastId(s.toasts.list())).not.toBe(first);
  });

  it("keeps the failure when the received settings moved only another setting", async () => {
    const s = themeOut();
    s.receive(someSettings({ locale: Locale.FR_FR }));
    await s.fail(0);
    expect(Object.keys(s.failures())).toEqual(["theme"]);
    expect(shown(s.toasts.list())).toEqual([]);
  });

  it("keeps neither failure nor notice for UNAUTHENTICATED", async () => {
    const s = themeOut();
    s.receive(someSettings({ theme: Theme.OLDTIME }));
    await s.fail(0, ErrorCode.UNAUTHENTICATED);
    expect(s.failures()).toEqual({});
    expect(shown(s.toasts.list())).toEqual([]);
  });
});

const TRACE = "fedcba9876543210fedcba9876543210";

function appSetup() {
  const users: UserStreams = driveStreams();
  const settingCalls: Call[] = [];
  const nameCalls: {
    answer: (user: User) => void;
    fail: (error: unknown) => void;
  }[] = [];
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings: someSettings() }),
      watchUser: users.handler,
      setSetting: (request) =>
        new Promise<{ settings: Settings | undefined }>((resolve, reject) => {
          settingCalls.push({
            setting: request.setting,
            answer: () => {
              resolve({ settings: undefined });
            },
            fail: reject,
          });
        }),
      setDisplayName: () =>
        new Promise<{ user?: User }>((resolve, reject) => {
          nameCalls.push({
            answer: (user) => {
              resolve({ user });
            },
            fail: reject,
          });
        }),
    },
  });
  const app = renderApp({ server, path: "/settings" });
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    settingCalls,
    nameCalls,
    users,
    flush,
    async load() {
      await screen.findByRole("heading", { level: 1 });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
    },
    async press(element: Element) {
      fireEvent.click(element);
      await flush();
    },
  };
}

const region = () => screen.getByRole("region", { name: t("toast.region") });
const statusOf = (text: string) =>
  within(region())
    .queryAllByText(text)
    .map((each) => each.closest('[role="status"]'))
    .filter((each) => each !== null);
const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const themeButton = (which: "high_roller" | "oldtime") =>
  within(
    screen.getByRole("group", { name: t("settings.theme.title") }),
  ).getByRole("button", {
    name: new RegExp(`^${escape(t(`settings.theme.${which}.label`))}`),
  });
const nameField = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.displayName.label"));
const saveName = async (s: ReturnType<typeof appSetup>, text: string) => {
  fireEvent.change(nameField(), { target: { value: text } });
  const form = nameField().closest("form");
  if (!form) throw new Error("no form");
  fireEvent.submit(form);
  await s.flush();
};

describe("on the settings page", () => {
  it("announces a saved setting politely as a status, naming it, and removes it after NOTICE_MS", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(0);
    s.settingCalls[0]?.answer();
    await s.flush();
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);
    await act(async () => {
      await s.clock.advance(NOTICE_MS);
    });
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(0);
  });

  it("shows the theme's saved notice and no failure when the theme fails and then saves", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(screen.queryAllByRole("alert")).toHaveLength(1);
    await s.press(themeButton("oldtime"));
    expect(screen.queryAllByRole("alert")).toHaveLength(0);
    s.settingCalls[1]?.answer();
    await s.flush();
    expect(screen.queryAllByRole("alert")).toHaveLength(0);
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);
  });

  it("removes the setting's saved notice when its next save fails, and raises no toast", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.answer();
    await s.flush();
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);
    await s.press(themeButton("high_roller"));
    s.settingCalls[1]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(0);
    expect(within(region()).queryAllByRole("alert")).toHaveLength(0);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
  });
});

describe("a failed setting the server already holds, on the settings page", () => {
  it("shows the saved notice and no alert under the theme card", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.users.send({
      message: {
        case: "account",
        value: {
          user: aUser(),
          settings: someSettings({ theme: Theme.OLDTIME }),
        },
      },
    });
    await s.flush();
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(screen.queryAllByRole("alert")).toHaveLength(0);
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);
  });
});

const card = (title: string) => screen.getByRole("region", { name: title });
const colourButton = () =>
  within(
    screen.getByRole("group", { name: t("settings.colourScheme.title") }),
  ).getByRole("button", {
    name: new RegExp(`^${escape(t("settings.colourScheme.dark.label"))}`),
  });
const languageButton = () =>
  within(
    screen.getByRole("group", { name: t("settings.language.title") }),
  ).getByRole("button", {
    name: new RegExp(`^${escape(t("settings.language.own.fr-FR"))}`),
  });
const confirmSwitch = () =>
  screen.getByRole("switch", {
    name: new RegExp(escape(t("settings.confirmCardPlay.on.title"))),
  });
const lengthField = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.pauses.length"));
const tricksBox = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.pauses.betweenTricks"));
const roundEndBox = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.pauses.atRoundEnd"));
/** What a checkbox's label and its failure share: the label's parent. */
const ownContainer = (box: HTMLElement): HTMLElement => {
  const container = box.closest("label")?.parentElement;
  if (!container) throw new Error("no container");
  return container;
};

describe("a failed setting on the settings page", () => {
  type Setup = ReturnType<typeof appSetup>;
  const failing: [string, string, (s: Setup) => Promise<void>][] = [
    [
      "colour scheme",
      t("settings.colourScheme.title"),
      (s) => s.press(colourButton()),
    ],
    [
      "theme",
      t("settings.theme.title"),
      (s) => s.press(themeButton("oldtime")),
    ],
    [
      "language",
      t("settings.language.title"),
      (s) => s.press(languageButton()),
    ],
    [
      "card confirmation",
      t("settings.confirmCardPlay.title"),
      (s) => s.press(confirmSwitch()),
    ],
  ];

  it.each(failing)(
    "shows the %s failure as an alert on its own card, and no toast",
    async (_name, title, change) => {
      const s = appSetup();
      await s.load();
      await change(s);
      s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
      await s.flush();
      const alerts = screen.getAllByRole("alert");
      expect(alerts).toHaveLength(1);
      expect(card(title).contains(alerts[0] ?? null)).toBe(true);
      expect(
        within(alerts[0] as HTMLElement).getByText(t("errors.INTERNAL")),
      ).toBeTruthy();
      expect(within(alerts[0] as HTMLElement).getByText(TRACE)).toBeTruthy();
      expect(within(region()).queryAllByRole("alert")).toHaveLength(0);
    },
  );

  it("shows the pause length's failure under the length field", async () => {
    const s = appSetup();
    await s.load();
    fireEvent.change(lengthField(), { target: { value: "7" } });
    fireEvent.keyDown(lengthField(), { key: "Enter" });
    await s.flush();
    expect(s.settingCalls).toHaveLength(1);
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    const alerts = screen.getAllByRole("alert");
    expect(alerts).toHaveLength(1);
    expect(lengthField().parentElement?.contains(alerts[0] ?? null)).toBe(true);
    expect(within(alerts[0] as HTMLElement).getByText(TRACE)).toBeTruthy();
  });

  it.each([
    ["between tricks", tricksBox],
    ["at round end", roundEndBox],
  ])("shows the pause %s failure with its own checkbox", async (_name, box) => {
    const s = appSetup();
    await s.load();
    await s.press(box());
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    const alerts = screen.getAllByRole("alert");
    expect(alerts).toHaveLength(1);
    const alert = alerts[0] as HTMLElement;
    expect(card(t("settings.pauses.title")).contains(alert)).toBe(true);
    expect(lengthField().parentElement?.contains(alert)).toBe(false);
    expect(ownContainer(box()).contains(alert)).toBe(true);
    expect(
      box().compareDocumentPosition(alert) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const other = box() === tricksBox() ? roundEndBox() : tricksBox();
    expect(ownContainer(other).contains(alert)).toBe(false);
  });

  it("shows each pause checkbox's failure beside its own checkbox when both fail", async () => {
    const s = appSetup();
    await s.load();
    await s.press(tricksBox());
    await s.press(roundEndBox());
    s.settingCalls[0]?.fail(
      serverError(ErrorCode.INTERNAL, {}, "a".repeat(32)),
    );
    s.settingCalls[1]?.fail(
      serverError(ErrorCode.INTERNAL, {}, "b".repeat(32)),
    );
    await s.flush();
    expect(screen.getAllByRole("alert")).toHaveLength(2);
    const ofTricks = within(ownContainer(tricksBox())).getAllByRole("alert");
    const ofRoundEnd = within(ownContainer(roundEndBox())).getAllByRole(
      "alert",
    );
    expect(ofTricks).toHaveLength(1);
    expect(ofRoundEnd).toHaveLength(1);
    expect(ofTricks[0]).not.toBe(ofRoundEnd[0]);
    expect(
      within(ofTricks[0] as HTMLElement).getByText("a".repeat(32)),
    ).toBeTruthy();
    expect(
      within(ofRoundEnd[0] as HTMLElement).getByText("b".repeat(32)),
    ).toBeTruthy();
  });

  it("goes from under the theme when an account message moves the theme", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    s.users.send({
      message: {
        case: "account",
        value: {
          user: aUser(),
          settings: someSettings({ theme: Theme.OLDTIME }),
        },
      },
    });
    await s.flush();
    expect(screen.queryAllByRole("alert")).toHaveLength(0);
  });

  it("stays under the theme when an account message moves only the language", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    s.users.send({
      message: {
        case: "account",
        value: {
          user: aUser(),
          settings: someSettings({ locale: Locale.EN_GB }),
        },
      },
    });
    await s.flush();
    const alerts = screen.getAllByRole("alert");
    expect(alerts).toHaveLength(1);
    expect(card(t("settings.theme.title")).contains(alerts[0] ?? null)).toBe(
      true,
    );
  });

  it("stays when another setting changes, and goes when its own setting changes", async () => {
    const s = appSetup();
    await s.load();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    await s.press(confirmSwitch());
    s.settingCalls[1]?.answer();
    await s.flush();
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    // The theme shown is the standard one again: pressing it is no change.
    await s.press(
      within(
        screen.getByRole("group", { name: t("settings.theme.title") }),
      ).getByRole("button", {
        name: new RegExp(`^${escape(t("settings.theme.standard.label"))}`),
      }),
    );
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    await s.press(themeButton("high_roller"));
    expect(screen.queryAllByRole("alert")).toHaveLength(0);
  });
});

describe("the display name", () => {
  it("is named in a notice once the server answers with the user", async () => {
    const s = appSetup();
    await s.load();
    await saveName(s, "Grace");
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(0);
    s.nameCalls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(1);
  });

  it("raises no toast when the save fails", async () => {
    const s = appSetup();
    await s.load();
    await saveName(s, "Grace");
    s.nameCalls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(0);
    expect(within(region()).queryAllByRole("alert")).toHaveLength(0);
  });

  it("removes its saved notice when a later save fails, showing the error under the field only", async () => {
    const s = appSetup();
    await s.load();
    await saveName(s, "Grace");
    s.nameCalls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(1);
    await saveName(s, "Hopper");
    s.nameCalls[1]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(0);
    expect(within(region()).queryAllByRole("alert")).toHaveLength(0);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
  });

  it("stays when a setting is saved, and is replaced by the next name saved", async () => {
    const s = appSetup();
    await s.load();
    await saveName(s, "Grace");
    s.nameCalls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    await s.press(themeButton("oldtime"));
    s.settingCalls[0]?.answer();
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(1);
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);

    await saveName(s, "Hopper");
    s.nameCalls[1]?.answer(aUser({ displayName: "Hopper" }));
    await s.flush();
    expect(statusOf(t("notice.saved.displayName"))).toHaveLength(1);
    expect(statusOf(t("notice.saved.theme"))).toHaveLength(1);
  });
});
