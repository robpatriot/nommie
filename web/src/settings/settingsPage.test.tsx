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
import { LOCALES } from "../i18n/locale";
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

const TRACE = "fedcba9876543210fedcba9876543210";

afterEach(() => {
  delete document.documentElement.dataset.scheme;
  delete document.documentElement.dataset.theme;
});

interface Call {
  readonly setting: SetSettingRequest["setting"];
  readonly answer: (settings: Settings) => void;
  readonly fail: (error: unknown) => void;
}

/** The settings page. `settings` null is a server that sends none. */
async function open(
  options: { settings?: Settings | null; scheme?: "light" | "dark" } = {},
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
  const app = renderApp({ server, path: "/settings", scheme: options.scheme });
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
    sent: () => calls.map((call) => call.setting),
    async account(value: Settings) {
      users.send({
        message: {
          case: "account",
          value: { user: aUser(), settings: value },
        },
      });
      await flush();
    },
  };
}

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
/** An option's button, which its card's title and its own label name. */
const option = (title: string, label: string) =>
  within(screen.getByRole("group", { name: title })).getByRole("button", {
    name: new RegExp(`^${escape(label)}`),
  });
const isPressed = (button: Element) =>
  button.getAttribute("aria-pressed") === "true";

const scheme = (which: "light" | "dark" | "system") =>
  option(
    t("settings.colourScheme.title"),
    t(`settings.colourScheme.${which}.label`),
  );
const theme = (which: "standard" | "high_roller" | "oldtime") =>
  option(t("settings.theme.title"), t(`settings.theme.${which}.label`));
const language = (label: string) => option(t("settings.language.title"), label);
const confirmSwitch = () => screen.getByRole("switch");
const field = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.pauses.length"));
const box = (which: "betweenTricks" | "atRoundEnd") =>
  screen.getByRole<HTMLInputElement>("checkbox", {
    name: t(`settings.pauses.${which}`),
  });

const card = (title: string) => screen.getByRole("region", { name: title });
/** What a checkbox shares with its failure and no other control. */
const around = (element: HTMLElement) => {
  const container = element.closest("label")?.parentElement;
  if (!container) throw new Error("no container");
  return container;
};
const corner = () => screen.getByRole("region", { name: t("toast.region") });

const type = (text: string) => {
  fireEvent.change(field(), { target: { value: text } });
};
const enter = () => fireEvent.keyDown(field(), { key: "Enter" });
const leave = () => fireEvent.blur(field());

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
])("the defaults are shown for %s", async (_what, settings) => {
  await open({ settings });
  expect(isPressed(scheme("system"))).toBe(true);
  expect(isPressed(theme("standard"))).toBe(true);
  expect(isPressed(language(t("settings.language.browser.label")))).toBe(true);
  expect(confirmSwitch().getAttribute("aria-checked")).toBe("true");
  expect(field().value).toBe("2");
  expect(box("betweenTricks").checked).toBe(true);
  expect(box("atRoundEnd").checked).toBe(true);
});

interface Control {
  readonly sends: SetSettingRequest["setting"];
  /** Changes the setting from its default. */
  readonly use: () => void;
  /** Whether the control shows the changed value. */
  readonly changed: () => boolean;
  /** The part of the page that holds this control's failure, and no other's. */
  readonly own: () => HTMLElement;
}

const CONTROLS: Control[] = [
  {
    sends: { case: "colourScheme", value: ColourScheme.DARK },
    use: () => fireEvent.click(scheme("dark")),
    changed: () => isPressed(scheme("dark")) && !isPressed(scheme("system")),
    own: () => card(t("settings.colourScheme.title")),
  },
  {
    sends: { case: "theme", value: Theme.OLDTIME },
    use: () => fireEvent.click(theme("oldtime")),
    changed: () => isPressed(theme("oldtime")) && !isPressed(theme("standard")),
    own: () => card(t("settings.theme.title")),
  },
  {
    sends: { case: "locale", value: Locale.EN_GB },
    use: () => fireEvent.click(language(t("settings.language.own.en-GB"))),
    changed: () => isPressed(language(t("settings.language.own.en-GB"))),
    own: () => card(t("settings.language.title")),
  },
  {
    sends: { case: "confirmCardPlay", value: false },
    use: () => fireEvent.click(confirmSwitch()),
    changed: () => confirmSwitch().getAttribute("aria-checked") === "false",
    own: () => card(t("settings.confirmCardPlay.title")),
  },
  {
    sends: { case: "pauseMs", value: 7000 },
    use: () => {
      type("7");
      enter();
    },
    changed: () => field().value === "7",
    own: () => field().parentElement as HTMLElement,
  },
  {
    sends: { case: "pauseBetweenTricks", value: false },
    use: () => fireEvent.click(box("betweenTricks")),
    changed: () => !box("betweenTricks").checked,
    own: () => around(box("betweenTricks")),
  },
  {
    sends: { case: "pauseAtRoundEnd", value: false },
    use: () => fireEvent.click(box("atRoundEnd")),
    changed: () => !box("atRoundEnd").checked,
    own: () => around(box("atRoundEnd")),
  },
];

describe.each(CONTROLS)("the control of $sends.case", (control) => {
  it("sends its setting alone, shows it at once, and is named in a notice once stored", async () => {
    const s = await open();
    control.use();
    await s.flush();
    expect(s.sent()).toEqual([control.sends]);
    expect(control.changed()).toBe(true);
    expect(within(corner()).queryByRole("status")).toBeNull();

    const { case: name, value } = control.sends;
    s.calls[0]?.answer(someSettings({ [name as string]: value }));
    await s.flush();
    expect(control.changed()).toBe(true);
    expect(within(corner()).getByRole("status").textContent).toContain(
      t(`notice.saved.${name as Exclude<typeof name, undefined>}`),
    );
  });

  it("shows its failure beside itself, with the trace id and no toast", async () => {
    const s = await open();
    control.use();
    await s.flush();
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    const alert = screen.getByRole("alert");
    expect(control.own().contains(alert)).toBe(true);
    expect(within(alert).getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(within(alert).getByText(TRACE)).toBeTruthy();
    expect(corner().contains(alert)).toBe(false);
  });
});

it("the option in force sends nothing when pressed", async () => {
  const s = await open({ settings: someSettings({ theme: Theme.OLDTIME }) });
  fireEvent.click(theme("oldtime"));
  await s.flush();
  expect(s.calls).toHaveLength(0);
});

it("the colour scheme card says which scheme the device gives while system is in force, and follows the device", async () => {
  const s = await open({ scheme: "dark" });
  const line = (which: "light" | "dark") =>
    screen.queryByText(
      t("settings.colourScheme.usingSystem", {
        scheme: t(`settings.colourScheme.${which}.label`),
      }),
    );
  expect(line("dark")).toBeTruthy();
  s.setScheme("light");
  expect(line("light")).toBeTruthy();
  expect(line("dark")).toBeNull();
  fireEvent.click(scheme("dark"));
  await s.flush();
  expect(line("light")).toBeNull();
});

it("the language card reads each language's own name, whatever language is shown, with its name in that language beneath", async () => {
  await open({ settings: someSettings({ locale: Locale.FR_FR }) });
  const french = createTranslator({
    locale: "fr-FR",
    messages: MESSAGES["fr-FR"],
  });
  for (const locale of LOCALES) {
    const own = t(`settings.language.own.${locale}`);
    expect(
      option(french("settings.language.title"), own).textContent,
    ).toContain(own + french(`settings.language.name.${locale}`));
  }
});

describe("the pause length field", () => {
  it("sends the length on leaving the field, and only once when Enter came first", async () => {
    const s = await open();
    type("1,5");
    leave();
    await s.flush();
    expect(s.sent()).toEqual([{ case: "pauseMs", value: 1500 }]);
    expect(field().value).toBe("1.5");
    s.calls[0]?.answer(someSettings({ pauseMs: 1500 }));
    await s.flush();

    type("4");
    enter();
    leave();
    await s.flush();
    expect(s.calls).toHaveLength(2);
  });

  it("flags text that is no length, says what is accepted and sends nothing, until the next edit", async () => {
    const s = await open();
    type("11");
    enter();
    await s.flush();
    expect(s.calls).toHaveLength(0);
    expect(field().value).toBe("11");
    expect(field().getAttribute("aria-invalid")).toBe("true");
    const message = screen.getByText(t("settings.pauses.invalid"));
    expect(message.id).not.toBe("");
    expect(
      (field().getAttribute("aria-describedby") ?? "").split(" "),
    ).toContain(message.id);

    type("1");
    expect(field().getAttribute("aria-invalid")).toBeNull();
    expect(screen.queryByText(t("settings.pauses.invalid"))).toBeNull();
  });

  it("follows the server, but keeps text not yet committed", async () => {
    const s = await open();
    await s.account(someSettings({ pauseMs: 4500 }));
    expect(field().value).toBe("4.5");
    type("3");
    await s.account(someSettings({ pauseMs: 6000 }));
    expect(field().value).toBe("3");
  });
});
