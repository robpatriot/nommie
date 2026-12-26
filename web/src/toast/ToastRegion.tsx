import { useTranslations } from "use-intl";
import { useServices, useToasts } from "../app/services";
import { ErrorDetails } from "../errors/ErrorDetails";
import { ConnectionIndicator } from "../live/ConnectionIndicator";
import controls from "../styles/controls.module.css";
import type { Notice } from "./toasts";
import styles from "./ToastRegion.module.css";
import { UpdatePrompt } from "./UpdatePrompt";

/**
 * The corner where toasts appear, newest last, then the offer to reload a
 * newly published page, with the "reconnecting" indicator below them,
 * nearest the corner. An error is an alert; a notice is announced politely.
 */
export function ToastRegion() {
  const t = useTranslations("toast");
  const { toasts } = useServices();
  const list = useToasts();

  return (
    <section aria-label={t("region")} className={styles.region}>
      {list.map((toast) => (
        <div
          key={toast.id}
          role={toast.kind === "error" ? "alert" : "status"}
          className={toast.kind === "error" ? styles.toast : styles.notice}
        >
          {toast.kind === "error" ? (
            <ErrorDetails error={toast.error} />
          ) : (
            <NoticeText notice={toast.notice} />
          )}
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
      <UpdatePrompt />
      <ConnectionIndicator />
    </section>
  );
}

function NoticeText({ notice }: { notice: Notice }) {
  const t = useTranslations("notice");
  switch (notice.key) {
    case "gameDeleted":
    case "notJoinable":
      return (
        <p className={styles.text}>{t(notice.key, { name: notice.name })}</p>
      );
    case "codeNotCopied":
      return (
        <p className={styles.text}>{t(notice.key, { code: notice.code })}</p>
      );
    case "saved":
      return <p className={styles.text}>{t(`saved.${notice.setting}`)}</p>;
    default:
      return <p className={styles.text}>{t(notice.key)}</p>;
  }
}
