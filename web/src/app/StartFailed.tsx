import { useTranslations } from "use-intl";
import type { ApiError } from "../api/apiError";
import { ErrorDetails } from "../errors/ErrorDetails";
import controls from "../styles/controls.module.css";
import { useServices } from "./services";
import styles from "./page.module.css";

/**
 * Shown when the signed-in user could not be read for a reason other than
 * being signed out. A page that fails to load shows its error in the page,
 * with a button to try again.
 */
export function StartFailed({ error }: { error: ApiError }) {
  const t = useTranslations("startFailed");
  const { session } = useServices();

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>{t("title")}</h1>
      <ErrorDetails error={error} />
      <button
        type="button"
        className={controls.button}
        onClick={() => void session.load()}
      >
        {t("retry")}
      </button>
    </main>
  );
}
