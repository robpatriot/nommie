import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";
import { MessageCard } from "./MessageCard";

/**
 * Shown in place of a page that failed to render. The error itself is left
 * to the browser's console: its text is for developers, in English, and may
 * hold what the person typed.
 */
export function Crashed({ onReload }: { onReload: () => void }) {
  const t = useTranslations("crashed");

  return (
    <MessageCard title={t("title")}>
      <p>{t("body")}</p>
      <button type="button" className={controls.button} onClick={onReload}>
        {t("reload")}
      </button>
    </MessageCard>
  );
}
