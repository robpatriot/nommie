import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";
import { useServices } from "./services";
import styles from "./page.module.css";

/**
 * Shown, and nothing else, once the server has refused this page as too old.
 * The page never reloads itself: the person chooses when, so nothing they
 * were reading or typing is lost unasked, and a fault that refused every
 * page cannot become a loop of reloads.
 */
export function Outdated() {
  const t = useTranslations("outdated");
  const { reload } = useServices();

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>{t("title")}</h1>
      <p>{t("body")}</p>
      <button type="button" className={controls.button} onClick={reload}>
        {t("reload")}
      </button>
    </main>
  );
}
