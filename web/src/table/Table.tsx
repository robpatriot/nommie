import { useEffect, useRef, useState, type CSSProperties } from "react";
import { useTranslations } from "use-intl";
import type { Card, Trump } from "../gen/nommie/v1/game_pb";
import { cardKey, sameCard, trumpSuit } from "./cards";
import type { PendingMove } from "../live/pendingMove";
import { placeTrick, type Rect, type TableLayout } from "./layout";
import { PlayingCard, rankKey, suitSymbol } from "./PlayingCard";
import { handSuit } from "./cards";
import { SeatPlate } from "./SeatPlate";
import type { TableModel } from "./tableModel";
import { trickJitter } from "./trickJitter";
import styles from "./Table.module.css";

function place(rect: Rect): CSSProperties {
  return {
    left: rect.x,
    top: rect.y,
    width: rect.width,
    height: rect.height,
  };
}

/** `rect`, measured from the corner of `area` that holds it. */
function inArea(rect: Rect, area: Rect): Rect {
  return { ...rect, x: rect.x - area.x, y: rect.y - area.y };
}

/**
 * The seats, the trick and the viewer's hand, each where the layout puts
 * it. It draws what it is given and decides nothing.
 *
 * On the viewer's turn to play, the cards they may play are controls.
 * With confirmation, choosing one raises it, and the strip's button plays
 * it. Choosing the raised card again puts it back, except from the
 * keyboard, where it plays the card, so that a card can be played without
 * leaving the hand. Without confirmation, choosing a card plays it, and the
 * strip has a line of status in the button's place.
 */
export function Table({
  model,
  layout,
  hand,
  pending,
  confirm = true,
  onPlay,
}: {
  model: TableModel;
  layout: TableLayout;
  /** The hand's cards, in the order of the layout's places for them. */
  hand: readonly Card[];
  /** The viewer's move the server has not yet shown, if any. */
  pending: PendingMove | null;
  /** Whether a card is chosen first and played by the strip's button. */
  confirm?: boolean;
  onPlay: (card: Card) => void;
}) {
  const t = useTranslations("table");
  const [chosenCard, setChosenCard] = useState<Card | null>(null);
  const playable = pending ? null : model.playable;
  // A card stays chosen only while it may still be played, and while cards
  // are confirmed.
  const chosen =
    confirm &&
    chosenCard &&
    playable?.some((each) => sameCard(each, chosenCard))
      ? chosenCard
      : null;
  const isChosen = chosen !== null;
  // Forgotten, not only hidden: it must not come back chosen on a later
  // turn, when one key would play it.
  if (chosenCard && !chosen) {
    setChosenCard(null);
  }

  // When the viewer's turn to play comes and nothing has the focus, as
  // after their last move took its control away, the first card they may
  // play takes it, so that the keyboard is already in the hand.
  const handList = useRef<HTMLUListElement>(null);
  const canChoose = playable !== null;
  useEffect(() => {
    if (
      canChoose &&
      (!document.activeElement || document.activeElement === document.body)
    ) {
      handList.current?.querySelector<HTMLElement>("button")?.focus();
    }
  }, [canChoose]);

  useEffect(() => {
    if (!isChosen) return;
    // Pressing anywhere but a card or the strip's button puts the card back.
    const onPointerDown = (event: PointerEvent) => {
      if (
        !(event.target instanceof Element) ||
        !event.target.closest("[data-card-control]")
      ) {
        setChosenCard(null);
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
    };
  }, [isChosen]);

  const play = (each: Card) => {
    setChosenCard(null);
    onPlay(each);
  };
  const card = { width: layout.cardWidth, height: layout.cardHeight };
  const box = layout.trickBox;
  const trick = placeTrick(
    layout.trick,
    layout.cardWidth,
    box,
    model.trick.plays.map((play) => play.position),
    trickJitter(model.round, model.trick.number),
  );

  return (
    <div
      className={styles.table}
      style={{ width: layout.size.width, height: layout.size.height }}
    >
      <ul className={styles.list} aria-label={t("seats")}>
        {model.seats.map((seat) => (
          <SeatPlate
            key={seat.seat}
            seat={seat}
            style={place(layout.seats[seat.position])}
          />
        ))}
      </ul>

      <div className={styles.trickArea} style={place(layout.trickArea)}>
        <Pills model={model} layout={layout} />
        {layout.pictures && (
          <>
            <span
              className={styles.picture}
              data-side="left"
              aria-hidden="true"
              style={place(inArea(layout.pictures.left, layout.trickArea))}
            />
            <span
              className={styles.picture}
              data-side="right"
              aria-hidden="true"
              style={place(inArea(layout.pictures.right, layout.trickArea))}
            />
          </>
        )}
        <ol
          className={styles.list}
          aria-label={t("trick")}
          style={place({
            ...box,
            x: box.x - layout.trickArea.x,
            y: box.y - layout.trickArea.y,
          })}
        >
          {model.trick.plays.map((play, i) => {
            const at = trick[i];
            if (!at) return null;
            const seat = model.seats.find((each) => each.seat === play.seat);
            const name = seat?.name.name;
            return (
              <li key={cardKey(play.card)}>
                <PlayingCard
                  card={play.card}
                  winning={play.winning}
                  player={seat?.viewer ? t("you") : name}
                  // The viewer's own card, greyed while it is slow to send.
                  dimmed={
                    pending?.sending === true &&
                    pending.move.kind === "card" &&
                    sameCard(pending.move.card, play.card)
                  }
                  style={{ ...card, left: at.x, top: at.y, zIndex: at.z }}
                />
                {at.label && (
                  // The card's own name says who played it.
                  <span
                    className={styles.label}
                    aria-hidden="true"
                    style={place(at.label)}
                  >
                    {name}
                  </span>
                )}
              </li>
            );
          })}
        </ol>
      </div>

      {layout.hand && (
        <div className={styles.handPanel} style={place(layout.hand.panel)} />
      )}

      {layout.hand && (
        <HandStrip
          model={model}
          pending={pending}
          chosen={chosen}
          confirm={confirm}
          allPlayable={playable !== null && playable.length === hand.length}
          onPlay={play}
          style={place(layout.hand.strip)}
        />
      )}

      {layout.hand && (
        <ul
          ref={handList}
          className={styles.list}
          aria-label={t("hand")}
          style={place(layout.hand.area)}
        >
          {hand.map((each, i) => {
            const at = layout.hand?.cards[i];
            if (!at) return null;
            const area = layout.hand?.area ?? { x: 0, y: 0 };
            const mayPlay =
              playable?.some((other) => sameCard(other, each)) ?? false;
            const raised = chosen !== null && sameCard(chosen, each);
            return (
              <li key={cardKey(each)}>
                <PlayingCard
                  card={each}
                  dimmed={model.playable !== null && !mayPlay}
                  chosen={raised}
                  onChoose={
                    mayPlay
                      ? (event) => {
                          if (!confirm) {
                            play(each);
                          } else if (!raised) {
                            setChosenCard(each);
                          } else if (event.detail === 0) {
                            // Activated from the keyboard, not by a pointer.
                            play(each);
                          } else {
                            setChosenCard(null);
                          }
                        }
                      : undefined
                  }
                  style={{
                    ...card,
                    left: at.x - area.x,
                    top: at.y - area.y,
                    // Over every other card of both rows.
                    zIndex: raised ? at.z + 1000 : at.z,
                  }}
                />
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

/**
 * The strip above the hand: its title, the button that plays the chosen
 * card, and a note when any card may be played, so that a hand with nothing
 * dimmed is known to be the server's answer. The button is shown during
 * play, except while a round's last trick is held, and stays in the middle;
 * the title and the note are each shown where they fit beside it. Without
 * confirmation a line of status takes the button's place, on the same
 * terms.
 */
function HandStrip({
  model,
  pending,
  chosen,
  confirm,
  allPlayable,
  onPlay,
  style,
}: {
  model: TableModel;
  pending: PendingMove | null;
  chosen: Card | null;
  confirm: boolean;
  allPlayable: boolean;
  onPlay: (card: Card) => void;
  style: CSSProperties;
}) {
  const t = useTranslations("table");
  const cards = useTranslations("cards");
  const playing = pending?.move.kind === "card";
  const canPlay = !pending && model.playable !== null;

  // During a hold, the trick's winner is the one who plays next.
  const next = model.held
    ? model.seats.find((seat) => seat.wonTrick)
    : model.toAct;
  const waiting =
    next && !next.viewer ? t("play.waiting", { name: next.name.name }) : null;

  // The spoken name starts with the words shown, and adds the card chosen.
  let text = t("play.button");
  let label: string | undefined;
  // The line shown in the button's place without confirmation.
  let status: string | null = null;
  if (playing) {
    text = status = t("play.playing");
  } else if (model.pausing) {
    text = status = t("play.pausing");
  } else if (canPlay) {
    status = t("play.tapToPlay");
    if (chosen) {
      label = t("play.chosen", {
        card: cards("name", {
          rank: rankKey(chosen.rank),
          suit: handSuit(chosen.suit),
        }),
      });
    }
  } else if (waiting) {
    text = status = waiting;
  }
  const inPlay = model.phase === "playing" && model.held !== "round";

  return (
    <div className={styles.strip} style={style}>
      <div className={styles.stripTitle} aria-hidden="true">
        <span>{t("hand")}</span>
      </div>
      {inPlay && !confirm && <p className={styles.status}>{status}</p>}
      {inPlay && confirm && (
        <button
          type="button"
          className={styles.play}
          aria-label={label}
          disabled={!canPlay || !chosen}
          data-card-control
          onClick={() => {
            if (chosen) onPlay(chosen);
          }}
        >
          {text}
        </button>
      )}
      <div className={styles.stripNote}>
        {canPlay && allPlayable && (
          <span
            className={styles.note}
            role="img"
            aria-label={t("play.anyCardFull")}
            title={t("play.anyCardFull")}
          >
            <span aria-hidden="true">{t("play.anyCard")}</span>
          </span>
        )}
      </div>
    </div>
  );
}

/**
 * The bids against the cards dealt, and the trump, in the trick area's top
 * corners. Each says in full what it shows in short.
 */
function Pills({ model, layout }: { model: TableModel; layout: TableLayout }) {
  const area = layout.trickArea;
  const within = (rect: Rect): CSSProperties =>
    place({ ...rect, x: rect.x - area.x, y: rect.y - area.y });

  return (
    <TablePills
      bidsMade={model.bidsMade}
      handSize={model.handSize}
      trump={model.trump}
      bidsStyle={within(layout.pills.bids)}
      trumpStyle={within(layout.pills.trump)}
    />
  );
}

/** The two pills, each at the place and size its style gives. */
export function TablePills({
  bidsMade,
  handSize,
  trump,
  bidsStyle,
  trumpStyle,
}: {
  bidsMade: number;
  handSize: number;
  /** The round's trump, or null before it is chosen. */
  trump: Trump | null;
  bidsStyle: CSSProperties;
  trumpStyle: CSSProperties;
}) {
  const t = useTranslations("table");
  const bids = t("bids", { bids: bidsMade, tricks: handSize });
  const suit = trump === null ? null : trumpSuit(trump);
  const trumpWords =
    trump === null
      ? t("trumpsUndecided")
      : suit === null
        ? t("noTrumps")
        : t("trumps", { suit });

  return (
    <>
      <span
        className={styles.pill}
        role="img"
        aria-label={bids}
        title={bids}
        style={bidsStyle}
      >
        <span aria-hidden="true">
          {bidsMade}/{handSize}
        </span>
      </span>
      <span
        className={[styles.pill, styles.trump].join(" ")}
        role="img"
        aria-label={trumpWords}
        title={trumpWords}
        data-suit={suit ?? undefined}
        style={trumpStyle}
      >
        <span aria-hidden="true">
          {trump === null
            ? "\u2014"
            : suit === null
              ? t("noTrumpsShort")
              : suitSymbol(suit)}
        </span>
      </span>
    </>
  );
}
