import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";
import { MessageCard } from "./MessageCard";

/**
 * Shown, and nothing else, once the server has refused this page as too old.
 * The page never reloads itself: the person chooses when, so nothing they
 * were reading or typing is lost unasked, and a fault that refused every
 * page cannot become a loop of reloads.
 */
export function Outdated({ onReload }: { onReload: () => void }) {
  const t = useTranslations("outdated");

  return (
    <MessageCard title={t("title")}>
      <p>{t("body")}</p>
      <button type="button" className={controls.button} onClick={onReload}>
        {t("reload")}
      </button>
    </MessageCard>
  );
}
