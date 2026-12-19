import { Link } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import styles from "../app/page.module.css";
import controls from "../styles/controls.module.css";

export function NotFoundPage() {
  const t = useTranslations("notFound");

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>{t("title")}</h1>
      <p>{t("body")}</p>
      <Link to="/" className={controls.quiet}>
        {t("lobby")}
      </Link>
    </main>
  );
}
