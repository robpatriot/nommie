import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { useTranslations } from "use-intl";
import { BidReason, Trump } from "../gen/nommie/v1/game_pb";
import type { Move, PendingMove } from "../live/pendingMove";
import { trumpSuit } from "./cards";
import type { HandSuit } from "./handRows";
import { PlayerName } from "./PlayerName";
import { suitSymbol } from "./PlayingCard";
import type { TableModel } from "./tableModel";
import styles from "./ActionPanel.module.css";

interface PanelProps {
  readonly model: TableModel;
  readonly pending: PendingMove | null;
  readonly onMove: (move: Move) => void;
}

/**
 * The side column's panel for the round's choices: the bid during bidding
 * and the trump during its choice, each with every seat's bid beneath.
 * Someone watching sees who is choosing and the bids alone. Nothing is
 * shown while cards are played. It is made afresh for each round.
 */
export function ActionPanel(props: PanelProps & { stacked: boolean }) {
  const t = useTranslations("table.panel");
  const { model } = props;
  // Kept here, above the form, which goes while a bid is pending: a bid
  // the server refuses comes back as it was typed.
  const [bidText, setBidText] = useState("");
  const toAct = model.toAct;
  if (model.phase === "playing" || !toAct) return null;
  const bidding = model.phase === "bidding";

  return (
    <section
      className={styles.panel}
      aria-label={bidding ? t("bidding.title") : t("trump.title")}
    >
      <header className={styles.header}>
        <div className={styles.heading}>
          <h2 className={styles.title}>
            {bidding ? t("bidding.title") : t("trump.title")}
          </h2>
          <p className={styles.subtitle}>
            {bidding
              ? t("bidding.subtitle")
              : toAct.viewer
                ? t("trump.subtitle")
                : t("trump.subtitleOther", { name: toAct.name.name })}
          </p>
        </div>
        <p className={styles.badge} data-turn={toAct.viewer || undefined}>
          {toAct.viewer
            ? t("yourTurn")
            : t("waiting", { name: toAct.name.name })}
        </p>
      </header>

      {bidding
        ? model.viewer?.bid === null && (
            <BidForm {...props} text={bidText} setText={setBidText} />
          )
        : model.trumpChoices && (
            <TrumpForm {...props} choices={model.trumpChoices} />
          )}

      <TableBids
        model={model}
        sending={props.pending?.sending === true && bidding}
        stacked={props.stacked}
      />
    </section>
  );
}

type BidProblem = "empty" | "tooHigh" | "zeroLimit" | "dealerSum";

/**
 * The viewer's bid: a number typed and then submitted. It may be typed
 * before their turn and submitted once it comes. A bid that would be
 * refused is never changed for them: it is left as typed, with the reason
 * beneath, and not sent. The most that may be bid and the reasons are the
 * server's, from the options it lists on the viewer's turn; before it,
 * nothing is known to be refused, and nothing is flagged.
 */
function BidForm({
  model,
  onMove,
  text,
  setText,
}: PanelProps & { text: string; setText: (text: string) => void }) {
  const t = useTranslations("table.panel.bid");
  const [checked, setChecked] = useState(false);
  const [pulsing, setPulsing] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const hintId = useId();
  const problemId = useId();

  const options = model.bidOptions;
  const yourTurn = options !== null;
  const tricks = options?.map((option) => option.tricks) ?? [];
  const min = Math.min(...tricks);
  const max = Math.max(...tricks);

  useEffect(() => {
    if (yourTurn) input.current?.focus();
  }, [yourTurn]);

  const value = text === "" ? null : Number(text);
  let problem: BidProblem | null = null;
  if (options) {
    if (value === null) {
      problem = checked ? "empty" : null;
    } else {
      const option = options.find((each) => each.tricks === value);
      if (!option) problem = "tooHigh";
      else if (option.refused === BidReason.ZERO_LIMIT) problem = "zeroLimit";
      else if (option.refused === BidReason.DEALER_SUM) problem = "dealerSum";
    }
  }

  return (
    <form
      className={styles.form}
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        if (!yourTurn) return;
        if (value === null || problem) {
          setChecked(true);
          setPulsing(true);
          return;
        }
        onMove({ kind: "bid", tricks: value });
      }}
    >
      <label className={styles.label} htmlFor={hintId + "-bid"}>
        {t("label")}
      </label>
      <div className={styles.row}>
        <input
          ref={input}
          id={hintId + "-bid"}
          className={styles.field}
          type="text"
          inputMode="numeric"
          pattern="[0-9]*"
          autoComplete="off"
          maxLength={2}
          value={text}
          aria-invalid={problem !== null}
          aria-describedby={problem ? `${hintId} ${problemId}` : hintId}
          data-pulsing={pulsing || undefined}
          onAnimationEnd={() => {
            setPulsing(false);
          }}
          onChange={(event) => {
            setText(event.target.value.replace(/\D/g, ""));
            setChecked(true);
          }}
        />
        <button type="submit" className={styles.submit} disabled={!yourTurn}>
          {t("submit")}
        </button>
      </div>
      <p className={styles.hint} id={hintId}>
        {yourTurn ? (
          <>
            {t("range", { min, max })} {t("ready")}
          </>
        ) : (
          <>
            {t("waiting", { name: model.toAct?.name.name ?? "" })}
            <br />
            {t("early")}
          </>
        )}
      </p>
      {problem && (
        <p
          className={styles.problem}
          id={problemId}
          role="alert"
          data-pulsing={pulsing || undefined}
        >
          {t(`problem.${problem}`, { max, tricks: model.handSize })}
        </p>
      )}
    </form>
  );
}

/** The suits a trump may be, in the order of the hand's suits. */
const SUIT_TRUMPS = [
  Trump.SPADES,
  Trump.HEARTS,
  Trump.CLUBS,
  Trump.DIAMONDS,
] as const;

/**
 * The winning bidder's choice of trump: one of the suits the server lists,
 * or no trumps, chosen and then confirmed.
 */
function TrumpForm({
  pending,
  onMove,
  choices,
}: PanelProps & { choices: readonly Trump[] }) {
  const t = useTranslations("table.panel.trump");
  const names = useTranslations("table");
  const [picked, setPicked] = useState<Trump | null>(null);
  const chosen = picked !== null && choices.includes(picked) ? picked : null;
  const choosing = pending?.move.kind === "trump";

  // The choice takes the focus as the bid field does, when nothing else
  // has it, which also brings it into view below the hand.
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body) {
      form.current?.querySelector("button")?.focus();
    }
  }, []);

  const tile = (
    trump: Trump,
    className: string | undefined,
    content: ReactNode,
  ) => (
    <button
      key={trump}
      type="button"
      className={className}
      aria-pressed={chosen === trump}
      disabled={choosing}
      onClick={() => {
        setPicked(chosen === trump ? null : trump);
      }}
    >
      {content}
    </button>
  );

  return (
    <form
      ref={form}
      className={styles.form}
      onSubmit={(event) => {
        event.preventDefault();
        if (chosen !== null && !choosing) {
          onMove({ kind: "trump", trump: chosen });
        }
      }}
    >
      <div className={styles.suits}>
        {SUIT_TRUMPS.filter((trump) => choices.includes(trump)).map((trump) => {
          const suit: HandSuit = trumpSuit(trump) ?? "spades";
          return tile(
            trump,
            styles.suit,
            <span
              data-suit={suit}
              role="img"
              aria-label={names("suit", { suit })}
            >
              {suitSymbol(suit)}
            </span>,
          );
        })}
      </div>
      {choices.includes(Trump.NONE) &&
        tile(Trump.NONE, styles.noTrumps, names("noTrumps"))}
      <button
        type="submit"
        className={styles.submit}
        disabled={chosen === null || choosing}
      >
        {choosing ? t("choosing") : t("confirm")}
      </button>
      <p className={styles.hint}>{t("hint")}</p>
    </form>
  );
}

/**
 * Every seat's bid, from the viewer's round the table in the order of
 * play, with the seat whose turn it is marked.
 */
function TableBids({
  model,
  sending,
  stacked,
}: {
  model: TableModel;
  /** The viewer's bid is slow to send, and is shown faint until it lands. */
  sending: boolean;
  /**
   * On the stacked table a seat is not where its position word places it
   * (`left` sits in the first row's right-hand column), so the words are
   * left out and the list's order gives each seat.
   */
  stacked: boolean;
}) {
  const t = useTranslations("table.panel");

  return (
    <div className={styles.bids}>
      <h3 className={styles.bidsTitle}>{t("tableBids")}</h3>
      <ul className={styles.bidList}>
        {model.seats.map((seat) => (
          <li
            key={seat.seat}
            className={styles.bidRow}
            aria-current={seat.toAct || undefined}
          >
            <span className={styles.who}>
              <PlayerName seat={seat} />
              {!stacked && (
                <span className={styles.position}>
                  {t("position", { position: seat.position })}
                </span>
              )}
            </span>
            <span
              className={styles.bid}
              data-sending={(sending && seat.viewer) || undefined}
            >
              {seat.bid ?? "—"}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
