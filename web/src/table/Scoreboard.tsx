import { useRef, useState } from "react";
import { useTranslations } from "use-intl";
import controls from "../styles/controls.module.css";
import { AiLabel } from "./AiLabel";
import { PlayerName } from "./PlayerName";
import { RoundHistory } from "./RoundHistory";
import type { HistoryRound, SeatView } from "./tableModel";
import styles from "./Scoreboard.module.css";

/**
 * Each seat's points, keyed by seat and listed from the viewer's in the
 * order of play, so that the rows never move. The leader is highlighted.
 * The history of the completed rounds opens from here.
 */
export function Scoreboard({
  seats,
  rounds,
}: {
  seats: readonly SeatView[];
  rounds: readonly HistoryRound[];
}) {
  const t = useTranslations("table");
  const [open, setOpen] = useState(false);
  const historyButton = useRef<HTMLButtonElement>(null);

  return (
    <div className={styles.board}>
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
                {seat.ai && (
                  <AiLabel ai={seat.ai} standsInFor={seat.name.standsInFor} />
                )}
                {seat.leading && (
                  <span className={styles.hidden}>{t("leading")}</span>
                )}
              </th>
              <td className={styles.total}>{seat.total}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {/* Outside the caption, which names the table. */}
      <button
        ref={historyButton}
        type="button"
        className={[controls.quiet, styles.history].join(" ")}
        onClick={() => {
          setOpen(true);
        }}
      >
        {t("history.button")}
      </button>
      {open && (
        <RoundHistory
          seats={seats}
          rounds={rounds}
          onClose={() => {
            setOpen(false);
            historyButton.current?.focus();
          }}
        />
      )}
    </div>
  );
}
