import { useId, useState, type ReactNode } from "react";
import { useLocale, useTranslations } from "use-intl";
import { useServices, useSettings, useSystemScheme } from "../app/services";
import { LOCALES, pickLocale } from "../i18n/locale";
import { formatSeconds, parseSeconds } from "./seconds";
import {
  colourSchemeSetting,
  localeSetting,
  themeSetting,
  type Shown,
} from "./settings";
import styles from "./SettingsPage.module.css";

/**
 * The person's settings, at `/settings`, one card for each. A change shows
 * at once and is sent; a change that fails is put back, with a toast.
 */
export function SettingsPage() {
  const t = useTranslations("settings");

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>{t("title")}</h1>
      <ColourSchemeCard />
      <ThemeCard />
      <LanguageCard />
      <ConfirmCardPlayCard />
      <PausesCard />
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

/** The rule with "or" at its middle, before a group's default. */
function Separator() {
  const t = useTranslations("settings");
  return (
    <div className={styles.separator}>
      <span>{t("separator")}</span>
    </div>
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
      </div>
      <div className={styles.boxes}>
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
      </div>
    </Card>
  );
}
