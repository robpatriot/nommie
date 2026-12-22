import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useTranslations } from "use-intl";
import { useUser } from "../app/services";
import { AdminsOnly } from "./AdminsOnly";
import styles from "./AdminPage.module.css";

/**
 * An admin page: the row of tabs, the section's heading and its content.
 * Someone who is not an admin sees `AdminsOnly` instead, and the content is
 * never rendered, so it asks the server for nothing.
 */
export function AdminPage({
  section,
  children,
}: {
  section: Section;
  children: ReactNode;
}) {
  const user = useUser();
  if (!user.admin) return <AdminsOnly />;
  return <AdminFrame section={section}>{children}</AdminFrame>;
}

type Section = "users" | "audit" | "deploys";

/** The row of tabs, the section's heading and its content. */
export function AdminFrame({
  section,
  children,
}: {
  section: Section;
  children: ReactNode;
}) {
  const t = useTranslations("admin.sections");

  return (
    <main className={styles.page}>
      <nav className={styles.tabs} aria-label={t("label")}>
        <Link to="/admin/users" className={styles.tab}>
          {t("users")}
        </Link>
        <Link to="/admin/audit" className={styles.tab}>
          {t("audit")}
        </Link>
        <Link to="/admin/deploys" className={styles.tab}>
          {t("deploys")}
        </Link>
      </nav>
      <h1 className={styles.title}>{t(section)}</h1>
      {children}
    </main>
  );
}
