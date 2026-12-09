import { useTranslations } from "use-intl";
import { PlayerName } from "./PlayerName";
import type { SeatView } from "./tableModel";
import styles from "./Scoreboard.module.css";

/**
 * Each seat's points, keyed by seat and listed from the viewer's in the
 * order of play, so that the rows never move. The leader is highlighted.
 */
export function Scoreboard({ seats }: { seats: readonly SeatView[] }) {
  const t = useTranslations("table");

  return (
    <table className={styles.scores}>
      <caption className={styles.caption}>{t("scores")}</caption>
      <tbody>
        {seats.map((seat) => (
          <tr
            key={seat.seat}
            className={seat.leading ? styles.leading : undefined}
          >
            <th scope="row" className={styles.player}>
              <PlayerName seat={seat} />
              {seat.leading && (
                <span className={styles.hidden}>{t("leading")}</span>
              )}
            </th>
            <td className={styles.total}>{seat.total}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
