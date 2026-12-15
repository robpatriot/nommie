import { useRef } from "react";
import { useTranslations } from "use-intl";
import { useServices } from "../app/services";
import type { AuditEntry } from "../gen/nommie/v1/admin_pb";
import { ShowMore } from "../paging/ShowMore";
import { usePagedList } from "../paging/usePagedList";
import { AuditRow } from "./AuditRow";
import page from "../history/HistoryPage.module.css";
import styles from "./rows.module.css";

/** The entries a page of the log adds. */
const PAGE_SIZE = 20;

/**
 * What the admin role has been used for, newest first, twenty at a time.
 * Fetched each time the page opens, so it is current.
 */
export function AuditPage() {
  const t = useTranslations();
  const { api } = useServices();
  const { items, more, loadingMore, showMore } = usePagedList<AuditEntry>(
    "audit",
    async (pageToken, signal) => {
      const answer = await api.admin.listAuditLog(
        { pageSize: PAGE_SIZE, pageToken },
        { signal },
      );
      return { items: answer.entries, nextToken: answer.nextPageToken };
    },
  );
  const list = useRef<HTMLUListElement>(null);

  let body;
  if (items === null) {
    body = <p className={page.message}>{t("loading")}</p>;
  } else if (items.length === 0) {
    body = <p className={page.empty}>{t("admin.audit.empty")}</p>;
  } else {
    body = (
      <ul className={styles.list} ref={list}>
        {items.map((entry) => (
          <li key={String(entry.id)} className={styles.row} tabIndex={-1}>
            <AuditRow entry={entry} />
          </li>
        ))}
      </ul>
    );
  }

  return (
    <>
      {body}
      <ShowMore
        listed={items?.length ?? null}
        more={more}
        loadingMore={loadingMore}
        onShowMore={showMore}
        focusItem={(index) => {
          const found =
            list.current?.querySelectorAll<HTMLElement>(":scope > li");
          found?.[index]?.focus();
        }}
      />
    </>
  );
}
