import { useServices } from "../app/services";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import { usePagedList, type PagedList } from "../paging/usePagedList";

/**
 * The signed-in user's finished games, newest first, `pageSize` at a
 * time, fetched when the component mounts and never refreshed.
 */
export function useFinishedGames(pageSize: number): PagedList<FinishedGame> {
  const { api } = useServices();
  return usePagedList("finished", async (pageToken, signal) => {
    const page = await api.lobby.listFinishedGames(
      { pageSize, pageToken },
      { signal },
    );
    return { items: page.games, nextToken: page.nextPageToken };
  });
}
