import { useTranslations } from "use-intl";
import {
  AiPersonality,
  type AiPlayer,
  type AiVersion,
} from "../gen/nommie/v1/game_pb";
import styles from "./AiLabel.module.css";

/** A version as players read it: major.minor, so 1.10 follows 1.9. */
export function formatVersion(version: AiVersion | undefined): string {
  return `${String(version?.major ?? 0)}.${String(version?.minor ?? 0)}`;
}

/**
 * The muted line under an AI seat's name that says which player it is:
 * its personality and the version the seat was stamped with. A personality
 * the page cannot name shows nothing, since a bare number means nothing.
 */
export function AiLabel({ ai }: { ai: AiPlayer }) {
  const t = useTranslations("setup.ai.player");

  let name: string;
  switch (ai.personality) {
    case AiPersonality.RECKONER:
      name = t("reckoner");
      break;
    case AiPersonality.RANDOM:
      name = t("random");
      break;
    default:
      return null;
  }
  return (
    <span className={styles.label}>
      {t("versioned", { name, version: formatVersion(ai.version) })}
    </span>
  );
}

/** The same line for a seat whose AI player is no longer offered. */
export function UnavailableLabel() {
  const t = useTranslations("setup.ai.player");
  return <span className={styles.label}>{t("unavailable")}</span>;
}
