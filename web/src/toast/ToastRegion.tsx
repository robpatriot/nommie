import { useTranslations } from "use-intl";
import { useServices, useToasts } from "../app/services";
import { ErrorDetails } from "../errors/ErrorDetails";
import { ConnectionIndicator } from "../live/ConnectionIndicator";
import controls from "../styles/controls.module.css";
import styles from "./ToastRegion.module.css";

/**
 * The corner where toasts appear, newest last, with the "reconnecting"
 * indicator below them, nearest the corner.
 */
export function ToastRegion() {
  const t = useTranslations("toast");
  const { toasts } = useServices();
  const list = useToasts();

  return (
    <section aria-label={t("region")} className={styles.region}>
      {list.map((toast) => (
        <div key={toast.id} role="alert" className={styles.toast}>
          <ErrorDetails error={toast.error} />
          <button
            type="button"
            className={controls.quiet}
            onClick={() => {
              toasts.dismiss(toast.id);
            }}
          >
            {t("dismiss")}
          </button>
        </div>
      ))}
      <ConnectionIndicator />
    </section>
  );
}
