import { Link } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { MessageCard } from "../app/MessageCard";
import controls from "../styles/controls.module.css";

/** Shown in place of a game that is not there, or that this page cannot show. */
export function GameMessage({ text }: { text: "notFound" | "unknown" }) {
  const t = useTranslations("game");

  return (
    <MessageCard title={t(`${text}.title`)}>
      <p>{t(`${text}.body`)}</p>
      <Link to="/" className={controls.quiet}>
        {t("lobby")}
      </Link>
    </MessageCard>
  );
}
