import { useLayoutEffect, useRef } from "react";
import { useTranslations } from "use-intl";
import { useUser } from "../app/services";
import controls from "../styles/controls.module.css";
import { FinishedList } from "./FinishedList";
import { useFinishedGames } from "./useFinishedGames";
import styles from "./HistoryPage.module.css";

/** The games a page of the history adds. */
const PAGE_SIZE = 20;

/**
 * Every finished game the person played in, at `/history`, newest first,
 * twenty at a time: "Show more" adds the next twenty below and goes when
 * none are left.
 */
export function HistoryPage() {
  const t = useTranslations();
  const user = useUser();
  const { games, more, loadingMore, showMore } = useFinishedGames(PAGE_SIZE);
  const list = useRef<HTMLUListElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // How many games were listed when "Show more" was pressed, until its
  // answer is drawn.
  const before = useRef<number | null>(null);

  // A button that goes with the answer would leave the focus nowhere, so
  // it moves to the first game added, or to the last listed if none was.
  // While the button stays, the focus stays on it: some browsers take it
  // from a button while the button is disabled. Focus the person has put
  // elsewhere meanwhile is left where it is.
  useLayoutEffect(() => {
    if (loadingMore || before.current === null || games === null) return;
    const listed = before.current;
    before.current = null;
    const held = document.activeElement;
    if (held !== null && held !== document.body && held !== button.current) {
      return;
    }
    if (more) {
      button.current?.focus();
      return;
    }
    const links = list.current?.querySelectorAll<HTMLAnchorElement>(
      ":scope > li a[href]",
    );
    if (!links || links.length === 0) return;
    const target =
      games.length > listed ? links[listed] : links[links.length - 1];
    target?.focus();
  }, [games, more, loadingMore]);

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
      {games !== null && more && (
        <button
          ref={button}
          type="button"
          className={controls.quiet}
          disabled={loadingMore}
          onClick={() => {
            before.current = games.length;
            showMore();
          }}
        >
          {loadingMore ? t("history.loadingMore") : t("history.showMore")}
        </button>
      )}
    </main>
  );
}
