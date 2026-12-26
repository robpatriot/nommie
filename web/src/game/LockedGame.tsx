import { Link } from "@tanstack/react-router";
import { useId, useState } from "react";
import { useTranslations } from "use-intl";
import { ErrorDetails } from "../errors/ErrorDetails";
import { entryFailure, type EntryState } from "../live/entry";
import controls from "../styles/controls.module.css";
import styles from "./LockedGame.module.css";

/**
 * Shown in place of a locked game until its code is given. It does not name
 * the game, since the server has sent nothing of it.
 */
export function LockedGame({
  entry,
  onEnter,
}: {
  entry: EntryState;
  onEnter: (code: string) => void;
}) {
  const t = useTranslations("game");
  const fieldId = useId();
  const failure = entryFailure(entry);
  // A code that came with the address and failed is there to try again.
  const [code, setCode] = useState(() => (failure ? failedCode(entry) : ""));
  const entering = entry.status === "entering";

  return (
    <main className={styles.page}>
      <div className={styles.card}>
        <h1 className={styles.title}>{t("locked.title")}</h1>
        <p className={styles.muted}>{t("locked.description")}</p>
        <form
          className={styles.form}
          onSubmit={(event) => {
            event.preventDefault();
            onEnter(code);
          }}
        >
          <label htmlFor={fieldId} className={styles.label}>
            {t("locked.code")}
          </label>
          <div className={styles.row}>
            <input
              id={fieldId}
              type="text"
              className={styles.input}
              autoCapitalize="characters"
              autoComplete="off"
              spellCheck={false}
              value={code}
              onChange={(event) => {
                setCode(event.target.value);
              }}
            />
            <button type="submit" className={styles.enter} disabled={entering}>
              {t("locked.enter")}
            </button>
          </div>
          <div className={styles.outcome}>
            {/* Always there, as a status added with its text may go unread. */}
            <div role="status">
              {entering && (
                <p className={styles.checking}>{t("locked.checking")}</p>
              )}
            </div>
            {failure && (
              <div role="alert">
                {failure.code === "WRONG_JOIN_CODE" ? (
                  <WrongCode />
                ) : (
                  <ErrorDetails error={failure} />
                )}
              </div>
            )}
          </div>
        </form>
        <Link to="/" className={controls.quiet}>
          {t("lobby")}
        </Link>
      </div>
    </main>
  );
}

function WrongCode() {
  const t = useTranslations("errors");
  return <p className={styles.wrong}>{t("WRONG_JOIN_CODE")}</p>;
}

function failedCode(entry: EntryState): string {
  return entry.status === "ended" ? entry.code : "";
}
