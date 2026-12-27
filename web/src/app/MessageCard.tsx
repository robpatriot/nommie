import type { ReactNode } from "react";
import styles from "./MessageCard.module.css";

/**
 * A page that only says something, as one card: what there is to say under
 * its title, then the way on. `picture` goes above the title.
 */
export function MessageCard({
  title,
  picture,
  children,
}: {
  title: string;
  picture?: ReactNode;
  children: ReactNode;
}) {
  return (
    <main className={styles.page}>
      <div className={styles.card}>
        {picture}
        <h1 className={styles.title}>{title}</h1>
        {children}
      </div>
    </main>
  );
}
