import { useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, type ReactNode } from "react";
import { useTranslations } from "use-intl";
import { PAGE_FRAME } from "./focus";
import styles from "./page.module.css";
import { usePlace } from "./place";

/**
 * Holds the page on screen. It titles the window after it, and does what the
 * browser does when it loads a page and a router does not: moving to another
 * page puts the focus at its start, so that Tab goes on from there and a
 * screen reader says its name. It is not the page's heading that takes the
 * focus: the table has none, and others come only with the page's data.
 */
export function PageFrame({ children }: { children: ReactNode }) {
  const t = useTranslations("app");
  const { name } = usePlace();
  const frame = useRef<HTMLDivElement>(null);
  // The address of the page shown, which follows the one asked for.
  const shown = useRouterState({
    select: (state) => state.resolvedLocation?.pathname ?? null,
  });
  const before = useRef(shown);

  const app = t("name");
  const title = t("pageTitle", { page: name });
  useEffect(() => {
    document.title = title;
  }, [title]);
  // Apart from the title's own effect, so that it is not set between pages.
  useEffect(
    () => () => {
      document.title = app;
    },
    [app],
  );

  useEffect(() => {
    const moved = before.current !== null && before.current !== shown;
    before.current = shown;
    // The page's own effects have run by now, and may have placed the focus.
    if (moved && !frame.current?.contains(document.activeElement)) {
      // Going back returns the page to where it was scrolled.
      frame.current?.focus({ preventScroll: true });
    }
  }, [shown]);

  return (
    <div
      ref={frame}
      className={styles.frame}
      role="group"
      aria-label={name}
      tabIndex={-1}
      {...{ [PAGE_FRAME]: "" }}
    >
      {children}
    </div>
  );
}
