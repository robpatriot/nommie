import { useCallback, useEffect, useRef, useState } from "react";
import { useServices } from "../app/services";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";

export interface FinishedGamesView {
  /** The games listed so far, newest first; null until the first page. */
  readonly games: readonly FinishedGame[] | null;
  /** A further page exists. */
  readonly more: boolean;
  /** The next page has been asked for and not yet answered. */
  readonly loadingMore: boolean;
  /** Asks for the next page; nothing while one is asked for or none is left. */
  readonly showMore: () => void;
}

interface Listed {
  readonly games: readonly FinishedGame[] | null;
  readonly nextToken: string;
  readonly loadingMore: boolean;
}

const NOTHING_YET: Listed = { games: null, nextToken: "", loadingMore: false };

/**
 * The signed-in user's finished games, `pageSize` at a time, fetched when
 * the component mounts and never refreshed. Unmounting stops any request
 * still being retried, and an answer that arrives later is ignored.
 */
export function useFinishedGames(pageSize: number): FinishedGamesView {
  const { finishedGames } = useServices();
  const [listed, setListed] = useState<Listed>(NOTHING_YET);
  const stop = useRef<AbortSignal | null>(null);
  // A second press may come before the disabled button is drawn.
  const asking = useRef(false);

  useEffect(() => {
    const controller = new AbortController();
    stop.current = controller.signal;
    asking.current = false;
    void finishedGames.page(pageSize, "", controller.signal).then((page) => {
      if (!page || controller.signal.aborted) return;
      setListed({
        games: page.games,
        nextToken: page.nextPageToken,
        loadingMore: false,
      });
    });
    return () => {
      controller.abort();
    };
  }, [finishedGames, pageSize]);

  const showMore = useCallback(() => {
    const signal = stop.current;
    if (!signal || asking.current || listed.nextToken === "") return;
    asking.current = true;
    setListed((current) => ({ ...current, loadingMore: true }));
    void finishedGames.page(pageSize, listed.nextToken, signal).then((page) => {
      if (!page || signal.aborted) return;
      asking.current = false;
      setListed((current) => ({
        games: [...(current.games ?? []), ...page.games],
        nextToken: page.nextPageToken,
        loadingMore: false,
      }));
    });
  }, [finishedGames, pageSize, listed.nextToken]);

  return {
    games: listed.games,
    more: listed.nextToken !== "",
    loadingMore: listed.loadingMore,
    showMore,
  };
}
