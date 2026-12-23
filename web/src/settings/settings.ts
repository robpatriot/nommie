import { toApiError, type ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import {
  ColourScheme,
  Locale as LocaleSetting,
  type SetSettingRequest,
  type Settings,
  Theme,
} from "../gen/nommie/v1/user_pb";
import { LOCALES, type Locale } from "../i18n/locale";
import type { PauseSettings } from "../live/display";
import type { Toasts } from "../toast/toasts";

/** The settings as the page acts on them, with every choice resolved. */
export interface Shown {
  readonly colourScheme: "system" | "light" | "dark";
  readonly theme: "standard" | "high_roller" | "oldtime";
  readonly locale: "browser" | Locale;
  /** Whether a card is chosen first and then played by the strip's button. */
  readonly confirmCardPlay: boolean;
  /** How long a hold lasts, in milliseconds. */
  readonly pauseMs: number;
  readonly pauseBetweenTricks: boolean;
  readonly pauseAtRoundEnd: boolean;
}

/** One setting and its new value. */
export type Change = Exclude<SetSettingRequest["setting"], { case: undefined }>;

/**
 * Each setting's last failure to save, until it is next changed here or
 * its value on the server moves.
 */
export type Failures = Readonly<Partial<Record<Change["case"], ApiError>>>;

/**
 * The person's settings: the server's, with the page's own changes laid on
 * top until the server has answered for them. Created outside React, once.
 *
 * Only the server writes the server's settings: `GetMe`, an `account`
 * message, and the answer to `SetSetting`. A change is held for its one
 * setting until its last call answers, so a change shows at once and the
 * page's own change coming back on the stream cannot flick a control
 * pressed twice quickly back to its first value. Calls for one setting go
 * one at a time, and only the newest value waits to go.
 *
 * The colour scheme, the theme and the locale shown are copied to the browser's
 * storage while someone is signed in, as a hint for the moments before
 * `GetMe` answers on the next load; the store starts from that copy.
 */
export interface SettingsStore {
  /** The server's settings with the page's own changes laid on top. */
  readonly get: () => Shown;
  /** Each setting's last failure, a new object whenever one comes or goes. */
  readonly failures: () => Failures;
  readonly subscribe: (listener: () => void) => () => void;
  /**
   * What the server says: GetMe, whose missing settings mean the defaults,
   * or an account message.
   */
  readonly receive: (settings: Settings | undefined) => void;
  /**
   * The person's change: shown at once and sent, the setting's failure
   * cleared. Once stored it is named in a toast; a failure is kept in
   * `failures`, until the setting next changes here or on the server, and
   * removes the setting's toast.
   */
  readonly change: (change: Change) => void;
  /** Signed out: the defaults, nothing pending or failed, the copy removed. */
  readonly reset: () => void;
}

export const DEFAULT_SETTINGS: Shown = {
  colourScheme: "system",
  theme: "standard",
  locale: "browser",
  confirmCardPlay: true,
  pauseMs: 2000,
  pauseBetweenTricks: true,
  pauseAtRoundEnd: true,
};

/** The keys of the browser's copy. The script in index.html reads the first two. */
export const COLOUR_SCHEME_KEY = "nommie.colour_scheme";
export const THEME_KEY = "nommie.theme";
export const LOCALE_KEY = "nommie.locale";

/** The holds the settings ask for. */
export function pausesOf(shown: Shown): PauseSettings {
  return {
    seconds: shown.pauseMs / 1000,
    betweenTricks: shown.pauseBetweenTricks,
    endOfRound: shown.pauseAtRoundEnd,
  };
}

interface Pending {
  /** The change whose call is unanswered. */
  sent: Change;
  /** The newest change made since, which goes once the call answers. */
  waiting: Change | null;
}

export function createSettings(
  api: Api,
  toasts: Toasts,
  storage: Storage | null,
): SettingsStore {
  let server = fromCopy(storage);
  const pending = new Map<Change["case"], Pending>();
  let shown = server;
  // Whether the server has spoken since the last reset: only then is the
  // copy written.
  let signedIn = false;
  // Raised by each reset, so that an answer to a call made before it
  // changes nothing.
  let generation = 0;
  let failures: Failures = {};
  const listeners = new Set<() => void>();

  const notify = () => {
    for (const listener of listeners) {
      listener();
    }
  };

  const setFailure = (setting: Change["case"], error: ApiError | null) => {
    if (error === null && failures[setting] === undefined) return;
    const next: Partial<Record<Change["case"], ApiError>> = {};
    for (const [key, value] of Object.entries(failures) as [
      Change["case"],
      ApiError,
    ][]) {
      if (key !== setting) next[key] = value;
    }
    if (error !== null) next[setting] = error;
    failures = next;
    notify();
  };

  // A failure is about a value that did not land: once the server's value
  // for its setting moves, the change landed after all or a newer one
  // replaced it, and the failure is stale.
  const setServer = (next: Shown) => {
    const before = server;
    server = next;
    for (const setting of Object.keys(failures) as Change["case"][]) {
      if (before[setting] !== next[setting]) setFailure(setting, null);
    }
  };

  const compose = (): Shown => {
    let next = server;
    for (const { sent, waiting } of pending.values()) {
      next = applied(next, waiting ?? sent);
    }
    return next;
  };

  const publish = () => {
    const next = compose();
    if (signedIn) writeCopy(storage, next);
    // A new object only on a change: React compares what `get` returns.
    if (same(next, shown)) return;
    shown = next;
    notify();
  };

  const send = async (change: Change) => {
    const at = generation;
    try {
      const answer = await api.user.setSetting({ setting: change });
      if (at !== generation) return;
      // An answer without the settings leaves the server's as they were.
      if (answer.settings) setServer(resolved(answer.settings));
      const entry = pending.get(change.case);
      const next = entry?.waiting;
      if (entry && next && next.value !== change.value) {
        entry.sent = next;
        entry.waiting = null;
        void send(next);
      } else {
        pending.delete(change.case);
        toasts.showNotice({ key: "saved", setting: change.case });
      }
      publish();
    } catch (reason) {
      if (at !== generation) return;
      pending.delete(change.case);
      publish();
      const error = toApiError(reason, newTraceId());
      // Signed out: the session reacts, and says so itself.
      if (error.code === "UNAUTHENTICATED") return;
      // A change is sent only when the server's value differs, so a server
      // that holds it now stored it: the answer alone was lost.
      if (same(applied(server, change), server)) {
        toasts.showNotice({ key: "saved", setting: change.case });
        return;
      }
      toasts.clearSaved(change.case);
      setFailure(change.case, error);
    }
  };

  return {
    get: () => shown,
    failures: () => failures,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    receive(settings) {
      signedIn = true;
      setServer(resolved(settings));
      publish();
    },
    change(change) {
      // The value already shown is no change.
      if (same(applied(shown, change), shown)) return;
      setFailure(change.case, null);
      const entry = pending.get(change.case);
      if (entry) {
        entry.waiting = change;
      } else {
        pending.set(change.case, { sent: change, waiting: null });
        void send(change);
      }
      publish();
    },
    reset() {
      generation++;
      signedIn = false;
      pending.clear();
      server = DEFAULT_SETTINGS;
      removeCopy(storage);
      publish();
      failures = {};
      notify();
    },
  };
}

/** The server's settings, with a default for each it leaves unset. */
function resolved(settings: Settings | undefined): Shown {
  if (!settings) return DEFAULT_SETTINGS;
  return {
    colourScheme:
      colourSchemeOf(settings.colourScheme) ?? DEFAULT_SETTINGS.colourScheme,
    theme: themeOf(settings.theme) ?? DEFAULT_SETTINGS.theme,
    locale: localeOf(settings.locale) ?? DEFAULT_SETTINGS.locale,
    confirmCardPlay: settings.confirmCardPlay,
    pauseMs: settings.pauseMs,
    pauseBetweenTricks: settings.pauseBetweenTricks,
    pauseAtRoundEnd: settings.pauseAtRoundEnd,
  };
}

/** `shown` with one change made to it. */
function applied(shown: Shown, change: Change): Shown {
  switch (change.case) {
    case "colourScheme":
      return {
        ...shown,
        colourScheme: colourSchemeOf(change.value) ?? shown.colourScheme,
      };
    case "theme":
      return { ...shown, theme: themeOf(change.value) ?? shown.theme };
    case "locale":
      return { ...shown, locale: localeOf(change.value) ?? shown.locale };
    case "confirmCardPlay":
      return { ...shown, confirmCardPlay: change.value };
    case "pauseMs":
      return { ...shown, pauseMs: change.value };
    case "pauseBetweenTricks":
      return { ...shown, pauseBetweenTricks: change.value };
    case "pauseAtRoundEnd":
      return { ...shown, pauseAtRoundEnd: change.value };
  }
}

function same(a: Shown, b: Shown): boolean {
  return (
    a.colourScheme === b.colourScheme &&
    a.theme === b.theme &&
    a.locale === b.locale &&
    a.confirmCardPlay === b.confirmCardPlay &&
    a.pauseMs === b.pauseMs &&
    a.pauseBetweenTricks === b.pauseBetweenTricks &&
    a.pauseAtRoundEnd === b.pauseAtRoundEnd
  );
}

const COLOUR_SCHEMES: Partial<Record<ColourScheme, Shown["colourScheme"]>> = {
  [ColourScheme.SYSTEM]: "system",
  [ColourScheme.LIGHT]: "light",
  [ColourScheme.DARK]: "dark",
};

function colourSchemeOf(value: ColourScheme): Shown["colourScheme"] | null {
  return COLOUR_SCHEMES[value] ?? null;
}

const THEMES: Partial<Record<Theme, Shown["theme"]>> = {
  [Theme.STANDARD]: "standard",
  [Theme.HIGH_ROLLER]: "high_roller",
  [Theme.OLDTIME]: "oldtime",
};

function themeOf(value: Theme): Shown["theme"] | null {
  return THEMES[value] ?? null;
}

const LOCALE_SETTINGS: Partial<Record<LocaleSetting, Shown["locale"]>> = {
  [LocaleSetting.BROWSER]: "browser",
  [LocaleSetting.EN_GB]: "en-GB",
  [LocaleSetting.FR_FR]: "fr-FR",
  [LocaleSetting.DE_DE]: "de-DE",
  [LocaleSetting.ES_ES]: "es-ES",
  [LocaleSetting.IT_IT]: "it-IT",
};

function localeOf(value: LocaleSetting): Shown["locale"] | null {
  return LOCALE_SETTINGS[value] ?? null;
}

/** The setting that names a colour scheme shown. */
export function colourSchemeSetting(
  scheme: Shown["colourScheme"],
): ColourScheme {
  switch (scheme) {
    case "system":
      return ColourScheme.SYSTEM;
    case "light":
      return ColourScheme.LIGHT;
    case "dark":
      return ColourScheme.DARK;
  }
}

/** The setting that names a theme shown. */
export function themeSetting(theme: Shown["theme"]): Theme {
  switch (theme) {
    case "standard":
      return Theme.STANDARD;
    case "high_roller":
      return Theme.HIGH_ROLLER;
    case "oldtime":
      return Theme.OLDTIME;
  }
}

/** The setting that names a locale shown. */
export function localeSetting(locale: Shown["locale"]): LocaleSetting {
  switch (locale) {
    case "browser":
      return LocaleSetting.BROWSER;
    case "en-GB":
      return LocaleSetting.EN_GB;
    case "fr-FR":
      return LocaleSetting.FR_FR;
    case "de-DE":
      return LocaleSetting.DE_DE;
    case "es-ES":
      return LocaleSetting.ES_ES;
    case "it-IT":
      return LocaleSetting.IT_IT;
  }
}

// The storage may refuse every read and write, as a browser that blocks it
// does: the copy is only a hint, so a failure is ignored.

function fromCopy(storage: Storage | null): Shown {
  let scheme: string | null = null;
  let theme: string | null = null;
  let locale: string | null = null;
  try {
    scheme = storage?.getItem(COLOUR_SCHEME_KEY) ?? null;
    theme = storage?.getItem(THEME_KEY) ?? null;
    locale = storage?.getItem(LOCALE_KEY) ?? null;
  } catch {
    // No copy.
  }
  return {
    ...DEFAULT_SETTINGS,
    colourScheme:
      scheme === "light" || scheme === "dark"
        ? scheme
        : DEFAULT_SETTINGS.colourScheme,
    theme:
      theme === "high_roller" || theme === "oldtime"
        ? theme
        : DEFAULT_SETTINGS.theme,
    locale: LOCALES.find((each) => each === locale) ?? DEFAULT_SETTINGS.locale,
  };
}

function writeCopy(storage: Storage | null, shown: Shown) {
  try {
    if (shown.colourScheme === "system") {
      storage?.removeItem(COLOUR_SCHEME_KEY);
    } else {
      storage?.setItem(COLOUR_SCHEME_KEY, shown.colourScheme);
    }
    if (shown.theme === "standard") {
      storage?.removeItem(THEME_KEY);
    } else {
      storage?.setItem(THEME_KEY, shown.theme);
    }
    if (shown.locale === "browser") {
      storage?.removeItem(LOCALE_KEY);
    } else {
      storage?.setItem(LOCALE_KEY, shown.locale);
    }
  } catch {
    // The copy is left as it was.
  }
}

function removeCopy(storage: Storage | null) {
  try {
    storage?.removeItem(COLOUR_SCHEME_KEY);
    storage?.removeItem(THEME_KEY);
    storage?.removeItem(LOCALE_KEY);
  } catch {
    // The copy is left as it was.
  }
}
