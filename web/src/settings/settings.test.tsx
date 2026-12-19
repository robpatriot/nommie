// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { createTranslator } from "use-intl";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  ColourScheme,
  Locale,
  Theme,
  type SetSettingRequest,
  type Settings,
  type User,
} from "../gen/nommie/v1/user_pb";
import type { Locale as LocaleCode } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import {
  createMemoryStorage,
  createThrowingStorage,
} from "../test/memoryStorage";
import { renderApp, t } from "../test/renderApp";

const SCHEME_KEY = "nommie.colour_scheme";
const LOCALE_KEY = "nommie.locale";
const THEME_KEY = "nommie.theme";

afterEach(() => {
  document.documentElement.removeAttribute("data-scheme");
  document.documentElement.removeAttribute("data-theme");
});

const translator = (locale: LocaleCode) =>
  createTranslator({ locale, messages: MESSAGES[locale] });
const french = translator("fr-FR");

interface Call {
  readonly setting: SetSettingRequest["setting"];
  readonly answer: (settings: Settings | undefined) => void;
  readonly fail: (error: unknown) => void;
}

function setup(
  options: {
    settings?: Settings | null;
    getMe?: () => { user: User; settings?: Settings } | Promise<never>;
    path?: string;
    languages?: readonly string[];
    storage?: Storage;
    scheme?: "light" | "dark";
    name?: string;
  } = {},
) {
  const users: UserStreams = driveStreams();
  const calls: Call[] = [];
  const settings =
    options.settings === null
      ? undefined
      : (options.settings ?? someSettings());
  const server = createFakeServer({
    user: {
      getMe:
        options.getMe ??
        (() => ({
          user: aUser({ displayName: options.name ?? "Ada" }),
          settings,
        })),
      watchUser: users.handler,
      setSetting: (request) =>
        new Promise<{ settings: Settings | undefined }>((resolve, reject) => {
          calls.push({
            setting: request.setting,
            answer: (answered) => {
              resolve({ settings: answered });
            },
            fail: reject,
          });
        }),
    },
  });
  const app = renderApp({
    server,
    path: options.path ?? "/settings",
    languages: options.languages,
    storage: options.storage,
    scheme: options.scheme,
  });
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    server,
    users,
    calls,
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
    async account(value: { settings?: Settings; name?: string }) {
      await act(async () => {
        users.send({
          message: {
            case: "account",
            value: {
              user: aUser({ displayName: value.name ?? "Ada" }),
              settings: value.settings,
            },
          },
        });
        await settle();
      });
    },
    /** Every call sent so far, by the setting it names. */
    sent: () => calls.map((call) => call.setting),
  };
}

type Setup = ReturnType<typeof setup>;

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const starting = (text: string) => new RegExp(`^${escape(text)}`);
const isPressed = (button: Element) =>
  button.getAttribute("aria-pressed") === "true";

const scheme = (which: "light" | "dark" | "system", tr: typeof t = t) =>
  within(
    screen.getByRole("group", { name: tr("settings.colourScheme.title") }),
  ).getByRole("button", {
    name: starting(tr(`settings.colourScheme.${which}.label`)),
  });
const OWN: Record<LocaleCode, string> = {
  "en-GB": "English (UK)",
  "fr-FR": "Français",
  "de-DE": "Deutsch",
  "es-ES": "Español",
  "it-IT": "Italiano",
};
const language = (which: LocaleCode) =>
  within(
    screen.getByRole("group", { name: t("settings.language.title") }),
  ).getByRole("button", { name: starting(OWN[which]) });
const confirmSwitch = () => screen.getByRole("switch");
const field = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.pauses.length"));
const tricksBox = () =>
  screen.getByRole<HTMLInputElement>("checkbox", {
    name: t("settings.pauses.betweenTricks"),
  });
const roundBox = () =>
  screen.getByRole<HTMLInputElement>("checkbox", {
    name: t("settings.pauses.atRoundEnd"),
  });
/** The root's data-scheme; null when absent. The inline colour scheme must stay empty throughout. */
const rootScheme = () => {
  expect(document.documentElement.style.getPropertyValue("color-scheme")).toBe(
    "",
  );
  return document.documentElement.getAttribute("data-scheme");
};
const rootTheme = () => document.documentElement.getAttribute("data-theme");
const theme = (which: "standard" | "high_roller" | "oldtime") =>
  within(
    screen.getByRole("group", { name: t("settings.theme.title") }),
  ).getByRole("button", {
    name: starting(t(`settings.theme.${which}.label`)),
  });

const dark = (extra: Parameters<typeof someSettings>[0] = {}) =>
  someSettings({ colourScheme: ColourScheme.DARK, ...extra });
const light = (extra: Parameters<typeof someSettings>[0] = {}) =>
  someSettings({ colourScheme: ColourScheme.LIGHT, ...extra });

describe("the account from the server", () => {
  it("is replaced by an account message: the display name and the initials", async () => {
    const s = setup({ name: "Ada Lovelace" });
    await s.load();
    expect(
      screen.getByRole("button", {
        name: t("header.account.menu", { name: "Ada Lovelace" }),
      }).textContent,
    ).toBe("AL");

    await s.account({ name: "Grace Hopper", settings: someSettings() });
    const button = screen.getByRole("button", {
      name: t("header.account.menu", { name: "Grace Hopper" }),
    });
    expect(button.textContent).toBe("GH");
    fireEvent.click(button);
    expect(screen.getByText("Grace Hopper")).toBeTruthy();
  });

  it("puts into force another setting, which the page's control shows", async () => {
    const s = setup();
    await s.load();
    await s.account({
      settings: someSettings({
        colourScheme: ColourScheme.DARK,
        confirmCardPlay: false,
        pauseMs: 4500,
        pauseBetweenTricks: false,
        pauseAtRoundEnd: false,
      }),
    });
    expect(isPressed(scheme("dark"))).toBe(true);
    expect(isPressed(scheme("system"))).toBe(false);
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");
    expect(field().value).toBe("4.5");
    expect(tricksBox().checked).toBe(false);
    expect(roundBox().checked).toBe(false);
  });

  it("leaves the settings as they were when an account message has no settings, and replaces the user", async () => {
    const s = setup({
      settings: dark({ confirmCardPlay: false, pauseMs: 5000 }),
    });
    await s.load();
    await s.account({ name: "Grace Hopper" });
    expect(isPressed(scheme("dark"))).toBe(true);
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");
    expect(field().value).toBe("5");
    expect(
      screen.getByRole("button", {
        name: t("header.account.menu", { name: "Grace Hopper" }),
      }).textContent,
    ).toBe("GH");
  });
});

describe("changing a setting", () => {
  it("shows the new value at once and sends one call naming that setting alone", async () => {
    const s = setup();
    await s.load();
    await s.press(scheme("dark"));
    // Unanswered, and already shown.
    expect(isPressed(scheme("dark"))).toBe(true);
    expect(isPressed(scheme("system"))).toBe(false);
    expect(s.sent()).toEqual([
      { case: "colourScheme", value: ColourScheme.DARK },
    ]);
  });

  it("sends nothing for the option already in force", async () => {
    const s = setup({ settings: dark({ locale: Locale.FR_FR }) });
    await s.load();
    await s.press(
      within(
        screen.getByRole("group", {
          name: french("settings.colourScheme.title"),
        }),
      ).getByRole("button", {
        name: starting(french("settings.colourScheme.dark.label")),
      }),
    );
    await s.press(
      within(
        screen.getByRole("group", { name: french("settings.language.title") }),
      ).getByRole("button", { name: starting("Français") }),
    );
    expect(s.calls).toHaveLength(0);
  });

  describe("again while the call is unanswered", () => {
    it("sends nothing until the answer, then one call with the newest value", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      expect(s.sent()).toHaveLength(1);

      s.calls[0]?.answer(dark());
      await s.flush();
      expect(s.sent()).toEqual([
        { case: "colourScheme", value: ColourScheme.DARK },
        { case: "colourScheme", value: ColourScheme.LIGHT },
      ]);
      expect(isPressed(scheme("light"))).toBe(true);
    });

    it("sends two calls for dark, light and system: dark, then system", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      await s.press(scheme("system"));
      expect(s.sent()).toHaveLength(1);

      s.calls[0]?.answer(dark());
      await s.flush();
      expect(s.sent()).toEqual([
        { case: "colourScheme", value: ColourScheme.DARK },
        { case: "colourScheme", value: ColourScheme.SYSTEM },
      ]);
    });

    it("sends one call for dark, light and dark", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      await s.press(scheme("dark"));

      s.calls[0]?.answer(dark());
      await s.flush();
      expect(s.sent()).toEqual([
        { case: "colourScheme", value: ColourScheme.DARK },
      ]);
      expect(isPressed(scheme("dark"))).toBe(true);
    });

    it("goes one call at a time: the second goes only after the first answers", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      s.calls[0]?.answer(dark());
      await s.flush();
      expect(s.calls).toHaveLength(2);
      await s.press(scheme("system"));
      expect(s.calls).toHaveLength(2);
      s.calls[1]?.answer(light());
      await s.flush();
      expect(s.calls).toHaveLength(3);
      expect(s.sent()[2]).toEqual({
        case: "colourScheme",
        value: ColourScheme.SYSTEM,
      });
    });
  });

  describe("while a call is unanswered", () => {
    it("is not changed by an account message naming another value, but the message's other settings are shown", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.account({ settings: light({ pauseMs: 5000 }) });
      expect(isPressed(scheme("dark"))).toBe(true);
      expect(isPressed(scheme("light"))).toBe(false);
      expect(field().value).toBe("5");
    });

    it("is not changed by such a message while a newer value waits either", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      await s.account({ settings: someSettings({ confirmCardPlay: false }) });
      expect(isPressed(scheme("light"))).toBe(true);
      expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");
    });
  });

  describe("once its last call has answered", () => {
    it("shows the answer when the account message came before it", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.account({ settings: light() });
      s.calls[0]?.answer(dark());
      await s.flush();
      expect(isPressed(scheme("dark"))).toBe(true);
    });

    it("shows the account message when it came after the answer", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      s.calls[0]?.answer(dark());
      await s.flush();
      expect(isPressed(scheme("dark"))).toBe(true);

      await s.account({ settings: light() });
      expect(isPressed(scheme("light"))).toBe(true);
      expect(isPressed(scheme("dark"))).toBe(false);
    });

    it("shows what the answer says, which may differ from what was asked", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      s.calls[0]?.answer(light({ pauseMs: 7000 }));
      await s.flush();
      expect(isPressed(scheme("light"))).toBe(true);
      expect(field().value).toBe("7");
    });
  });

  it("leaves the server's settings as they were when the answer has no settings", async () => {
    const s = setup({ settings: someSettings({ pauseMs: 5000 }) });
    await s.load();
    await s.press(scheme("dark"));
    expect(isPressed(scheme("dark"))).toBe(true);
    s.calls[0]?.answer(undefined);
    await s.flush();
    // The call has answered: the server's previous value shows.
    expect(isPressed(scheme("system"))).toBe(true);
    expect(isPressed(scheme("dark"))).toBe(false);
    expect(field().value).toBe("5");
    expect(s.calls).toHaveLength(1);
  });

  describe("when the call fails", () => {
    it("puts the setting back to the server's, drops the value waiting, and raises one error toast", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(scheme("light"));
      s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
      await s.flush();

      expect(isPressed(scheme("system"))).toBe(true);
      expect(isPressed(scheme("light"))).toBe(false);
      expect(s.calls).toHaveLength(1);
      expect(screen.getAllByRole("alert")).toHaveLength(1);
    });

    it("goes back to the value an account message gave meanwhile", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.account({ settings: light() });
      expect(isPressed(scheme("dark"))).toBe(true);
      s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
      await s.flush();
      expect(isPressed(scheme("light"))).toBe(true);
    });

    it("leaves a setting changed meanwhile alone, and can be tried again", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      await s.press(confirmSwitch());
      s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
      await s.flush();
      expect(isPressed(scheme("system"))).toBe(true);
      expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");

      await s.press(scheme("dark"));
      expect(s.calls).toHaveLength(3);
    });

    it("raises no toast for UNAUTHENTICATED, and ends the session", async () => {
      const s = setup();
      await s.load();
      await s.press(scheme("dark"));
      s.calls[0]?.fail(serverError(ErrorCode.UNAUTHENTICATED));
      await s.flush();
      expect(await screen.findByText(t("signIn.prompt"))).toBeTruthy();
      expect(screen.queryByRole("alert")).toBeNull();
    });
  });

  it("does not make changes to different settings wait for each other", async () => {
    const s = setup();
    await s.load();
    await s.press(scheme("dark"));
    await s.press(confirmSwitch());
    await s.press(tricksBox());
    expect(s.sent()).toEqual([
      { case: "colourScheme", value: ColourScheme.DARK },
      { case: "confirmCardPlay", value: false },
      { case: "pauseBetweenTricks", value: false },
    ]);
  });

  it("is not changed by an answer to a call sent before signing out", async () => {
    const storage = createMemoryStorage();
    const s = setup({ storage, languages: ["fr-FR"] });
    await s.load();
    await s.press(scheme("dark", french));
    expect(rootScheme()).toBe("dark");

    fireEvent.click(
      screen.getByRole("button", {
        name: french("header.account.menu", { name: "Ada" }),
      }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: french("header.signOut") }),
    );
    await screen.findByText(french("signIn.prompt"));
    expect(rootScheme()).toBeNull();

    s.calls[0]?.answer(dark({ locale: Locale.DE_DE }));
    await s.flush();
    expect(rootScheme()).toBeNull();
    expect(storage.getItem(SCHEME_KEY)).toBeNull();
    expect(storage.getItem(LOCALE_KEY)).toBeNull();
    expect(screen.getByText(french("signIn.prompt"))).toBeTruthy();
    expect(document.documentElement.lang).toBe("fr-FR");
  });
});

describe("the language", () => {
  it("shows every word in the locale in force, and the document's lang", async () => {
    const s = setup({
      settings: someSettings({ locale: Locale.FR_FR }),
      languages: ["en-GB"],
    });
    await s.load();
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(
      french("settings.title"),
    );
    expect(document.documentElement.lang).toBe("fr-FR");
    expect(screen.queryByText(t("settings.confirmCardPlay.title"))).toBeNull();
  });

  it("follows the browser's languages with browser in force", async () => {
    const s = setup({ languages: ["it-IT", "en-GB"] });
    await s.load();
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(
      translator("it-IT")("settings.title"),
    );
    expect(document.documentElement.lang).toBe("it-IT");
  });

  it("changes with no reload when the person presses another", async () => {
    const s = setup();
    await s.load();
    await s.press(language("de-DE"));
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(
      translator("de-DE")("settings.title"),
    );
    expect(document.documentElement.lang).toBe("de-DE");
  });

  it("changes with no reload on the page that is open, when the stream says so", async () => {
    const s = setup({ path: "/" });
    await screen.findByRole("heading", { name: t("lobby.hero.title") });
    await vi.waitFor(() => {
      expect(s.users.open()).toBe(1);
    });
    await s.account({ settings: someSettings({ locale: Locale.ES_ES }) });
    expect(
      screen.getByRole("heading", {
        name: translator("es-ES")("lobby.hero.title"),
      }),
    ).toBeTruthy();
    expect(document.documentElement.lang).toBe("es-ES");

    await s.account({ settings: someSettings({ locale: Locale.BROWSER }) });
    expect(document.documentElement.lang).toBe("en-GB");
    expect(
      screen.getByRole("heading", { name: t("lobby.hero.title") }),
    ).toBeTruthy();
  });
});

describe("the colour scheme", () => {
  it.each([
    ["dark", ColourScheme.DARK],
    ["light", ColourScheme.LIGHT],
  ] as const)("is set on the root with %s in force", async (word, value) => {
    const s = setup({ settings: someSettings({ colourScheme: value }) });
    await s.load();
    expect(rootScheme()).toBe(word);
  });

  it("is not set with system in force", async () => {
    const s = setup();
    await s.load();
    expect(rootScheme()).toBeNull();
  });

  it("follows every change with no reload: the person's own and the stream's", async () => {
    const s = setup();
    await s.load();
    await s.press(scheme("dark"));
    expect(rootScheme()).toBe("dark");
    await s.press(scheme("light"));
    expect(rootScheme()).toBe("light");
    await s.press(scheme("system"));
    expect(rootScheme()).toBeNull();

    s.calls[0]?.answer(dark());
    await s.flush();
    s.calls[1]?.answer(someSettings());
    await s.flush();
    await s.account({ settings: dark() });
    expect(rootScheme()).toBe("dark");
    await s.account({ settings: someSettings() });
    expect(rootScheme()).toBeNull();
  });
});

describe("the theme", () => {
  it.each([
    ["high_roller", Theme.HIGH_ROLLER],
    ["oldtime", Theme.OLDTIME],
  ] as const)("is set on the root with %s in force", async (word, value) => {
    const s = setup({ settings: someSettings({ theme: value }) });
    await s.load();
    expect(rootTheme()).toBe(word);
  });

  it.each([
    ["standard", Theme.STANDARD],
    ["unspecified", Theme.UNSPECIFIED],
  ] as const)(
    "is not set on the root with %s in force",
    async (_what, value) => {
      const s = setup({ settings: someSettings({ theme: value }) });
      await s.load();
      expect(rootTheme()).toBeNull();
    },
  );

  it("follows every change with no reload: the person's own before the server answers, and the stream's", async () => {
    const s = setup();
    await s.load();
    await s.press(theme("high_roller"));
    expect(s.calls).toHaveLength(1);
    expect(rootTheme()).toBe("high_roller");
    await s.press(theme("oldtime"));
    expect(rootTheme()).toBe("oldtime");
    await s.press(theme("standard"));
    expect(rootTheme()).toBeNull();

    s.calls[0]?.answer(someSettings({ theme: Theme.HIGH_ROLLER }));
    await s.flush();
    s.calls[1]?.answer(someSettings({ theme: Theme.STANDARD }));
    await s.flush();
    expect(rootTheme()).toBeNull();

    await s.account({ settings: someSettings({ theme: Theme.OLDTIME }) });
    expect(rootTheme()).toBe("oldtime");
    await s.account({ settings: someSettings({ theme: Theme.HIGH_ROLLER }) });
    expect(rootTheme()).toBe("high_roller");
    await s.account({ settings: someSettings() });
    expect(rootTheme()).toBeNull();
  });

  it("leaves the colour scheme as it was when it changes, and the theme as it was when the colour scheme changes", async () => {
    const s = setup({
      settings: someSettings({
        colourScheme: ColourScheme.DARK,
        theme: Theme.OLDTIME,
      }),
    });
    await s.load();
    await s.press(theme("high_roller"));
    expect(rootScheme()).toBe("dark");
    expect(rootTheme()).toBe("high_roller");
    await s.press(scheme("light"));
    expect(rootScheme()).toBe("light");
    expect(rootTheme()).toBe("high_roller");
  });

  describe("when the call fails", () => {
    it("goes back to the server's on the page and on the root, and raises one error toast", async () => {
      const s = setup({ settings: someSettings({ theme: Theme.OLDTIME }) });
      await s.load();
      await s.press(theme("high_roller"));
      expect(rootTheme()).toBe("high_roller");
      s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
      await s.flush();

      expect(isPressed(theme("oldtime"))).toBe(true);
      expect(isPressed(theme("high_roller"))).toBe(false);
      expect(rootTheme()).toBe("oldtime");
      expect(screen.getAllByRole("alert")).toHaveLength(1);
    });

    it("goes back to Standard, with the attribute absent, when the server's theme was Standard", async () => {
      const s = setup();
      await s.load();
      await s.press(theme("oldtime"));
      s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
      await s.flush();
      expect(isPressed(theme("standard"))).toBe(true);
      expect(rootTheme()).toBeNull();
      expect(screen.getAllByRole("alert")).toHaveLength(1);
    });
  });
});

describe("the browser's copy", () => {
  it("holds the colour scheme and the locale shown, and each follows every change", async () => {
    const storage = createMemoryStorage();
    const s = setup({
      storage,
      settings: dark({ locale: Locale.FR_FR }),
    });
    await s.load();
    expect(storage.getItem(SCHEME_KEY)).toBe("dark");
    expect(storage.getItem(LOCALE_KEY)).toBe("fr-FR");

    await s.account({ settings: light({ locale: Locale.DE_DE }) });
    expect(storage.getItem(SCHEME_KEY)).toBe("light");
    expect(storage.getItem(LOCALE_KEY)).toBe("de-DE");

    await s.account({ settings: someSettings() });
    expect(storage.getItem(SCHEME_KEY)).toBeNull();
    expect(storage.getItem(LOCALE_KEY)).toBeNull();
  });

  it("holds the theme shown as high_roller or oldtime, following every change, and no entry for Standard", async () => {
    const storage = createMemoryStorage();
    const s = setup({
      storage,
      settings: someSettings({ theme: Theme.HIGH_ROLLER }),
    });
    await s.load();
    expect(storage.getItem(THEME_KEY)).toBe("high_roller");

    await s.account({ settings: someSettings({ theme: Theme.OLDTIME }) });
    expect(storage.getItem(THEME_KEY)).toBe("oldtime");

    await s.account({ settings: someSettings({ theme: Theme.STANDARD }) });
    expect(storage.getItem(THEME_KEY)).toBeNull();
    await s.account({ settings: someSettings({ theme: Theme.OLDTIME }) });
    await s.account({ settings: someSettings() });
    expect(storage.getItem(THEME_KEY)).toBeNull();
  });

  it("follows the person's own theme as shown, before the server answers", async () => {
    const storage = createMemoryStorage();
    const s = setup({ storage });
    await s.load();
    expect(storage.getItem(THEME_KEY)).toBeNull();
    await s.press(theme("oldtime"));
    expect(s.calls).toHaveLength(1);
    expect(storage.getItem(THEME_KEY)).toBe("oldtime");
    await s.press(theme("standard"));
    expect(storage.getItem(THEME_KEY)).toBeNull();
  });

  it("goes back with the theme when its call fails", async () => {
    const storage = createMemoryStorage();
    const s = setup({ storage });
    await s.load();
    await s.press(theme("oldtime"));
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL));
    await s.flush();
    expect(storage.getItem(THEME_KEY)).toBeNull();
  });

  it("follows the person's own change as shown, before the server answers", async () => {
    const storage = createMemoryStorage();
    const s = setup({ storage });
    await s.load();
    expect(storage.getItem(SCHEME_KEY)).toBeNull();
    await s.press(scheme("dark"));
    expect(storage.getItem(SCHEME_KEY)).toBe("dark");
    await s.press(language("it-IT"));
    expect(storage.getItem(LOCALE_KEY)).toBe("it-IT");
  });

  it("holds nothing for system, browser or Standard", async () => {
    const storage = createMemoryStorage();
    const s = setup({
      storage,
      settings: someSettings({ theme: Theme.STANDARD }),
    });
    await s.load();
    expect(storage.length).toBe(0);
  });

  describe("at the start", () => {
    const pending = (): Promise<never> => new Promise(() => undefined);

    it("gives the loading line in the locale it holds, and sets the colour scheme", async () => {
      const storage = createMemoryStorage({
        [LOCALE_KEY]: "fr-FR",
        [SCHEME_KEY]: "dark",
      });
      setup({ storage, getMe: pending });
      expect(await screen.findByText(french("loading"))).toBeTruthy();
      expect(rootScheme()).toBe("dark");
    });

    it("sets light too", () => {
      setup({
        storage: createMemoryStorage({ [SCHEME_KEY]: "light" }),
        getMe: pending,
      });
      expect(rootScheme()).toBe("light");
    });

    it.each(["high_roller", "oldtime"])(
      "sets the theme to %s, and no colour scheme",
      (word) => {
        setup({
          storage: createMemoryStorage({ [THEME_KEY]: word }),
          getMe: pending,
        });
        expect(rootTheme()).toBe(word);
        expect(rootScheme()).toBeNull();
      },
    );

    it.each([
      ["a code that is not a locale's", "xx-XX", "blue", "blue"],
      ["an empty entry", "", "", ""],
      ["the word of no choice", "browser", "system", "standard"],
      ["the wrong case", "FR-fr", "Dark", "Oldtime"],
      ["the wrong case in the other word", "FR-fr", "Dark", "High_Roller"],
    ])("ignores %s", async (_what, locale, colour, themeEntry) => {
      setup({
        storage: createMemoryStorage({
          [LOCALE_KEY]: locale,
          [SCHEME_KEY]: colour,
          [THEME_KEY]: themeEntry,
        }),
        getMe: pending,
      });
      expect(await screen.findByText(t("loading"))).toBeTruthy();
      expect(rootScheme()).toBeNull();
      expect(rootTheme()).toBeNull();
    });

    it("is replaced by what the server says", async () => {
      const storage = createMemoryStorage({
        [LOCALE_KEY]: "fr-FR",
        [SCHEME_KEY]: "dark",
        [THEME_KEY]: "oldtime",
      });
      const s = setup({
        storage,
        settings: light({ locale: Locale.DE_DE, theme: Theme.HIGH_ROLLER }),
      });
      await s.load();
      expect(rootScheme()).toBe("light");
      expect(storage.getItem(SCHEME_KEY)).toBe("light");
      expect(storage.getItem(LOCALE_KEY)).toBe("de-DE");
      expect(rootTheme()).toBe("high_roller");
      expect(storage.getItem(THEME_KEY)).toBe("high_roller");
      expect(document.documentElement.lang).toBe("de-DE");
    });

    it("is replaced by Standard when the server says so: no attribute and no entry", async () => {
      const storage = createMemoryStorage({ [THEME_KEY]: "oldtime" });
      const s = setup({ storage });
      await s.load();
      expect(rootTheme()).toBeNull();
      expect(storage.getItem(THEME_KEY)).toBeNull();
    });
  });

  describe("on becoming signed out", () => {
    const held = () =>
      createMemoryStorage({
        [LOCALE_KEY]: "de-DE",
        [SCHEME_KEY]: "dark",
        [THEME_KEY]: "oldtime",
      });

    function expectCleared(storage: Storage) {
      expect(storage.getItem(SCHEME_KEY)).toBeNull();
      expect(storage.getItem(LOCALE_KEY)).toBeNull();
      expect(storage.getItem(THEME_KEY)).toBeNull();
      expect(rootScheme()).toBeNull();
      expect(rootTheme()).toBeNull();
    }

    it("is by Sign out: the copy goes and the sign-in page is in the browser's language", async () => {
      const storage = held();
      const s = setup({
        storage,
        settings: dark({ locale: Locale.DE_DE, theme: Theme.OLDTIME }),
        languages: ["fr-FR"],
      });
      await s.load();
      expect(rootScheme()).toBe("dark");
      expect(rootTheme()).toBe("oldtime");
      fireEvent.click(
        screen.getByRole("button", {
          name: translator("de-DE")("header.account.menu", { name: "Ada" }),
        }),
      );
      fireEvent.click(
        screen.getByRole("button", {
          name: translator("de-DE")("header.signOut"),
        }),
      );
      await screen.findByText(french("signIn.prompt"));
      expectCleared(storage);
      expect(document.documentElement.lang).toBe("fr-FR");
    });

    it("is by GetMe failing with UNAUTHENTICATED", async () => {
      const storage = held();
      setup({
        storage,
        languages: ["fr-FR"],
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      });
      await screen.findByText(french("signIn.prompt"));
      expectCleared(storage);
    });

    it("is by the user stream failing with UNAUTHENTICATED", async () => {
      const storage = createMemoryStorage();
      const s = setup({
        storage,
        settings: dark({ locale: Locale.DE_DE, theme: Theme.HIGH_ROLLER }),
        languages: ["fr-FR"],
      });
      await s.load();
      expect(storage.getItem(SCHEME_KEY)).toBe("dark");
      expect(storage.getItem(THEME_KEY)).toBe("high_roller");
      expect(rootTheme()).toBe("high_roller");
      await act(async () => {
        s.users.fail(serverError(ErrorCode.UNAUTHENTICATED));
        await settle();
      });
      await screen.findByText(french("signIn.prompt"));
      expectCleared(storage);
    });

    it("is by SetSetting failing with UNAUTHENTICATED", async () => {
      const storage = createMemoryStorage();
      const s = setup({
        storage,
        settings: someSettings({ theme: Theme.OLDTIME }),
      });
      await s.load();
      await s.press(scheme("dark"));
      expect(storage.getItem(SCHEME_KEY)).toBe("dark");
      expect(storage.getItem(THEME_KEY)).toBe("oldtime");
      s.calls[0]?.fail(serverError(ErrorCode.UNAUTHENTICATED));
      await s.flush();
      await screen.findByText(t("signIn.prompt"));
      expectCleared(storage);
    });

    it("is not by a GetMe that fails for another reason: the copy and what it set stay", async () => {
      const storage = held();
      setup({
        storage,
        getMe: () => {
          throw serverError(ErrorCode.VALIDATION_ERROR);
        },
      });
      await vi.waitFor(() => {
        expect(screen.queryByText(translator("de-DE")("loading"))).toBeNull();
      });
      expect(storage.getItem(SCHEME_KEY)).toBe("dark");
      expect(storage.getItem(LOCALE_KEY)).toBe("de-DE");
      expect(storage.getItem(THEME_KEY)).toBe("oldtime");
      expect(rootScheme()).toBe("dark");
      expect(rootTheme()).toBe("oldtime");
    });
  });

  it("changes nothing else when the storage throws on every read and write", async () => {
    const s: Setup = setup({
      storage: createThrowingStorage(),
      settings: dark({ locale: Locale.FR_FR, theme: Theme.OLDTIME }),
    });
    await s.load();
    expect(rootScheme()).toBe("dark");
    expect(rootTheme()).toBe("oldtime");
    expect(document.documentElement.lang).toBe("fr-FR");

    await s.account({
      settings: light({ locale: Locale.FR_FR, theme: Theme.HIGH_ROLLER }),
    });
    expect(rootScheme()).toBe("light");
    expect(rootTheme()).toBe("high_roller");

    const button = within(
      screen.getByRole("group", {
        name: french("settings.colourScheme.title"),
      }),
    ).getByRole("button", {
      name: starting(french("settings.colourScheme.dark.label")),
    });
    await s.press(button);
    expect(s.sent()).toEqual([
      { case: "colourScheme", value: ColourScheme.DARK },
    ]);
    expect(rootScheme()).toBe("dark");

    await s.press(
      within(
        screen.getByRole("group", { name: french("settings.theme.title") }),
      ).getByRole("button", {
        name: starting(french("settings.theme.oldtime.label")),
      }),
    );
    expect(s.sent()[1]).toEqual({ case: "theme", value: Theme.OLDTIME });
    expect(rootTheme()).toBe("oldtime");
  });

  it("starts with a storage that throws", async () => {
    const s = setup({ storage: createThrowingStorage() });
    await s.load();
    expect(isPressed(scheme("system"))).toBe(true);
  });
});
