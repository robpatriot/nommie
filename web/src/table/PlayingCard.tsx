import type { CSSProperties, MouseEvent } from "react";
import { useTranslations } from "use-intl";
import { Rank, type Card } from "../gen/nommie/v1/game_pb";
import { handSuit } from "./cards";
import type { HandSuit } from "./handRows";
import styles from "./PlayingCard.module.css";

const SYMBOLS: Readonly<Record<HandSuit, string>> = {
  spades: "♠",
  hearts: "♥",
  clubs: "♣",
  diamonds: "♦",
};

/** The message files' name for each rank. */
export function rankKey(rank: Rank): string {
  return Rank[rank].toLowerCase();
}

export function suitSymbol(suit: HandSuit): string {
  return SYMBOLS[suit];
}

/**
 * One card. Its size and place come from the layout, by `style`. Everything
 * on its face is a share of its width, so it looks the same at any size.
 * A card given `onChoose` is a control that may be chosen, and `chosen`
 * says whether it is; any other card is a picture.
 */
export function PlayingCard({
  card,
  style,
  dimmed = false,
  chosen = false,
  winning = false,
  player,
  onChoose,
}: {
  card: Card;
  style: CSSProperties;
  dimmed?: boolean;
  chosen?: boolean;
  /** The card that won its trick, marked with a ring and in its name. */
  winning?: boolean;
  /** Who played it, for its name, where nothing beside it says so. */
  player?: string | undefined;
  onChoose?: (event: MouseEvent) => void;
}) {
  const t = useTranslations("cards");
  const suit = handSuit(card.suit);
  const red = suit === "hearts" || suit === "diamonds";

  const corner = (
    <>
      <span>{t("rank", { rank: rankKey(card.rank) })}</span>
      <span className={styles.suit}>{SYMBOLS[suit]}</span>
    </>
  );

  const plainName = t("name", { rank: rankKey(card.rank), suit });
  const markedName = winning ? t("winning", { card: plainName }) : plainName;
  const name =
    player === undefined
      ? markedName
      : t("playedBy", { card: markedName, player });
  const face = (
    <div
      className={[
        styles.face,
        red ? styles.red : styles.black,
        dimmed && styles.dimmed,
      ]
        .filter(Boolean)
        .join(" ")}
      aria-hidden="true"
    >
      <span className={styles.corner}>{corner}</span>
      <span className={styles.pip}>{SYMBOLS[suit]}</span>
      <span className={[styles.corner, styles.turned].join(" ")}>{corner}</span>
    </div>
  );

  if (onChoose) {
    return (
      <button
        type="button"
        aria-label={name}
        aria-pressed={chosen}
        className={[styles.card, styles.control].join(" ")}
        style={style}
        onClick={onChoose}
        data-card-control
      >
        {face}
      </button>
    );
  }
  return (
    <div
      role="img"
      aria-label={name}
      className={styles.card}
      data-dimmed={dimmed || undefined}
      data-winning={winning || undefined}
      style={style}
    >
      {face}
    </div>
  );
}
