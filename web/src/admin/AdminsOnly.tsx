import { create } from "@bufbuild/protobuf";
import { Link } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { MessageCard } from "../app/MessageCard";
import { CardSchema, Rank, Suit } from "../gen/nommie/v1/game_pb";
import { PlayingCard } from "../table/PlayingCard";
import controls from "../styles/controls.module.css";
import cards from "../table/PlayingCard.module.css";
import styles from "./AdminsOnly.module.css";

/** The width of a card of the picture, in the picture's em; its height is 1.4 times it. */
const CARD_WIDTH = 4.5;

/** The hand that cannot follow: placed from the left, in em, and turned. */
const FAN = [
  { suit: Suit.CLUBS, rank: Rank.SEVEN, left: 8, rotate: -12 },
  { suit: Suit.HEARTS, rank: Rank.JACK, left: 9.5, rotate: 0 },
  { suit: Suit.SPADES, rank: Rank.THREE, left: 11, rotate: 12 },
] as const;

/**
 * What someone who is not an admin sees at an admin address. "Admins" was
 * led, as if it were a suit, and they hold none: the picture is an ace of
 * admins and a hand without one, dimmed as the table dims the cards that
 * may not be played. The line under the joke says plainly what
 * is wrong.
 */
export function AdminsOnly() {
  const t = useTranslations();

  return (
    <MessageCard
      title={t("admin.only.title")}
      picture={
        <div className={styles.frame}>
          <div className={styles.picture} aria-hidden="true">
            <AceOfAdmins />
            {FAN.map(({ suit, rank, left, rotate }) => (
              <PlayingCard
                key={rank}
                card={create(CardSchema, { suit, rank })}
                dimmed
                style={{
                  ...cardSize(left, 0.5),
                  rotate: `${String(rotate)}deg`,
                  transformOrigin: "center bottom",
                }}
              />
            ))}
          </div>
        </div>
      }
    >
      <p>{t("admin.only.body")}</p>
      <Link to="/" className={controls.quiet}>
        {t("notFound.lobby")}
      </Link>
    </MessageCard>
  );
}

function cardSize(left: number, top: number) {
  return {
    left: `${String(left)}em`,
    top: `${String(top)}em`,
    width: `${String(CARD_WIDTH)}em`,
    height: `${String(CARD_WIDTH * 1.4)}em`,
  };
}

/** The card that was led: an ace whose suit is a key. */
function AceOfAdmins() {
  const t = useTranslations("cards");
  const corner = (
    <>
      <span>{t("rank", { rank: "ace" })}</span>
      <span className={cards.suit}>🔑</span>
    </>
  );

  return (
    <div className={cards.card} style={cardSize(0, 0.5)}>
      <div className={[cards.face, cards.black].join(" ")}>
        <span className={cards.corner}>{corner}</span>
        <span className={cards.pip}>🔑</span>
        <span className={[cards.corner, cards.turned].join(" ")}>{corner}</span>
      </div>
    </div>
  );
}
