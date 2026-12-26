import { useTranslations } from "use-intl";
import type { AiPlayer, AiVersion } from "../gen/nommie/v1/game_pb";
import type { Messages } from "../i18n/messages";
import styles from "./AiLabel.module.css";

/** A version as players read it: major.minor, so 1.10 follows 1.9. */
export function formatVersion(version: AiVersion | undefined): string {
  return `${String(version?.major ?? 0)}.${String(version?.minor ?? 0)}`;
}

type TranslatedName = keyof Messages["setup"]["ai"]["names"];

/**
 * Returns how to show a personality, given its label and the name the server
 * sent: the language's translation of it where there is one, and otherwise
 * the server's name, which is the same in every language. Only a name that is
 * a word of the language has a translation; a proper name has none.
 */
export function useAiName(): (personality: string, name: string) => string {
  const t = useTranslations("setup.ai.names");
  return (personality, name) => {
    // The label is the server's text: a key is only looked up once the
    // language is known to hold it.
    const key = personality as TranslatedName;
    return t.has(key) ? t(key) : name;
  };
}

/**
 * The muted line under an AI seat's name that says which player it is:
 * its personality and the version the seat was stamped with, and for a
 * stand-in whom it plays for. A personality the page cannot name shows no
 * personality, since a version alone means nothing. `standsInFor` is the
 * seat's, from `seatNames`.
 */
export function AiLabel({
  ai,
  standsInFor,
}: {
  ai: AiPlayer;
  standsInFor: string | undefined;
}) {
  const t = useTranslations("setup.ai.player");
  const aiName = useAiName();

  const name = aiName(ai.personality, ai.name);
  if (standsInFor === undefined) {
    if (name === "") {
      return null;
    }
    return (
      <span className={styles.label}>
        {t("versioned", { name, version: formatVersion(ai.version) })}
      </span>
    );
  }
  if (name === "") {
    return <StandInLabel name={standsInFor} />;
  }
  return (
    <span className={styles.label}>
      {t("standingIn", {
        label: t("versioned", { name, version: formatVersion(ai.version) }),
        name: standsInFor,
      })}
    </span>
  );
}

/** The same line, saying only whom a stand-in plays for. */
function StandInLabel({ name }: { name: string }) {
  const t = useTranslations("table");
  return <span className={styles.label}>{t("standsIn", { name })}</span>;
}

/** The same line for a seat whose AI player is no longer offered. */
export function UnavailableLabel() {
  const t = useTranslations("setup.ai.player");
  return <span className={styles.label}>{t("unavailable")}</span>;
}
