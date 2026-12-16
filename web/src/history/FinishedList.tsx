import type { Ref } from "react";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import { FinishedRow } from "./FinishedRow";
import styles from "./FinishedRow.module.css";

/** Finished games' rows, in the order given. */
export function FinishedList({
  games,
  userId,
  headingLevel,
  ref,
}: {
  games: readonly FinishedGame[];
  userId: bigint;
  headingLevel: 2 | 3;
  ref?: Ref<HTMLUListElement>;
}) {
  return (
    <ul className={styles.list} ref={ref}>
      {games.map((game) => (
        <li key={String(game.gameId)}>
          <FinishedRow
            game={game}
            userId={userId}
            headingLevel={headingLevel}
          />
        </li>
      ))}
    </ul>
  );
}
