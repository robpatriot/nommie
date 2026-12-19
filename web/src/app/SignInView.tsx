import { useLocation } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";
import styles from "./SignInView.module.css";
import { signInFailure, signInHref } from "./signIn";

/**
 * Shown in place of any page to someone signed out, so that the address stays
 * the one they came to and sign-in returns them there.
 */
export function SignInView() {
  const t = useTranslations();
  const { pathname, searchStr } = useLocation();
  const failure = signInFailure(searchStr);

  return (
    <main className={styles.page}>
      <div className={styles.card}>
        <h1 className={styles.title}>
          <span className={styles.mark} aria-hidden="true">
            🃏
          </span>
          {t("app.name")}
        </h1>
        {failure && (
          <p role="alert" className={styles.alert}>
            {t(`signIn.failed.${failure}`)}
          </p>
        )}
        <p>{t("signIn.prompt")}</p>
        <a className={controls.button} href={signInHref(pathname, searchStr)}>
          {t("signIn.button")}
        </a>
      </div>
    </main>
  );
}
