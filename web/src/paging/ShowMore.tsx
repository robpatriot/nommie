import { useLayoutEffect, useRef } from "react";
import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";

/**
 * "Show more" under a paged list, shown while a further page exists and
 * the list has its first page. It stays mounted when the button goes, so
 * that it can still place the focus after the last page.
 *
 * A button that goes with the answer would leave the focus nowhere, so it
 * moves to the first item added, or to the last listed if none was. While
 * the button stays, the focus stays on it: some browsers take it from a
 * button while the button is disabled. Focus the person has put elsewhere
 * meanwhile is left where it is.
 */
export function ShowMore({
  listed,
  more,
  loadingMore,
  onShowMore,
  focusItem,
}: {
  /** How many items are listed; null until the first page. */
  listed: number | null;
  more: boolean;
  loadingMore: boolean;
  onShowMore: () => void;
  /** Puts the focus on the item at `index` of the list. */
  focusItem: (index: number) => void;
}) {
  const t = useTranslations("history");
  const button = useRef<HTMLButtonElement>(null);
  // How many items were listed when the button was pressed, until its
  // answer is drawn.
  const before = useRef<number | null>(null);

  useLayoutEffect(() => {
    if (loadingMore || before.current === null || listed === null) return;
    const was = before.current;
    before.current = null;
    const held = document.activeElement;
    if (held !== null && held !== document.body && held !== button.current) {
      return;
    }
    if (more) {
      button.current?.focus();
      return;
    }
    if (listed === 0) return;
    focusItem(listed > was ? was : listed - 1);
  }, [listed, more, loadingMore, focusItem]);

  if (listed === null || !more) return null;
  return (
    <button
      ref={button}
      type="button"
      className={controls.quiet}
      disabled={loadingMore}
      onClick={() => {
        before.current = listed;
        onShowMore();
      }}
    >
      {loadingMore ? t("loadingMore") : t("showMore")}
    </button>
  );
}
