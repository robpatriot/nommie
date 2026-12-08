import { useState } from "react";
import { useTranslations } from "use-intl";
import type { ApiError } from "../api/apiError";
import controls from "../styles/controls.module.css";
import styles from "./ErrorDetails.module.css";

/**
 * What every error surface shows: the message, in the reader's language,
 * and the trace id with a button that copies it.
 */
export function ErrorDetails({ error }: { error: ApiError }) {
  const t = useTranslations("errors");
  return (
    <div className={styles.details}>
      <p className={styles.message}>{t(error.code, error.params)}</p>
      <TraceId id={error.traceId} />
    </div>
  );
}

function TraceId({ id }: { id: string }) {
  const t = useTranslations("traceId");
  const [copied, setCopied] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(id);
      setCopied(true);
    } catch {
      // No clipboard, or no permission: the id stays on screen to copy.
    }
  };

  return (
    <p className={styles.trace}>
      <span>{t("label")}</span>
      <code className={styles.id}>{id}</code>
      <button
        type="button"
        className={controls.quiet}
        onClick={() => void copy()}
      >
        {copied ? t("copied") : t("copy")}
      </button>
    </p>
  );
}
