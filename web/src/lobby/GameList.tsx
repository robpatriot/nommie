import { useId } from "react";
import { useTranslations } from "use-intl";
import type { LobbyGame } from "../gen/nommie/v1/lobby_pb";
import { GameCard } from "./GameCard";
import type { LobbyAction, LobbyActions } from "./lobbyActions";
import { matches, type ListKind } from "./lobbyModel";
import styles from "./GameList.module.css";

/** One of the lobby's three panels, its games in the server's order. */
export function GameList({
  list,
  games,
  total = 0,
  query,
  userId,
  now,
  waiting,
  current,
  confirming,
  actions,
}: {
  list: ListKind;
  /** Null until the first lists arrive. */
  games: readonly LobbyGame[] | null;
  /** How many games there are, for a list the server may cut short. */
  total?: number;
  query: string;
  userId: bigint;
  now: number;
  waiting: readonly bigint[];
  current: LobbyAction | null;
  confirming: bigint | null;
  actions: LobbyActions;
}) {
  const t = useTranslations();
  const headingId = useId();
  const shown = games?.filter((game) => matches(game, query)) ?? [];

  let body;
  if (games === null) {
    body = <p className={styles.message}>{t("loading")}</p>;
  } else if (games.length === 0) {
    body = <p className={styles.empty}>{t(`lobby.lists.${list}.empty`)}</p>;
  } else if (shown.length === 0) {
    body = <p className={styles.empty}>{t("lobby.search.noMatches")}</p>;
  } else {
    body = (
      <div className={styles.cards}>
        {shown.map((game) => (
          <GameCard
            key={String(game.gameId)}
            list={list}
            game={game}
            userId={userId}
            now={now}
            yourTurn={waiting.includes(game.gameId)}
            current={current}
            confirming={confirming}
            actions={actions}
          />
        ))}
      </div>
    );
  }

  return (
    <section
      className={styles.panel}
      data-list={list}
      aria-labelledby={headingId}
    >
      <h2 className={styles.title} id={headingId}>
        {t(`lobby.lists.${list}.title`)}
      </h2>
      {/* Shown during a search too, which looks only at the games sent. */}
      {games !== null && total > games.length && (
        <p className={styles.message}>
          {t("lobby.lists.newestOnly", { shown: games.length, total })}
        </p>
      )}
      {body}
    </section>
  );
}
