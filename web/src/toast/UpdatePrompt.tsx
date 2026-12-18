import { useTranslations } from "use-intl";
import { useServices, useUpdate } from "../app/services";
import controls from "../styles/controls.module.css";
import styles from "./ToastRegion.module.css";

/**
 * Offers a reload once a different page has been published, as a notice
 * that stays until it is put off or the page reloads. The page never
 * reloads itself: this page still works, and the person chooses when.
 */
export function UpdatePrompt() {
  const t = useTranslations("update");
  const { update, reload } = useServices();
  const shown = useUpdate();
  if (!shown) return null;

  return (
    <div role="status" className={styles.notice}>
      <p className={styles.text}>{t("message")}</p>
      <div className={styles.actions}>
        <button type="button" className={controls.button} onClick={reload}>
          {t("reload")}
        </button>
        <button
          type="button"
          className={controls.quiet}
          onClick={() => {
            update.later();
          }}
        >
          {t("later")}
        </button>
      </div>
    </div>
  );
}
