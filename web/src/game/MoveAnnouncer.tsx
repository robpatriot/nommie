import { useEffect, useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { useServices } from "../app/services";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { Hold } from "../live/display";
import {
  createAnnouncer,
  type Announcement,
  type Announcer,
  type ShownView,
} from "../table/announcer";
import { handSuit, trumpSuit } from "../table/cards";
import { rankKey } from "../table/PlayingCard";
import { useNameWords } from "../table/PlayView";
import { shownModel } from "../table/shownModel";
import styles from "./MoveAnnouncer.module.css";

/**
 * Says what happens at the table to a screen reader: each move, who won a
 * trick, the end of a round and of the game, and whose turn it is. It is the
 * game's one live region, drawn beside the room's views so that it lasts
 * from the setup room to the end, and never says what the table does not yet
 * show.
 */
export function MoveAnnouncer({
  snapshot,
  hold,
}: {
  snapshot: GameSnapshot;
  hold: Hold | null;
}) {
  const { clock } = useServices();
  const words = useNameWords();
  const [said, setSaid] = useState<Announcement | null>(null);
  const announcer = useRef<Announcer | null>(null);

  useEffect(() => {
    const made = createAnnouncer(clock, setSaid);
    announcer.current = made;
    return () => {
      made.close();
    };
  }, [clock]);

  // After every render: what has not changed gives nothing to say.
  useEffect(() => {
    const model = shownModel(snapshot, hold, words);
    const view: ShownView | null = model
      ? { kind: "table", model }
      : viewWithoutTable(snapshot);
    if (view) announcer.current?.show(view);
  });

  return (
    <div className={styles.region}>
      <div className={styles.hidden} aria-live="polite" aria-atomic="true">
        {said && <Words key={said.id} said={said} />}
      </div>
    </div>
  );
}

function viewWithoutTable(snapshot: GameSnapshot): ShownView | null {
  switch (snapshot.state.case) {
    case "pregame":
      return { kind: "setup" };
    case "finished":
      return { kind: "over" };
    default:
      return null;
  }
}

function Words({ said }: { said: Announcement }) {
  const t = useTranslations("table.announce");
  const cards = useTranslations("cards");

  const sentences = said.moves.map((move) => {
    switch (move.kind) {
      case "bid":
        return t("bid", { name: move.name, n: move.tricks });
      case "trump": {
        const suit = trumpSuit(move.trump);
        return suit === null ? t("noTrumps") : t("trumps", { suit });
      }
      case "card":
        return t("played", {
          name: move.name,
          card: cards("name", {
            rank: rankKey(move.card.rank),
            suit: handSuit(move.card.suit),
          }),
        });
      case "trickWon":
        return move.viewer ? t("youWon") : t("won", { name: move.name });
      case "roundOver":
        return t("roundOver", { n: move.round });
      case "gameOver":
        return t("gameOver");
    }
  });
  if (said.turn) {
    sentences.push(
      said.turn.viewer ? t("yourTurn") : t("waiting", { name: said.turn.name }),
    );
  }
  return <p>{sentences.join(" ")}</p>;
}
