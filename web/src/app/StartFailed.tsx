import { useTranslations } from "use-intl";
import type { ApiError } from "../api/apiError";
import { ErrorDetails } from "../errors/ErrorDetails";
import controls from "../styles/controls.module.css";
import { MessageCard } from "./MessageCard";

/**
 * Shown when the signed-in user could not be read for a reason other than
 * being signed out. A page that fails to load shows its error in the page,
 * with a button to try again.
 */
export function StartFailed({
  error,
  retrying,
  onRetry,
}: {
  error: ApiError;
  retrying: boolean;
  onRetry: () => void;
}) {
  const t = useTranslations("startFailed");

  return (
    <MessageCard title={t("title")}>
      <ErrorDetails error={error} />
      <button
        type="button"
        className={controls.patient}
        disabled={retrying}
        onClick={onRetry}
      >
        {t("retry")}
      </button>
    </MessageCard>
  );
}
