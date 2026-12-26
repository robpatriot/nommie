import { useRef } from "react";
import { useTranslations } from "use-intl";
import { useUser } from "../app/services";
import { ShowMore } from "../paging/ShowMore";
import { FinishedList } from "./FinishedList";
import { useFinishedGames } from "./useFinishedGames";
import styles from "./HistoryPage.module.css";

/** The games a page of the history adds. */
const PAGE_SIZE = 20;

/**
 * Every finished game the person played in, at `/history`, newest first,
 * twenty at a time: "Show more" adds the next twenty below and goes when
 * none are left. It has no search: the server offers none, and filtering
 * only the games loaded would mislead.
 */
export function HistoryPage() {
  const t = useTranslations();
  const user = useUser();
  const {
    items: games,
    more,
    loadingMore,
    showMore,
  } = useFinishedGames(PAGE_SIZE);
  const list = useRef<HTMLUListElement>(null);

  let body;
  if (games === null) {
    body = <p className={styles.message}>{t("loading")}</p>;
  } else if (games.length === 0) {
    body = <p className={styles.empty}>{t("history.empty")}</p>;
  } else {
    body = (
      <FinishedList
        ref={list}
        games={games}
        userId={user.id}
        headingLevel={2}
      />
    );
  }

  return (
    <main className={styles.page}>
      <header className={styles.intro}>
        <h1 className={styles.title}>{t("history.title")}</h1>
        <p className={styles.muted}>{t("history.description")}</p>
      </header>
      {body}
      <ShowMore
        listed={games?.length ?? null}
        more={more}
        loadingMore={loadingMore}
        onShowMore={showMore}
        focusItem={(index) => {
          const found = list.current?.querySelectorAll<HTMLAnchorElement>(
            ":scope > li a[href]",
          );
          found?.[index]?.focus();
        }}
      />
    </main>
  );
}
