import { Link } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { MessageCard } from "../app/MessageCard";
import controls from "../styles/controls.module.css";

export function NotFoundPage() {
  const t = useTranslations("notFound");

  return (
    <MessageCard title={t("title")}>
      <p>{t("body")}</p>
      <Link to="/" className={controls.quiet}>
        {t("lobby")}
      </Link>
    </MessageCard>
  );
}
