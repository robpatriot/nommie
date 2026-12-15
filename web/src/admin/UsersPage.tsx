import { useEffect, useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { useServices, useUser } from "../app/services";
import { ConfirmDialog } from "../dialog/ConfirmDialog";
import { ShowMore } from "../paging/ShowMore";
import { usePagedList } from "../paging/usePagedList";
import { accountOf, UserRow, type Account } from "./UserRow";
import page from "../history/HistoryPage.module.css";
import search from "../lobby/LobbyPage.module.css";
import styles from "./rows.module.css";

/** The users a page of the list adds. */
const PAGE_SIZE = 20;

/** How long the box must be left alone before its text is searched for. */
const SEARCH_DELAY_MS = 300;

/** The server's limit on a query, in characters. */
const QUERY_MAX = 100;

/** The server refuses a query with one of these, and a tab may be pasted. */
const CONTROL = /\p{Cc}/gu;

/** A search sent. `seq` names it, so that the same query sent again is a new list. */
interface Search {
  readonly query: string;
  readonly seq: number;
}

/** The grant or the revoke the dialog asks about. */
interface Asking {
  readonly account: Account;
  readonly grant: boolean;
}

/**
 * Every account, newest first, twenty at a time, with a search by name or
 * email and a button on each to grant or revoke the admin role. The search
 * is never put in the address: it may be part of an email.
 *
 * The dialog is the page's and not a row's, since a search's answer may
 * remove the row while it is open. A grant or a revoke puts the server's
 * answer in the row and does not search again, so the admin keeps their
 * place. A call still out when the page goes runs to its answer.
 */
export function UsersPage() {
  const t = useTranslations("admin");
  const tRoot = useTranslations();
  const me = useUser();
  const { api, clock, toasts } = useServices();
  const [text, setText] = useState("");
  const [current, setCurrent] = useState<Search>({ query: "", seq: 0 });
  const [asking, setAsking] = useState<Asking | null>(null);
  // The user whose grant or revoke is out.
  const [working, setWorking] = useState<bigint | null>(null);
  const list = usePagedList<Account>(
    String(current.seq),
    async (pageToken, signal) => {
      const answer = await api.admin.searchUsers(
        { query: current.query, pageSize: PAGE_SIZE, pageToken },
        { signal },
      );
      return {
        items: answer.users
          .map(accountOf)
          .filter((account) => account !== null),
        nextToken: answer.nextPageToken,
      };
    },
  );
  const { update } = list;
  const searchBox = useRef<HTMLInputElement>(null);
  const rows = useRef<HTMLUListElement>(null);
  const cancelDelay = useRef<(() => void) | null>(null);
  // A second press may come before the disabled button is drawn.
  const calling = useRef(false);
  // Whether the dialog is open, read when a call is answered.
  const dialogOpen = useRef(false);
  // Where the focus goes once the dialog's close is drawn: a user's row,
  // whose button is enabled by then, or the search box.
  const focusNext = useRef<bigint | "search" | null>(null);

  useEffect(
    () => () => {
      cancelDelay.current?.();
    },
    [],
  );

  useEffect(() => {
    const target = focusNext.current;
    if (target === null) return;
    focusNext.current = null;
    const button =
      target === "search"
        ? null
        : rows.current?.querySelector<HTMLButtonElement>(
            `button[data-user-id="${String(target)}"]`,
          );
    if (button && !button.disabled) {
      button.focus();
    } else {
      searchBox.current?.focus();
    }
  });

  const onType = (value: string) => {
    setText(value);
    cancelDelay.current?.();
    cancelDelay.current = clock.setTimeout(() => {
      cancelDelay.current = null;
      const query = value.replace(CONTROL, " ").trim();
      setCurrent((sent) =>
        sent.query === query ? sent : { query, seq: sent.seq + 1 },
      );
    }, SEARCH_DELAY_MS);
  };

  const open = (account: Account) => {
    dialogOpen.current = true;
    setAsking({ account, grant: !account.user.admin });
  };

  const onCancel = () => {
    if (!asking) return;
    dialogOpen.current = false;
    focusNext.current = calling.current ? "search" : asking.account.user.id;
    setAsking(null);
  };

  const onConfirm = () => {
    if (!asking || calling.current) return;
    calling.current = true;
    const { account, grant } = asking;
    const userId = account.user.id;
    setWorking(userId);
    void (async () => {
      try {
        const answer = grant
          ? await api.admin.grantAdmin({ userId })
          : await api.admin.revokeAdmin({ userId });
        const changed = answer.user && accountOf(answer.user);
        if (changed) {
          update((item) => (item.user.id === userId ? changed : item));
        }
      } catch (reason) {
        const error = toApiError(reason, newTraceId());
        if (error.code !== "UNAUTHENTICATED") toasts.showError(error);
      } finally {
        calling.current = false;
        setWorking(null);
        if (dialogOpen.current) {
          dialogOpen.current = false;
          focusNext.current = userId;
          setAsking(null);
        }
      }
    })();
  };

  const { items } = list;
  let body;
  if (items === null) {
    body = <p className={page.message}>{tRoot("loading")}</p>;
  } else if (items.length === 0) {
    body = <p className={page.empty}>{t("users.noMatches")}</p>;
  } else {
    body = (
      <ul className={styles.list} ref={rows}>
        {items.map((account) => (
          <li key={String(account.user.id)}>
            <UserRow
              account={account}
              self={account.user.id === me.id}
              disabled={working !== null}
              onAction={() => {
                open(account);
              }}
            />
          </li>
        ))}
      </ul>
    );
  }

  return (
    <>
      <input
        ref={searchBox}
        type="search"
        className={search.search}
        aria-label={t("users.search")}
        placeholder={t("users.search")}
        maxLength={QUERY_MAX}
        value={text}
        onChange={(event) => {
          onType(event.target.value);
        }}
      />
      {body}
      <ShowMore
        key={current.seq}
        listed={items?.length ?? null}
        more={list.more}
        loadingMore={list.loadingMore}
        onShowMore={list.showMore}
        focusItem={(index) => {
          const found = rows.current?.querySelectorAll<HTMLElement>(
            ":scope > li > article",
          );
          found?.[index]?.focus();
        }}
      />
      {asking && (
        <ConfirmDialog
          title={t(asking.grant ? "grant.title" : "revoke.title", {
            name: asking.account.user.displayName,
          })}
          body={t(asking.grant ? "grant.body" : "revoke.body", {
            email: asking.account.email,
          })}
          confirm={
            working === null
              ? t(asking.grant ? "grant.button" : "revoke.button")
              : t(asking.grant ? "grant.working" : "revoke.working")
          }
          cancel={t("cancel")}
          busy={working !== null}
          onConfirm={onConfirm}
          onCancel={onCancel}
        />
      )}
    </>
  );
}
