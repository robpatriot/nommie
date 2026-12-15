import { useCallback, useEffect, useRef, useState } from "react";
import { useServices } from "../app/services";

/** One page of a list, as `fetchPage` resolves to it. */
export interface Page<T> {
  readonly items: readonly T[];
  /** Empty when no further page exists. */
  readonly nextToken: string;
}

export type FetchPage<T> = (
  pageToken: string,
  signal: AbortSignal,
) => Promise<Page<T>>;

export interface PagedList<T> {
  /** The items listed so far; null until the first page of the list asked for. */
  readonly items: readonly T[] | null;
  /** A further page exists. */
  readonly more: boolean;
  /** The next page has been asked for and not yet answered. */
  readonly loadingMore: boolean;
  /** Asks for the next page; nothing while one is asked for or none is left. */
  readonly showMore: () => void;
  /** Replaces each item listed by what `change` makes of it. */
  readonly update: (change: (item: T) => T) => void;
}

interface Listed<T> {
  /** The list these items belong to. */
  readonly key: string;
  readonly items: readonly T[] | null;
  readonly nextToken: string;
  readonly loadingMore: boolean;
}

/**
 * A list fetched a page at a time, each page asked for again after every
 * failure until it is answered. `key` names the list: a new one stops
 * whatever is out, lists nothing until its own first page, and fetches it.
 * `fetchPage` is read when a page is asked for, so it may be made anew on
 * each render; it must ask for the list `key` names. Unmounting stops any
 * request still being retried, and an answer that arrives later is
 * ignored.
 */
export function usePagedList<T>(
  key: string,
  fetchPage: FetchPage<T>,
): PagedList<T> {
  const { retried } = useServices();
  const [listed, setListed] = useState<Listed<T>>(() => empty(key));
  const fetchLatest = useRef(fetchPage);
  const stop = useRef<AbortSignal | null>(null);
  // A second press may come before the disabled button is drawn.
  const asking = useRef(false);

  // Declared before the fetch, so that it runs first.
  useEffect(() => {
    fetchLatest.current = fetchPage;
  });

  useEffect(() => {
    const controller = new AbortController();
    stop.current = controller.signal;
    asking.current = false;
    const fetch = fetchLatest.current;
    void retried((signal) => fetch("", signal), controller.signal).then(
      (page) => {
        if (!page || controller.signal.aborted) return;
        setListed({
          key,
          items: page.items,
          nextToken: page.nextToken,
          loadingMore: false,
        });
      },
    );
    return () => {
      controller.abort();
    };
  }, [retried, key]);

  const current = listed.key === key;
  const nextToken = current ? listed.nextToken : "";

  const showMore = useCallback(() => {
    const signal = stop.current;
    if (!signal || asking.current || nextToken === "") return;
    asking.current = true;
    setListed((now) => ({ ...now, loadingMore: true }));
    const fetch = fetchLatest.current;
    void retried((inner) => fetch(nextToken, inner), signal).then((page) => {
      if (!page || signal.aborted) return;
      asking.current = false;
      setListed((now) => ({
        ...now,
        items: [...(now.items ?? []), ...page.items],
        nextToken: page.nextToken,
        loadingMore: false,
      }));
    });
  }, [retried, nextToken]);

  const update = useCallback((change: (item: T) => T) => {
    setListed((now) => ({ ...now, items: now.items?.map(change) ?? null }));
  }, []);

  return {
    items: current ? listed.items : null,
    more: nextToken !== "",
    loadingMore: current && listed.loadingMore,
    showMore,
    update,
  };
}

function empty<T>(key: string): Listed<T> {
  return { key, items: null, nextToken: "", loadingMore: false };
}
