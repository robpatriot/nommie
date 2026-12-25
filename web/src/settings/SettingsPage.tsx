import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useLocale, useTranslations } from "use-intl";
import { toApiError, type ApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import {
  useServices,
  useSettingFailure,
  useSettings,
  useSystemScheme,
  useUser,
} from "../app/services";
import { ConfirmDialog } from "../dialog/ConfirmDialog";
import { ErrorDetails } from "../errors/ErrorDetails";
import { LOCALES, pickLocale } from "../i18n/locale";
import controls from "../styles/controls.module.css";
import { nameLengthOk, tidyName } from "./displayName";
import { formatSeconds, parseSeconds } from "./seconds";
import {
  colourSchemeSetting,
  localeSetting,
  themeSetting,
  type Change,
  type Shown,
} from "./settings";
import styles from "./SettingsPage.module.css";

/**
 * The person's settings, at `/settings`, one card for each. A change shows
 * at once and is sent; a toast names it once it is stored, and a change
 * that fails is put back, with the failure under its control until the
 * setting next changes. The last card is no setting: it signs the person out
 * of their other browsers.
 */
export function SettingsPage() {
  const t = useTranslations("settings");

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>{t("title")}</h1>
      <DisplayNameCard />
      <ColourSchemeCard />
      <ThemeCard />
      <LanguageCard />
      <ConfirmCardPlayCard />
      <PausesCard />
      <SignOutElsewhereCard />
    </main>
  );
}

/** A card: its kicker, its title, what it is for, then its control. */
function Card({
  kicker,
  title,
  titleId,
  description,
  children,
}: {
  kicker: string;
  title: string;
  titleId: string;
  description: string;
  children: ReactNode;
}) {
  return (
    <section className={styles.card} aria-labelledby={titleId}>
      <div className={styles.heading}>
        <p className={styles.kicker}>{kicker}</p>
        <h2 id={titleId} className={styles.cardTitle}>
          {title}
        </h2>
        <p className={styles.muted}>{description}</p>
      </div>
      {children}
    </section>
  );
}

/**
 * One choice of a group: an emoji, a label over its description, and a
 * mark of whether it is in force. A default, the last choice, has a dashed
 * border when it is not in force.
 */
function OptionButton({
  pressed,
  emoji,
  label,
  labelLang,
  description,
  fallback = false,
  onPress,
}: {
  pressed: boolean;
  emoji?: string;
  label: string;
  /** The language of the label, where it is not the page's. */
  labelLang?: string;
  description: string;
  fallback?: boolean;
  onPress: () => void;
}) {
  return (
    <button
      type="button"
      className={styles.option}
      aria-pressed={pressed}
      data-fallback={fallback}
      onClick={onPress}
    >
      <span className={styles.optionMain}>
        {emoji && (
          <span className={styles.emoji} aria-hidden="true">
            {emoji}
          </span>
        )}
        <span className={styles.optionText}>
          <span className={styles.optionLabel} lang={labelLang}>
            {label}
          </span>
          <span className={styles.optionDescription}>{description}</span>
        </span>
      </span>
      <span className={styles.mark} aria-hidden="true">
        {pressed ? "✓" : ""}
      </span>
    </button>
  );
}

/** The setting's last failure to save, until it is next changed. */
function SettingFailure({ setting }: { setting: Change["case"] }) {
  const error = useSettingFailure(setting);
  if (error === null) return null;
  return (
    <div role="alert">
      <ErrorDetails error={error} />
    </div>
  );
}

/** The rule with "or" at its middle, before a group's default. */
function Separator() {
  const t = useTranslations("settings");
  return (
    <div className={styles.separator}>
      <span>{t("separator")}</span>
    </div>
  );
}

/**
 * The person's display name, sent by "Save" or Enter only: a name is shown
 * to others, so leaving the field sends nothing. Unlike the other settings
 * the new name is not shown before the server has stored it, and a failure
 * is shown under the field, where the text stays to be fixed. The field
 * holds the person's text from their first edit until a save succeeds, and
 * is read-only while one is out, so the answer cannot wipe an edit.
 */
function DisplayNameCard() {
  const t = useTranslations("settings.displayName");
  const { api, session, toasts } = useServices();
  const user = useUser();
  const titleId = useId();
  const fieldId = useId();
  const helpId = useId();
  const invalidId = useId();
  const [text, setText] = useState<string | null>(null);
  const [invalid, setInvalid] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [saving, setSaving] = useState(false);
  // A second submit may come before the disabled button is drawn.
  const busy = useRef(false);

  // A save whose answer was lost may still have been stored: the server
  // announces the name before it answers. Once the name in force is the
  // one typed, the failure is stale and the field follows the server again.
  if (error !== null && text !== null && tidyName(text) === user.displayName) {
    setError(null);
    setText(null);
  }

  const shown = text ?? user.displayName;
  const unchanged = tidyName(shown) === user.displayName;

  const save = async () => {
    if (busy.current || text === null || unchanged) return;
    if (!nameLengthOk(tidyName(text))) {
      setInvalid(true);
      return;
    }
    busy.current = true;
    setSaving(true);
    setError(null);
    try {
      const response = await api.user.setDisplayName({ displayName: text });
      if (!response.user) {
        throw new Error("SetDisplayName answered without a user");
      }
      session.setUser(response.user);
      setText(null);
      toasts.showNotice({ key: "saved", setting: "displayName" });
    } catch (reason) {
      // The server announces the name before it answers: a name in force
      // that is the one typed was stored, and the answer alone was lost.
      const now = session.get();
      if (
        now.status === "signedIn" &&
        now.user.displayName === tidyName(text)
      ) {
        setText(null);
        toasts.showNotice({ key: "saved", setting: "displayName" });
        return;
      }
      // Signed out or outdated, the app puts its own view in place of this
      // page, so nothing set here shows.
      toasts.clearSaved("displayName");
      setError(toApiError(reason, newTraceId()));
    } finally {
      busy.current = false;
      setSaving(false);
    }
  };

  const describedBy = invalid ? `${helpId} ${invalidId}` : helpId;

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <form
        className={styles.field}
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <label htmlFor={fieldId} className={styles.optionLabel}>
          {t("label")}
        </label>
        <div className={styles.nameRow}>
          <input
            id={fieldId}
            type="text"
            autoComplete="nickname"
            className={styles.nameInput}
            value={shown}
            readOnly={saving}
            aria-invalid={invalid || undefined}
            aria-describedby={describedBy}
            onChange={(event) => {
              setText(event.target.value);
              setInvalid(false);
              setError(null);
            }}
          />
          <button
            type="submit"
            className={controls.button}
            disabled={saving || unchanged}
          >
            {saving ? t("saving") : t("save")}
          </button>
        </div>
        <p id={helpId} className={styles.help}>
          {t("help")}
        </p>
        {invalid && (
          <p id={invalidId} className={styles.invalid}>
            {t("invalid")}
          </p>
        )}
        {error && (
          <div role="alert">
            <ErrorDetails error={error} />
          </div>
        )}
      </form>
    </Card>
  );
}

const SCHEMES = [
  { scheme: "light", emoji: "🌞" },
  { scheme: "dark", emoji: "🌙" },
] as const;

function ColourSchemeCard() {
  const t = useTranslations("settings.colourScheme");
  const { settings } = useServices();
  const { colourScheme } = useSettings();
  const device = useSystemScheme();
  const titleId = useId();
  const choose = (scheme: Shown["colourScheme"]) => {
    settings.change({
      case: "colourScheme",
      value: colourSchemeSetting(scheme),
    });
  };

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <div className={styles.options} role="group" aria-labelledby={titleId}>
        {SCHEMES.map(({ scheme, emoji }) => (
          <OptionButton
            key={scheme}
            pressed={colourScheme === scheme}
            emoji={emoji}
            label={t(`${scheme}.label`)}
            description={t(`${scheme}.description`)}
            onPress={() => {
              choose(scheme);
            }}
          />
        ))}
        <Separator />
        <OptionButton
          pressed={colourScheme === "system"}
          emoji="🖥️"
          label={t("system.label")}
          description={t("system.description")}
          fallback
          onPress={() => {
            choose("system");
          }}
        />
      </div>
      {colourScheme === "system" && (
        <p className={styles.status}>
          {t("usingSystem", { scheme: t(`${device}.label`) })}
        </p>
      )}
      <SettingFailure setting="colourScheme" />
    </Card>
  );
}

const THEMES = [
  { theme: "standard", emoji: "🎲" },
  { theme: "high_roller", emoji: "🎰" },
  { theme: "oldtime", emoji: "🔥" },
] as const;

function ThemeCard() {
  const t = useTranslations("settings.theme");
  const { settings } = useServices();
  const { theme: inForce } = useSettings();
  const titleId = useId();

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <div className={styles.options} role="group" aria-labelledby={titleId}>
        {THEMES.map(({ theme, emoji }) => (
          <OptionButton
            key={theme}
            pressed={inForce === theme}
            emoji={emoji}
            label={t(`${theme}.label`)}
            description={t(`${theme}.description`)}
            onPress={() => {
              settings.change({ case: "theme", value: themeSetting(theme) });
            }}
          />
        ))}
      </div>
      <SettingFailure setting="theme" />
    </Card>
  );
}

function LanguageCard() {
  const t = useTranslations("settings.language");
  const { settings, languages } = useServices();
  const { locale } = useSettings();
  const titleId = useId();
  const choose = (next: Shown["locale"]) => {
    settings.change({ case: "locale", value: localeSetting(next) });
  };

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <div className={styles.options} role="group" aria-labelledby={titleId}>
        {LOCALES.map((each) => (
          <OptionButton
            key={each}
            pressed={locale === each}
            label={t(`own.${each}`)}
            labelLang={each}
            description={t(`name.${each}`)}
            onPress={() => {
              choose(each);
            }}
          />
        ))}
        <Separator />
        <OptionButton
          pressed={locale === "browser"}
          emoji="🌐"
          label={t("browser.label")}
          description={t("browser.description")}
          fallback
          onPress={() => {
            choose("browser");
          }}
        />
      </div>
      {locale === "browser" && (
        <p className={styles.status}>
          {t("usingBrowser", {
            language: t(`own.${pickLocale(languages)}`),
          })}
        </p>
      )}
      <SettingFailure setting="locale" />
    </Card>
  );
}

function ConfirmCardPlayCard() {
  const t = useTranslations("settings.confirmCardPlay");
  const { settings } = useServices();
  const { confirmCardPlay: on } = useSettings();
  const titleId = useId();
  const state = on ? "on" : "off";

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <button
        type="button"
        role="switch"
        aria-checked={on}
        className={styles.switch}
        onClick={() => {
          settings.change({ case: "confirmCardPlay", value: !on });
        }}
      >
        <span className={styles.optionText}>
          <span className={styles.optionLabel}>{t(`${state}.title`)}</span>
          <span className={styles.optionDescription}>
            {t(`${state}.description`)}
          </span>
        </span>
        <span className={styles.track} aria-hidden="true">
          <span className={styles.knob} />
        </span>
      </button>
      <SettingFailure setting="confirmCardPlay" />
    </Card>
  );
}

/**
 * The pause's length, typed in seconds, and the two kinds of hold. The
 * field holds the person's text from their first edit until a valid Enter
 * or leaving; text that is not a length is flagged and kept, never put
 * back. With no text of theirs, it shows the length in force.
 */
function PausesCard() {
  const t = useTranslations("settings.pauses");
  const locale = useLocale();
  const { settings } = useServices();
  const shown = useSettings();
  const titleId = useId();
  const fieldId = useId();
  const helpId = useId();
  const invalidId = useId();
  const [text, setText] = useState<string | null>(null);
  const [invalid, setInvalid] = useState(false);

  const commit = () => {
    if (text === null) return;
    const ms = parseSeconds(text);
    if (ms === null) {
      setInvalid(true);
      return;
    }
    setText(null);
    settings.change({ case: "pauseMs", value: ms });
  };

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <div className={styles.field}>
        <label htmlFor={fieldId} className={styles.optionLabel}>
          {t("length")}
        </label>
        <input
          id={fieldId}
          type="text"
          inputMode="decimal"
          className={styles.input}
          value={text ?? formatSeconds(shown.pauseMs, locale)}
          aria-invalid={invalid || undefined}
          aria-describedby={invalid ? `${helpId} ${invalidId}` : helpId}
          onChange={(event) => {
            setText(event.target.value);
            setInvalid(false);
          }}
          onKeyDown={(event) => {
            if (event.key === "Enter") commit();
          }}
          onBlur={commit}
        />
        <p id={helpId} className={styles.help}>
          {t("help")}
        </p>
        {invalid && (
          <p id={invalidId} className={styles.invalid}>
            {t("invalid")}
          </p>
        )}
        <SettingFailure setting="pauseMs" />
      </div>
      <div className={styles.boxes}>
        <div className={styles.boxItem}>
          <label className={styles.box}>
            <input
              type="checkbox"
              checked={shown.pauseBetweenTricks}
              onChange={(event) => {
                settings.change({
                  case: "pauseBetweenTricks",
                  value: event.target.checked,
                });
              }}
            />
            {t("betweenTricks")}
          </label>
          <SettingFailure setting="pauseBetweenTricks" />
        </div>
        <div className={styles.boxItem}>
          <label className={styles.box}>
            <input
              type="checkbox"
              checked={shown.pauseAtRoundEnd}
              onChange={(event) => {
                settings.change({
                  case: "pauseAtRoundEnd",
                  value: event.target.checked,
                });
              }}
            />
            {t("atRoundEnd")}
          </label>
          <SettingFailure setting="pauseAtRoundEnd" />
        </div>
      </div>
    </Card>
  );
}

/**
 * Signs the person out everywhere but in this browser, once they confirm.
 * The calls run on when the dialog is cancelled and when the page is left.
 */
function SignOutElsewhereCard() {
  const t = useTranslations("settings.signOutElsewhere");
  const { session, signOutElsewhere, toasts } = useServices();
  const titleId = useId();
  const [asking, setAsking] = useState(false);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  // A second press may come before the disabled button is drawn.
  const busy = useRef(false);
  const mounted = useRef(false);
  const button = useRef<HTMLButtonElement>(null);
  // Whether the dialog has closed and the focus is still to go back.
  const returnFocus = useRef(false);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  useEffect(() => {
    // The button takes no focus while the calls are out, so a dialog
    // cancelled by then gives it back once they are answered, unless the
    // person has put it somewhere else.
    if (!returnFocus.current || asking || working) return;
    returnFocus.current = false;
    if (document.activeElement === document.body) button.current?.focus();
  }, [asking, working]);

  const close = () => {
    returnFocus.current = true;
    setAsking(false);
  };

  const confirm = async () => {
    if (busy.current) return;
    busy.current = true;
    setWorking(true);
    try {
      await signOutElsewhere();
      toasts.showNotice({ key: "signedOutElsewhere" });
    } catch (reason) {
      const failure = toApiError(reason, newTraceId());
      if (failure.code === "UNAUTHENTICATED") {
        session.signedOut();
      } else if (mounted.current) {
        setError(failure);
      } else {
        // The card is gone, and silence would read as success.
        toasts.showError(failure);
      }
    } finally {
      busy.current = false;
      setWorking(false);
      close();
    }
  };

  return (
    <Card
      kicker={t("kicker")}
      title={t("title")}
      titleId={titleId}
      description={t("description")}
    >
      <div className={styles.field}>
        <button
          ref={button}
          type="button"
          className={controls.button}
          disabled={working}
          onClick={() => {
            setError(null);
            setAsking(true);
          }}
        >
          {working ? t("working") : t("button")}
        </button>
        {error && (
          <div role="alert">
            <ErrorDetails error={error} />
          </div>
        )}
      </div>
      {asking && (
        <ConfirmDialog
          title={t("confirmTitle")}
          body={t("confirmBody")}
          confirm={working ? t("working") : t("button")}
          cancel={t("cancel")}
          busy={working}
          onConfirm={() => void confirm()}
          onCancel={close}
        />
      )}
    </Card>
  );
}
