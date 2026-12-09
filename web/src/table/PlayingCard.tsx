import type { CSSProperties } from "react";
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
 */
export function PlayingCard({
  card,
  style,
  dimmed = false,
}: {
  card: Card;
  style: CSSProperties;
  dimmed?: boolean;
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

  return (
    <div
      role="img"
      aria-label={t("name", { rank: rankKey(card.rank), suit })}
      className={styles.card}
      data-dimmed={dimmed || undefined}
      style={style}
    >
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
        <span className={[styles.corner, styles.turned].join(" ")}>
          {corner}
        </span>
      </div>
    </div>
  );
}
