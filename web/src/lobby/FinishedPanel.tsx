import { Link } from "@tanstack/react-router";
import { useId } from "react";
import { useTranslations } from "use-intl";
import type { Occupant } from "../gen/nommie/v1/game_pb";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import { FinishedList } from "../history/FinishedList";
import { matches } from "./lobbyModel";
import styles from "./GameList.module.css";

/** Whether a finished game matches the lobby's search, by the live lists' rule. */
export function finishedMatches(game: FinishedGame, query: string): boolean {
  const seats = game.seats
    .map((seat) => seat.occupant)
    .filter((occupant): occupant is Occupant => occupant !== undefined);
  return matches({ name: game.name, gameId: game.gameId, seats }, query);
}

/**
 * The lobby's last panel: the person's most recent finished games, and
 * the way to the history page. Fetched once each time the lobby opens.
 */
export function FinishedPanel({
  games,
  query,
  userId,
}: {
  /** Null until the first page arrives. */
  games: readonly FinishedGame[] | null;
  query: string;
  userId: bigint;
}) {
  const t = useTranslations();
  const headingId = useId();
  const shown = games?.filter((game) => finishedMatches(game, query)) ?? [];

  let body;
  if (games === null) {
    body = <p className={styles.message}>{t("loading")}</p>;
  } else if (games.length === 0) {
    body = <p className={styles.empty}>{t("lobby.lists.finished.empty")}</p>;
  } else if (shown.length === 0) {
    body = <p className={styles.empty}>{t("lobby.search.noMatches")}</p>;
  } else {
    body = <FinishedList games={shown} userId={userId} headingLevel={3} />;
  }

  return (
    <section
      className={styles.panel}
      data-list="finished"
      aria-labelledby={headingId}
    >
      <h2 className={styles.title} id={headingId}>
        {t("lobby.lists.finished.title")}
      </h2>
      {body}
      {games !== null && games.length > 0 && (
        <p>
          <Link to="/history" className={styles.all}>
            {t("lobby.lists.finished.all")}
          </Link>
        </p>
      )}
    </section>
  );
}
