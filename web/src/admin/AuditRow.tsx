import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useLocale, useTranslations } from "use-intl";
import type { AuditEntry } from "../gen/nommie/v1/admin_pb";
import { auditView, type AuditSentence } from "./auditModel";
import styles from "./rows.module.css";

/**
 * One entry of the audit log: a sentence saying what was done, when, and a
 * line naming everyone it involved by their present name and their id,
 * since names change and need not be unique.
 */
export function AuditRow({ entry }: { entry: AuditEntry }) {
  const t = useTranslations();
  const locale = useLocale();
  const { sentence, people, game } = auditView(entry);
  const at = entry.at && timestampDate(entry.at);

  return (
    <>
      <p className={styles.sentence}>
        <Sentence sentence={sentence} />
      </p>
      {at && (
        <p className={styles.facts}>
          <time dateTime={at.toISOString()}>
            {new Intl.DateTimeFormat(locale, {
              dateStyle: "medium",
              timeStyle: "short",
            }).format(at)}
          </time>
        </p>
      )}
      {(people.length > 0 || game) && (
        <p className={styles.facts}>
          {people.map((person, index) => (
            <span key={index}>
              {t("admin.audit.person", { name: person.name, id: person.id })}
            </span>
          ))}
          {game && <span>{t("lobby.card.game", { id: game.id })}</span>}
          {game?.phase && <span>{t(`admin.audit.phase.${game.phase}`)}</span>}
        </p>
      )}
    </>
  );
}

function Sentence({ sentence }: { sentence: AuditSentence }) {
  const t = useTranslations("admin.audit");
  switch (sentence.kind) {
    case "granted":
      return t("granted", sentence);
    case "revoked":
      return t("revoked", sentence);
    case "deleted":
      return t("deleted", sentence);
    case "bootstrapped":
      return t("bootstrapped", sentence);
    case "unknown":
      return t("unknown");
  }
}
