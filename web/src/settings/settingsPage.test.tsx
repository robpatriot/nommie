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
import { renderApp, t } from "../test/renderApp";

afterEach(() => {
  document.documentElement.removeAttribute("data-scheme");
  delete document.documentElement.dataset.theme;
});

const translator = (locale: LocaleCode) =>
  createTranslator({ locale, messages: MESSAGES[locale] });

interface Call {
  readonly setting: SetSettingRequest["setting"];
  readonly answer: (settings: Settings) => void;
  readonly fail: (error: unknown) => void;
}

function setup(
  options: {
    settings?: Settings | null;
    path?: string;
    languages?: readonly string[];
    scheme?: "light" | "dark";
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
      getMe: () => ({ user: aUser(), settings }),
      watchUser: users.handler,
      setSetting: (request) =>
        new Promise<{ settings: Settings }>((resolve, reject) => {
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
  };
}

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const starting = (text: string) => new RegExp(`^${escape(text)}`);
const pressed = (button: Element) => button.getAttribute("aria-pressed");

const schemeGroup = () =>
  screen.getByRole("group", { name: t("settings.colourScheme.title") });
const schemeButton = (which: "light" | "dark" | "system") =>
  within(schemeGroup()).getByRole("button", {
    name: starting(t(`settings.colourScheme.${which}.label`)),
  });
const themeGroup = () =>
  screen.getByRole("group", { name: t("settings.theme.title") });
const THEME_KEYS = ["standard", "high_roller", "oldtime"] as const;
const themeButton = (which: (typeof THEME_KEYS)[number]) =>
  within(themeGroup()).getByRole("button", {
    name: starting(t(`settings.theme.${which}.label`)),
  });
const languageGroup = () =>
  screen.getByRole("group", { name: t("settings.language.title") });
const OWN_NAMES: Record<LocaleCode, string> = {
  "en-GB": "English (UK)",
  "fr-FR": "Français",
  "de-DE": "Deutsch",
  "es-ES": "Español",
  "it-IT": "Italiano",
};
const languageButton = (which: LocaleCode | "browser") =>
  within(languageGroup()).getByRole("button", {
    name: starting(
      which === "browser"
        ? t("settings.language.browser.label")
        : OWN_NAMES[which],
    ),
  });
const confirmSwitch = () => screen.getByRole("switch");
const card = (title: string) => {
  const section = screen
    .getByRole("heading", { level: 2, name: title })
    .closest("section");
  if (!section) throw new Error(`no card titled ${title}`);
  return section;
};
/** The pause length field, whatever language is shown. */
const field = () =>
  within(card(t("settings.pauses.title"))).getByRole<HTMLInputElement>(
    "textbox",
  );
const tricksBox = () =>
  screen.getByRole<HTMLInputElement>("checkbox", {
    name: t("settings.pauses.betweenTricks"),
  });
const roundBox = () =>
  screen.getByRole<HTMLInputElement>("checkbox", {
    name: t("settings.pauses.atRoundEnd"),
  });

describe("the page", () => {
  it("has the heading Settings and seven cards in order: display name, colour scheme, theme, language, card confirmation, pauses, signed-in devices", async () => {
    const s = setup();
    await s.load();
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe(
      t("settings.title"),
    );
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((each) => each.textContent),
    ).toEqual([
      t("settings.displayName.title"),
      t("settings.colourScheme.title"),
      t("settings.theme.title"),
      t("settings.language.title"),
      t("settings.confirmCardPlay.title"),
      t("settings.pauses.title"),
      t("settings.signOutEverywhere.title"),
    ]);
  });

  it("is not shown to someone signed out", async () => {
    const server = createFakeServer({
      user: {
        getMe: () => {
          throw serverError(ErrorCode.UNAUTHENTICATED);
        },
      },
    });
    renderApp({ server, path: "/settings" });
    await screen.findByText(t("signIn.prompt"));
    expect(
      screen.queryByRole("heading", { name: t("settings.title") }),
    ).toBeNull();
  });

  it("disables no control and says nothing of saving, even with a call unanswered", async () => {
    const s = setup();
    await s.load();
    await s.press(schemeButton("dark"));
    await s.press(confirmSwitch());
    await s.press(tricksBox());
    expect(s.calls).toHaveLength(3);
    const nameCard = card(t("settings.displayName.title"));
    for (const control of [
      ...screen.getAllByRole("button"),
      ...screen.getAllByRole("checkbox"),
      ...screen.getAllByRole("textbox"),
      ...screen.getAllByRole("switch"),
    ].filter((each) => !nameCard.contains(each))) {
      expect((control as HTMLButtonElement).disabled).toBe(false);
    }
    expect(screen.queryByText(/saving/i)).toBeNull();
  });
});

describe("the defaults", () => {
  it.each([
    ["no settings", null],
    [
      "settings whose enums are unspecified",
      someSettings({
        colourScheme: ColourScheme.UNSPECIFIED,
        theme: Theme.UNSPECIFIED,
        locale: Locale.UNSPECIFIED,
      }),
    ],
  ])("are shown for %s", async (_what, settings) => {
    const s = setup({ settings });
    await s.load();
    expect(pressed(schemeButton("system"))).toBe("true");
    expect(pressed(schemeButton("light"))).toBe("false");
    expect(pressed(schemeButton("dark"))).toBe("false");
    expect(pressed(themeButton("standard"))).toBe("true");
    expect(pressed(themeButton("high_roller"))).toBe("false");
    expect(pressed(themeButton("oldtime"))).toBe("false");
    expect(pressed(languageButton("browser"))).toBe("true");
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("true");
    expect(field().value).toBe("2");
    expect(tricksBox().checked).toBe(true);
    expect(roundBox().checked).toBe(true);
  });
});

describe("the colour scheme card", () => {
  it("has three buttons, with the one in force pressed", async () => {
    const s = setup({
      settings: someSettings({ colourScheme: ColourScheme.DARK }),
    });
    await s.load();
    expect(within(schemeGroup()).getAllByRole("button").map(pressed)).toEqual([
      "false",
      "true",
      "false",
    ]);
    expect(pressed(schemeButton("dark"))).toBe("true");
  });

  it.each([
    ["light", ColourScheme.LIGHT],
    ["dark", ColourScheme.DARK],
  ] as const)("sends colour_scheme %s when pressed", async (which, value) => {
    const s = setup();
    await s.load();
    await s.press(schemeButton(which));
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "colourScheme", value },
    ]);
  });

  it("sends colour_scheme system when system is pressed from dark", async () => {
    const s = setup({
      settings: someSettings({ colourScheme: ColourScheme.DARK }),
    });
    await s.load();
    await s.press(schemeButton("system"));
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "colourScheme", value: ColourScheme.SYSTEM },
    ]);
  });

  it("says which scheme the device gives while system is in force, and follows the device", async () => {
    const s = setup({ scheme: "dark" });
    await s.load();
    const line = (scheme: string) =>
      t("settings.colourScheme.usingSystem", { scheme });
    expect(
      screen.getByText(line(t("settings.colourScheme.dark.label"))),
    ).toBeTruthy();

    s.setScheme("light");
    expect(
      screen.getByText(line(t("settings.colourScheme.light.label"))),
    ).toBeTruthy();
    expect(
      screen.queryByText(line(t("settings.colourScheme.dark.label"))),
    ).toBeNull();

    s.setScheme("dark");
    expect(
      screen.getByText(line(t("settings.colourScheme.dark.label"))),
    ).toBeTruthy();
  });

  it.each([ColourScheme.LIGHT, ColourScheme.DARK])(
    "has no such line with light or dark in force (%i)",
    async (colourScheme) => {
      const s = setup({ settings: someSettings({ colourScheme }) });
      await s.load();
      expect(screen.queryByText(/Using your system default/)).toBeNull();
    },
  );

  it("shows the line again when system comes back into force", async () => {
    const s = setup({
      settings: someSettings({ colourScheme: ColourScheme.DARK }),
    });
    await s.load();
    await s.press(schemeButton("system"));
    expect(screen.getByText(/Using your system default/)).toBeTruthy();
  });
});

describe("the theme card", () => {
  it("is a group of three buttons in order, each named by its label and including its description, with no rule and no status line", async () => {
    const s = setup();
    await s.load();
    const group = themeGroup();
    const buttons = within(group).getAllByRole("button");
    expect(buttons).toHaveLength(3);
    // Nothing in the group but the buttons: no "or" rule between them.
    expect(group.children).toHaveLength(3);
    THEME_KEYS.forEach((which, i) => {
      const label = escape(t(`settings.theme.${which}.label`));
      const description = escape(t(`settings.theme.${which}.description`));
      const named = within(group).getByRole("button", {
        name: new RegExp(`^${label}.*${description}`),
      });
      expect(buttons.indexOf(named)).toBe(i);
    });
    // The group is the last thing in its card: no line of status under it.
    expect(group.closest("section")?.lastElementChild).toBe(group);
  });

  it.each([
    ["standard", Theme.STANDARD],
    ["high_roller", Theme.HIGH_ROLLER],
    ["oldtime", Theme.OLDTIME],
  ] as const)(
    "has %s pressed and the others not when it is in force",
    async (which, value) => {
      const s = setup({ settings: someSettings({ theme: value }) });
      await s.load();
      expect(within(themeGroup()).getAllByRole("button").map(pressed)).toEqual(
        THEME_KEYS.map((each) => (each === which ? "true" : "false")),
      );
    },
  );

  it.each([
    ["high_roller", Theme.HIGH_ROLLER],
    ["oldtime", Theme.OLDTIME],
  ] as const)(
    "sends theme %s alone when pressed, and shows it pressed before the call is answered",
    async (which, value) => {
      const s = setup();
      await s.load();
      await s.press(themeButton(which));
      expect(s.calls.map((call) => call.setting)).toEqual([
        { case: "theme", value },
      ]);
      expect(pressed(themeButton(which))).toBe("true");
      expect(pressed(themeButton("standard"))).toBe("false");
    },
  );

  it("sends theme standard when it is pressed from another theme", async () => {
    const s = setup({ settings: someSettings({ theme: Theme.OLDTIME }) });
    await s.load();
    await s.press(themeButton("standard"));
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "theme", value: Theme.STANDARD },
    ]);
    expect(pressed(themeButton("standard"))).toBe("true");
  });

  it("sends nothing when the theme in force is pressed", async () => {
    const s = setup({ settings: someSettings({ theme: Theme.HIGH_ROLLER }) });
    await s.load();
    await s.press(themeButton("high_roller"));
    expect(s.calls).toHaveLength(0);
  });

  it("sends nothing when standard is pressed with no theme from the server", async () => {
    const s = setup({ settings: null });
    await s.load();
    await s.press(themeButton("standard"));
    expect(s.calls).toHaveLength(0);
  });
});

describe("the language card", () => {
  it("has a button for each locale and for the browser, with the pressed one marked", async () => {
    const s = setup({
      settings: someSettings({ locale: Locale.EN_GB }),
      languages: ["de-DE"],
    });
    await s.load();
    const buttons = within(languageGroup()).getAllByRole("button");
    expect(buttons).toHaveLength(6);
    expect(pressed(languageButton("en-GB"))).toBe("true");
    expect(pressed(languageButton("browser"))).toBe("false");
    expect(pressed(languageButton("de-DE"))).toBe("false");
  });

  it("reads each language's own name with its name in English beneath", async () => {
    const s = setup();
    await s.load();
    const names = {
      "en-GB": "English",
      "fr-FR": "French",
      "de-DE": "German",
      "es-ES": "Spanish",
      "it-IT": "Italian",
    } as const;
    for (const [locale, name] of Object.entries(names)) {
      const button = languageButton(locale as LocaleCode);
      expect(
        within(button).getByText(OWN_NAMES[locale as LocaleCode]),
      ).toBeTruthy();
      expect(within(button).getByText(name)).toBeTruthy();
    }
  });

  it("reads each language's own name, whatever language is shown, with its name in that language beneath", async () => {
    const s = setup({ settings: someSettings({ locale: Locale.FR_FR }) });
    await s.load();
    const french = translator("fr-FR");
    for (const locale of Object.keys(OWN_NAMES) as LocaleCode[]) {
      const button = within(
        screen.getByRole("group", { name: french("settings.language.title") }),
      ).getByRole("button", { name: starting(OWN_NAMES[locale]) });
      expect(button.querySelector("[lang]")?.textContent).toBe(
        OWN_NAMES[locale],
      );
      expect(button.textContent).toContain(
        OWN_NAMES[locale] + french(`settings.language.name.${locale}`),
      );
    }
  });

  it.each([
    ["fr-FR", Locale.FR_FR],
    ["de-DE", Locale.DE_DE],
    ["es-ES", Locale.ES_ES],
    ["it-IT", Locale.IT_IT],
    ["en-GB", Locale.EN_GB],
  ] as const)("sends locale %s when pressed", async (which, value) => {
    const s = setup({ settings: someSettings({ locale: Locale.BROWSER }) });
    await s.load();
    await s.press(languageButton(which));
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "locale", value },
    ]);
  });

  it("sends locale browser when that is pressed from a locale", async () => {
    const s = setup({ settings: someSettings({ locale: Locale.DE_DE }) });
    await s.load();
    const german = translator("de-DE");
    await s.press(
      within(
        screen.getByRole("group", { name: german("settings.language.title") }),
      ).getByRole("button", {
        name: starting(german("settings.language.browser.label")),
      }),
    );
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "locale", value: Locale.BROWSER },
    ]);
  });

  it("names, with browser in force, the language the browser's languages give", async () => {
    const s = setup({ languages: ["fr-FR"] });
    await s.load();
    expect(
      screen.getByText(
        translator("fr-FR")("settings.language.usingBrowser", {
          language: "Français",
        }),
      ),
    ).toBeTruthy();
  });

  it("names it for another browser language too", async () => {
    const s = setup({ languages: ["it-IT", "en-GB"] });
    await s.load();
    expect(
      screen.getByText(
        translator("it-IT")("settings.language.usingBrowser", {
          language: "Italiano",
        }),
      ),
    ).toBeTruthy();
  });

  it("has no such line with a locale in force", async () => {
    const s = setup({
      settings: someSettings({ locale: Locale.EN_GB }),
      languages: ["fr-FR"],
    });
    await s.load();
    expect(screen.queryByText(/Using your device language/)).toBeNull();
  });
});

describe("the card confirmation card", () => {
  it("is a switch, checked when cards are confirmed, and says which way it stands", async () => {
    const s = setup();
    await s.load();
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("true");
    expect(
      screen.getByText(t("settings.confirmCardPlay.on.title")),
    ).toBeTruthy();
    expect(
      screen.getByText(t("settings.confirmCardPlay.on.description")),
    ).toBeTruthy();
    expect(
      screen.queryByText(t("settings.confirmCardPlay.off.title")),
    ).toBeNull();
  });

  it("sends the opposite value when pressed, and then says it stands the other way", async () => {
    const s = setup();
    await s.load();
    await s.press(confirmSwitch());
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "confirmCardPlay", value: false },
    ]);
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");
    expect(
      screen.getByText(t("settings.confirmCardPlay.off.title")),
    ).toBeTruthy();
    expect(
      screen.getByText(t("settings.confirmCardPlay.off.description")),
    ).toBeTruthy();
    expect(
      screen.queryByText(t("settings.confirmCardPlay.on.title")),
    ).toBeNull();
  });

  it("sends true when pressed while off", async () => {
    const s = setup({ settings: someSettings({ confirmCardPlay: false }) });
    await s.load();
    expect(confirmSwitch().getAttribute("aria-checked")).toBe("false");
    await s.press(confirmSwitch());
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "confirmCardPlay", value: true },
    ]);
  });
});

describe("the pauses card", () => {
  it("has a text field labelled with the length in seconds", async () => {
    const s = setup();
    await s.load();
    expect(
      screen.getByLabelText<HTMLInputElement>(t("settings.pauses.length")),
    ).toBe(field());
  });

  it("has the two checkboxes, ticked as the settings say", async () => {
    const s = setup({
      settings: someSettings({
        pauseBetweenTricks: false,
        pauseAtRoundEnd: true,
      }),
    });
    await s.load();
    expect(tricksBox().checked).toBe(false);
    expect(roundBox().checked).toBe(true);
  });

  it("sends pause_between_tricks when its box is changed", async () => {
    const s = setup();
    await s.load();
    await s.press(tricksBox());
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "pauseBetweenTricks", value: false },
    ]);
    expect(tricksBox().checked).toBe(false);
  });

  it("sends pause_at_round_end when its box is changed", async () => {
    const s = setup({ settings: someSettings({ pauseAtRoundEnd: false }) });
    await s.load();
    await s.press(roundBox());
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "pauseAtRoundEnd", value: true },
    ]);
    expect(roundBox().checked).toBe(true);
  });

  it.each([
    [2000, "en-GB", "2"],
    [1500, "en-GB", "1.5"],
    [0, "en-GB", "0"],
    [10000, "en-GB", "10"],
    [500, "en-GB", "0.5"],
    [1500, "fr-FR", "1,5"],
  ] as const)("shows %i ms as %j in %s", async (pauseMs, locale, text) => {
    const s = setup({
      settings: someSettings({
        pauseMs,
        locale: locale === "fr-FR" ? Locale.FR_FR : Locale.EN_GB,
      }),
    });
    await s.load();
    expect(field().value).toBe(text);
  });
});

describe("the pause length field", () => {
  const type = (text: string) => {
    fireEvent.change(field(), { target: { value: text } });
  };
  const enter = () => fireEvent.keyDown(field(), { key: "Enter" });
  const leave = () => fireEvent.blur(field());

  it.each([
    ["1.5", 1500],
    ["1,5", 1500],
    ["0", 0],
    ["10", 10000],
    ["7", 7000],
    ["0.3", 300],
  ])("sends %j as %i ms on Enter", async (text, ms) => {
    const s = setup();
    await s.load();
    type(text);
    enter();
    await s.flush();
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "pauseMs", value: ms },
    ]);
  });

  it.each([
    ["1.5", 1500],
    ["1,5", 1500],
    ["0", 0],
    ["10", 10000],
  ])("sends %j as %i ms on leaving the field", async (text, ms) => {
    const s = setup();
    await s.load();
    type(text);
    leave();
    await s.flush();
    expect(s.calls.map((call) => call.setting)).toEqual([
      { case: "pauseMs", value: ms },
    ]);
  });

  it("sends once when Enter is followed by leaving", async () => {
    const s = setup();
    await s.load();
    type("4");
    enter();
    leave();
    await s.flush();
    expect(s.calls).toHaveLength(1);
  });

  it.each(["2", "2.0", " 2 ", "02", "2,0"])(
    "sends nothing for %j, which gives the length in force",
    async (text) => {
      const s = setup();
      await s.load();
      type(text);
      enter();
      leave();
      await s.flush();
      expect(s.calls).toHaveLength(0);
      expect(field().getAttribute("aria-invalid")).toBeNull();
    },
  );

  it("reads a valid text back as the length, whether or not a call was sent", async () => {
    const s = setup();
    await s.load();
    type(" 1.5 ");
    enter();
    await s.flush();
    expect(field().value).toBe("1.5");

    type("02");
    enter();
    await s.flush();
    expect(field().value).toBe("2");
  });

  it.each(["", "abc", "1.25", "10.5", "11", "-1", ".5"])(
    "flags %j on Enter, keeps it, sends nothing and says what is accepted",
    async (text) => {
      const s = setup({ settings: someSettings({ pauseMs: 3000 }) });
      await s.load();
      type(text);
      enter();
      await s.flush();

      expect(s.calls).toHaveLength(0);
      expect(field().value).toBe(text);
      expect(field().getAttribute("aria-invalid")).toBe("true");
      const message = screen.getByText(t("settings.pauses.invalid"));
      expect(
        (field().getAttribute("aria-describedby") ?? "").split(" "),
      ).toContain(message.id);
      expect(message.id).not.toBe("");
    },
  );

  it.each(["abc", "11", ".5"])(
    "flags %j on leaving the field in the same way",
    async (text) => {
      const s = setup({ settings: someSettings({ pauseMs: 3000 }) });
      await s.load();
      type(text);
      leave();
      await s.flush();
      expect(s.calls).toHaveLength(0);
      expect(field().value).toBe(text);
      expect(field().getAttribute("aria-invalid")).toBe("true");
      expect(screen.getByText(t("settings.pauses.invalid"))).toBeTruthy();
    },
  );

  it("takes the mark and the message away at the next edit, and keeps the text", async () => {
    const s = setup();
    await s.load();
    type("abc");
    enter();
    expect(field().getAttribute("aria-invalid")).toBe("true");

    type("abcd");
    expect(field().getAttribute("aria-invalid")).toBeNull();
    expect(screen.queryByText(t("settings.pauses.invalid"))).toBeNull();
    expect(field().value).toBe("abcd");
  });

  it("keeps flagged text through a new length from the server and a change of language", async () => {
    const s = setup({
      settings: someSettings({ pauseMs: 3000, locale: Locale.EN_GB }),
    });
    await s.load();
    type("xyz");
    enter();
    await s.account({
      settings: someSettings({ pauseMs: 5000, locale: Locale.EN_GB }),
    });
    expect(field().value).toBe("xyz");
    await s.account({
      settings: someSettings({ pauseMs: 5000, locale: Locale.FR_FR }),
    });
    expect(field().value).toBe("xyz");
  });

  it("keeps text not yet committed through a new length from the server", async () => {
    const s = setup({ settings: someSettings({ pauseMs: 3000 }) });
    await s.load();
    type("4");
    await s.account({ settings: someSettings({ pauseMs: 6000 }) });
    expect(field().value).toBe("4");
  });

  it("follows a new length from the server when it holds none of the person's text", async () => {
    const s = setup({ settings: someSettings({ pauseMs: 3000 }) });
    await s.load();
    expect(field().value).toBe("3");
    await s.account({ settings: someSettings({ pauseMs: 4500 }) });
    expect(field().value).toBe("4.5");
  });

  it("follows a change of language when it holds none of the person's text", async () => {
    const s = setup({ settings: someSettings({ pauseMs: 1500 }) });
    await s.load();
    expect(field().value).toBe("1.5");
    await s.account({
      settings: someSettings({ pauseMs: 1500, locale: Locale.FR_FR }),
    });
    expect(field().value).toBe("1,5");
  });

  it("follows a new length again once the person's text has been committed", async () => {
    const s = setup({ settings: someSettings({ pauseMs: 3000 }) });
    await s.load();
    type("4");
    enter();
    await s.flush();
    s.calls[0]?.answer(someSettings({ pauseMs: 4000 }));
    await s.flush();
    await s.account({ settings: someSettings({ pauseMs: 8000 }) });
    expect(field().value).toBe("8");
  });

  it("shows the length in force at once, before the call answers", async () => {
    const s = setup();
    await s.load();
    type("3.5");
    enter();
    await s.flush();
    expect(s.calls).toHaveLength(1);
    expect(field().value).toBe("3.5");
  });

  it("is not disabled and takes a second change while its call is out", async () => {
    const s = setup();
    await s.load();
    type("3");
    enter();
    await s.flush();
    expect(field().disabled).toBe(false);
    type("5");
    enter();
    await s.flush();
    expect(s.calls).toHaveLength(1);
    expect(field().value).toBe("5");
  });
});
