import { timestampMs } from "@bufbuild/protobuf/wkt";
import { Link } from "@tanstack/react-router";
import { useId } from "react";
import { useLocale, useTranslations } from "use-intl";
import type { FinishedGame } from "../gen/nommie/v1/lobby_pb";
import { PlayerName } from "../table/PlayerName";
import { useNameWords } from "../table/PlayView";
import { seatNames } from "../table/seatNames";
import controls from "../styles/controls.module.css";
import { ranked } from "./historyModel";
import styles from "./FinishedRow.module.css";

/**
 * One finished game, as the lobby's panel and the history page show it: its
 * name, when it ended, the four seats by score with the winners marked,
 * and a link to the game.
 */
export function FinishedRow({
  game,
  userId,
  headingLevel,
}: {
  game: FinishedGame;
  userId: bigint;
  /** 3 under the lobby panel's heading, 2 on the history page. */
  headingLevel: 2 | 3;
}) {
  const t = useTranslations();
  const titleId = useId();
  const words = useNameWords();
  // Names come from the seats in seat order, since names that are alike are
  // numbered in that order, whatever each seat's place by score.
  const names = seatNames(
    game.seats.map((seat) => seat.occupant),
    words,
  );
  const Heading = headingLevel === 2 ? "h2" : "h3";
  const gameId = String(game.gameId);

  return (
    <article className={styles.row} aria-labelledby={titleId}>
      <div className={styles.top}>
        <div className={styles.heading}>
          <p className={styles.kicker}>
            {t("lobby.card.game", { id: gameId })}
          </p>
          <Heading className={styles.title} id={titleId}>
            {game.name}
          </Heading>
        </div>
        <p className={styles.ended}>
          <Ended game={game} />
        </p>
      </div>
      <ol className={styles.seats}>
        {ranked(game.seats, names).map(({ index, seat, name, winner }) => {
          const kind = seat.occupant?.kind;
          return (
            <li key={index} className={styles.seat} data-winner={winner}>
              <span className={styles.who}>
                {winner && (
                  <>
                    <span className={styles.star} aria-hidden="true">
                      ★
                    </span>
                    <span className={styles.hidden}>
                      {t("history.row.winner")}
                    </span>
                  </>
                )}
                {name && (
                  <PlayerName
                    seat={{
                      name,
                      viewer:
                        kind?.case === "human" && kind.value.userId === userId,
                    }}
                  />
                )}
              </span>
              <span className={styles.score}>{String(seat.score)}</span>
            </li>
          );
        })}
      </ol>
      <div className={styles.controls}>
        <Link
          to="/games/$gameId"
          params={{ gameId }}
          className={controls.quiet}
        >
          {t("history.row.view")}
        </Link>
      </div>
    </article>
  );
}

/**
 * The end as a date and a time of day, in the page's language and the
 * browser's time zone: the history reaches back months, where an age
 * says little.
 */
function Ended({ game }: { game: FinishedGame }) {
  const locale = useLocale();
  if (!game.endedAt) return "–";
  const ended = new Date(timestampMs(game.endedAt));
  return (
    <time dateTime={ended.toISOString()}>
      {new Intl.DateTimeFormat(locale, {
        dateStyle: "medium",
        timeStyle: "short",
      }).format(ended)}
    </time>
  );
}
