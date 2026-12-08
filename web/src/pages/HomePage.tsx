import { useTranslations } from "use-intl";
import { useUser } from "../app/services";
import styles from "../app/page.module.css";

export function HomePage() {
  const t = useTranslations("home");
  const user = useUser();

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>
        {t("welcome", { name: user.displayName })}
      </h1>
    </main>
  );
}
