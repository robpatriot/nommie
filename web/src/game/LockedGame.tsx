import { Link } from "@tanstack/react-router";
import { useId, useState } from "react";
import { useTranslations } from "use-intl";
import pageStyles from "../app/page.module.css";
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
    <main className={pageStyles.page}>
      <h1 className={pageStyles.title}>{t("locked.title")}</h1>
      <p>{t("locked.description")}</p>
      <form
        className={styles.form}
        onSubmit={(event) => {
          event.preventDefault();
          onEnter(code);
        }}
      >
        <label htmlFor={fieldId}>{t("locked.code")}</label>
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
          <button type="submit" className={controls.button} disabled={entering}>
            {entering ? t("locked.entering") : t("locked.enter")}
          </button>
        </div>
      </form>
      {failure && (
        <div role="alert">
          {failure.code === "WRONG_JOIN_CODE" ? (
            <WrongCode />
          ) : (
            <ErrorDetails error={failure} />
          )}
        </div>
      )}
      <Link to="/">{t("lobby")}</Link>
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
