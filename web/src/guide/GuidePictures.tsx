import { create } from "@bufbuild/protobuf";
import type { ReactNode } from "react";
import { useTranslations } from "use-intl";
import { NextGameLink } from "../app/Header";
import { AiSeats, setupModel } from "../game/Setup";
import {
  CardSchema,
  GameSnapshotSchema,
  PregameStateSchema,
  Rank,
  Seat,
  Suit,
  Trump,
  type AiOffer,
} from "../gen/nommie/v1/game_pb";
import { PlayingCard } from "../table/PlayingCard";
import { useNameWords } from "../table/PlayView";
import { Scoreboard } from "../table/Scoreboard";
import { SeatPlate } from "../table/SeatPlate";
import { TablePills } from "../table/Table";
import { seatNames } from "../table/seatNames";
import type { SeatView } from "../table/tableModel";
import styles from "./GuidePage.module.css";

/**
 * A picture made of the table's own parts, so that it looks as the table
 * does in every theme. It is inert: nothing in it can be pressed or
 * focused, and assistive technology skips it, since the text beside it says
 * what it shows.
 */
function Picture({ children }: { children: ReactNode }) {
  return (
    <div className={styles.picture} inert aria-hidden="true">
      {children}
    </div>
  );
}

/** The cards dealt in each round, which the engine deals. */
export const HAND_SIZES = [
  13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 2, 2, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
  12, 13,
] as const;

const MOST_CARDS = 13;

/** A bar for each round, as tall as its hand, with its size above it. */
export function HandSizes() {
  const t = useTranslations("guide.rules.rounds");

  return (
    <div
      className={styles.sizes}
      role="img"
      aria-label={t("chart", { sizes: HAND_SIZES.join(", ") })}
    >
      {HAND_SIZES.map((size, index) => (
        <span
          // The list never changes, so the index is the bar's identity.
          key={index}
          className={styles.size}
          title={t("round", { n: index + 1, cards: size })}
        >
          <span className={styles.sizeNumber} aria-hidden="true">
            {size}
          </span>
          <span
            className={styles.bar}
            style={{ height: `${String((size / MOST_CARDS) * 100)}%` }}
          />
        </span>
      ))}
    </div>
  );
}

const TRICK = [
  { suit: Suit.SPADES, rank: Rank.KING },
  { suit: Suit.SPADES, rank: Rank.ACE },
  { suit: Suit.HEARTS, rank: Rank.THREE },
  { suit: Suit.SPADES, rank: Rank.FIVE },
] as const;

/** Spades led, hearts trumps: the three of hearts beats the ace. */
export function TrumpTrick() {
  return (
    <Picture>
      <div className={styles.trick}>
        {TRICK.map((each, index) => (
          <PlayingCard
            key={`${String(each.suit)}-${String(each.rank)}`}
            card={create(CardSchema, each)}
            winning={each.suit === Suit.HEARTS}
            style={{
              left: `calc(${String(index)} * var(--guide-card-step))`,
              top: 0,
              width: "var(--guide-card-width)",
              height: "calc(1.4 * var(--guide-card-width))",
            }}
          />
        ))}
      </div>
    </Picture>
  );
}

function seat(
  fields: Partial<SeatView> & Pick<SeatView, "seat" | "name">,
): SeatView {
  return {
    position: "bottom",
    viewer: false,
    ai: null,
    dealer: false,
    toAct: false,
    wonTrick: false,
    bid: null,
    won: null,
    total: 0,
    leading: false,
    result: null,
    ...fields,
  };
}

/** Sample seats: the viewer's, then three more in the order of play. */
function useSampleSeats(): SeatView[] {
  return [
    seat({
      seat: Seat.SEAT_1,
      name: { name: "Sam", ai: false },
      viewer: true,
      toAct: true,
      bid: 2,
      won: 1,
      total: 64,
      leading: true,
    }),
    seat({
      seat: Seat.SEAT_2,
      name: { name: "HAL", ai: true },
      dealer: true,
      bid: 3,
      won: 2,
      total: 51,
    }),
    seat({
      seat: Seat.SEAT_3,
      name: { name: "Kim", ai: false },
      bid: 0,
      won: 0,
      total: 58,
    }),
    seat({
      seat: Seat.SEAT_4,
      name: { name: "Lee", ai: false },
      bid: 1,
      won: 1,
      total: 47,
    }),
  ];
}

/** Two seats: the viewer's, whose turn it is, and the dealer's. */
export function Seats() {
  const [mine, dealer] = useSampleSeats();

  return (
    <Picture>
      <div className={styles.seats}>
        {[mine, dealer].map(
          (each) =>
            each && (
              <ul key={each.seat} className={styles.seatList}>
                <SeatPlate seat={each} style={{ inset: 0 }} />
              </ul>
            ),
        )}
      </div>
    </Picture>
  );
}

/** The two pills, at a round of 5 cards with 4 bid and hearts trumps. */
export function Pills() {
  return (
    <Picture>
      <div className={styles.pills}>
        <TablePills
          bidsMade={4}
          handSize={5}
          trump={Trump.HEARTS}
          bidsStyle={{
            left: 0,
            top: 0,
            width: "var(--guide-pill-wide)",
            height: "var(--guide-pill-height)",
          }}
          trumpStyle={{
            right: 0,
            top: 0,
            width: "var(--guide-pill-height)",
            height: "var(--guide-pill-height)",
          }}
        />
      </div>
    </Picture>
  );
}

/** The scores, from the viewer's seat. */
export function Scores() {
  const seats = useSampleSeats();

  return (
    <Picture>
      <div className={styles.scores}>
        <Scoreboard seats={seats} rounds={[]} />
      </div>
    </Picture>
  );
}

/** "Next Game", with two games waiting. */
export function NextGame() {
  return (
    <Picture>
      <NextGameLink gameId={0n} waiting={2} />
    </Picture>
  );
}

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4];

const NO_ACTION = {
  action: null,
  run: () => Promise.resolve(false),
  onHome: () => undefined,
};

/** Names for the AI seats in the pictures, from the server's pool. */
const GUIDE_AI_NAMES = ["HAL", "ENIAC"];

/**
 * The host's AI panel, with the first two players offered seated beside
 * the host and a free seat. Nothing shows until the list has arrived.
 */
export function AiPanel({ offers }: { offers: readonly AiOffer[] }) {
  const words = useNameWords();
  const seated = offers.slice(0, 2);
  const pregame = create(PregameStateSchema, {
    seats: [
      {
        occupant: {
          kind: { case: "human", value: { userId: 1n, displayName: "Sam" } },
        },
        ready: true,
      },
      ...seated.map((offer, index) => ({
        occupant: {
          kind: {
            case: "ai" as const,
            value: {
              personality: offer.personality,
              name: offer.name,
              difficulty: offer.difficulties[0],
              displayName: GUIDE_AI_NAMES[index],
            },
          },
        },
        ready: true,
      })),
      ...Array.from({ length: 3 - seated.length }, () => ({})),
    ],
    hostUserId: 1n,
    viewerIsHost: true,
    freeSeats: SEATS.slice(1 + seated.length),
    offeredAi: [...offers],
  });
  const snapshot = create(GameSnapshotSchema, {
    viewer: { seat: Seat.SEAT_1 },
  });
  const names = seatNames(
    pregame.seats.map((each) => each.occupant),
    words,
  );

  return (
    <Picture>
      <div className={styles.aiPanel}>
        <AiSeats
          model={setupModel(snapshot, pregame, names)}
          control={NO_ACTION}
        />
      </div>
    </Picture>
  );
}
