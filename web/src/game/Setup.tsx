import { useFormatter, useTranslations } from "use-intl";
import {
  AiDifficulty,
  JoinOption,
  Seat,
  type AiPlayer,
  type GameSnapshot,
  type PregameState,
} from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import { AiLabel, UnavailableLabel, useAiName } from "../table/AiLabel";
import { PlayerName } from "../table/PlayerName";
import { useNameWords } from "../table/PlayView";
import { seatNames, type SeatName } from "../table/seatNames";
import type { Notice } from "../toast/toasts";
import {
  DeleteButton,
  InviteButton,
  LeaveButton,
  RenameButton,
  type RoomControl,
} from "./RoomButtons";
import { ActionIcon } from "./ActionTile";
import { useKeptFocus } from "./useKeptFocus";
import controls from "../styles/controls.module.css";
import tiles from "./ActionTile.module.css";
import styles from "./Setup.module.css";

const SEATS = [Seat.SEAT_1, Seat.SEAT_2, Seat.SEAT_3, Seat.SEAT_4] as const;

/**
 * The AI menu's value for a seat whose player is no longer offered. The
 * other values are the server's labels, and no personality's is empty.
 */
const UNAVAILABLE = "";

/** One seat of the setup screen, as its parts show it. */
interface SetupSeat {
  readonly seat: Seat;
  /** The seat's name, or null for a free seat. */
  readonly name: SeatName | null;
  /** The human's user id, or null for an AI player or a free seat. */
  readonly userId: bigint | null;
  readonly ai: boolean;
  /** The AI player, or null for a human or a free seat. */
  readonly aiPlayer: AiPlayer | null;
  /** The seat holds an AI player the server no longer offers. */
  readonly unoffered: boolean;
  readonly ready: boolean;
  readonly viewer: boolean;
  readonly host: boolean;
}

/** What the setup screen reads from a pregame snapshot. */
interface SetupModel {
  readonly pregame: PregameState;
  readonly seats: readonly SetupSeat[];
  readonly occupied: number;
  readonly ais: number;
  readonly ready: number;
  /** Whether the viewer plays a seat of this game. */
  readonly seated: boolean;
}

export function setupModel(
  snapshot: GameSnapshot,
  pregame: PregameState,
  names: readonly (SeatName | null)[],
): SetupModel {
  const viewerSeat = snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED;
  const notReady = new Set(pregame.notReadySeats);
  const unoffered = new Set(pregame.unofferedAiSeats);
  const seats = pregame.seats.map((each, index): SetupSeat => {
    const seat = SEATS[index] ?? Seat.SEAT_UNSPECIFIED;
    const kind = each.occupant?.kind;
    const userId = kind?.case === "human" ? kind.value.userId : null;
    const name = names[index] ?? null;
    return {
      seat,
      name,
      userId,
      ai: kind?.case === "ai",
      aiPlayer: kind?.case === "ai" ? kind.value : null,
      unoffered: unoffered.has(seat),
      ready: name !== null && !notReady.has(seat),
      viewer: seat === viewerSeat,
      host: userId !== null && userId === pregame.hostUserId,
    };
  });
  return {
    pregame,
    seats,
    occupied: seats.filter((each) => each.name !== null).length,
    ais: seats.filter((each) => each.ai).length,
    ready: seats.filter((each) => each.ready).length,
    seated: viewerSeat !== Seat.SEAT_UNSPECIFIED,
  };
}

/**
 * The game room before the game starts: who sits where and who is ready,
 * with the action that fits the viewer. It uses no services, so the
 * gallery can show it: what it does goes through `control` and `notify`.
 */
export function Setup({
  snapshot,
  pregame,
  user,
  control,
  notify,
}: {
  snapshot: GameSnapshot;
  pregame: PregameState;
  user: User;
  control: RoomControl;
  notify: (notice: Notice) => void;
}) {
  const t = useTranslations("setup");
  const words = useNameWords();
  const names = seatNames(
    pregame.seats.map((each) => each.occupant),
    words,
  );
  const model = setupModel(snapshot, pregame, names);
  const total = model.seats.length;
  const { page, heading } = useKeptFocus(control.action);

  return (
    <main ref={page} className={styles.page}>
      <section className={styles.hero}>
        <div className={styles.intro}>
          <header className={styles.heading}>
            <p className={styles.kicker}>{t("kicker")}</p>
            <h1 ref={heading} tabIndex={-1} className={styles.title}>
              {snapshot.name}
            </h1>
            <p className={styles.muted}>{t("description")}</p>
          </header>
          {model.seated ? (
            <ReadyPanel model={model} control={control} />
          ) : (
            <JoinPanel join={pregame.join} control={control} />
          )}
          {snapshot.joinCode && <JoinCode code={snapshot.joinCode} />}
        </div>
        <div className={styles.aside}>
          <div className={styles.stats}>
            <Stat
              label={t("stats.total.label")}
              value={`${String(model.occupied)}/${String(total)}`}
              description={t("stats.total.description")}
            />
            <Stat
              label={t("stats.ai.label")}
              value={String(model.ais)}
              description={t("stats.ai.description")}
            />
            <Stat
              label={t("stats.ready.label")}
              value={`${String(model.ready)}/${String(total)}`}
              description={t("stats.ready.description")}
            />
          </div>
          <StatusLine model={model} />
          <QuickActions
            model={model}
            snapshot={snapshot}
            user={user}
            control={control}
            notify={notify}
          />
        </div>
      </section>
      <section className={styles.lower}>
        <SetupSeats model={model} control={control} />
        <AiSeats model={model} control={control} />
      </section>
    </main>
  );
}

function Stat({
  label,
  value,
  description,
}: {
  label: string;
  value: string;
  description: string;
}) {
  return (
    <div className={styles.stat}>
      <p className={styles.statLabel}>{label}</p>
      <p className={styles.figure}>{value}</p>
      <p className={styles.small}>{description}</p>
    </div>
  );
}

/** What the game waits for before it can start. */
function StatusLine({ model }: { model: SetupModel }) {
  const t = useTranslations("setup.status");
  const format = useFormatter();
  const { pregame } = model;

  let text: string;
  if (pregame.freeSeats.length > 0) {
    text = t("players", { n: pregame.freeSeats.length });
  } else if (pregame.notReadySeats.length > 0) {
    const listed = new Set(pregame.notReadySeats);
    const waiting = model.seats.filter((each) => listed.has(each.seat));
    const others = waiting
      .filter((each) => !each.viewer)
      .map((each) => each.name?.name ?? "");
    const viewerListed = waiting.some((each) => each.viewer);
    const viewer = !viewerListed
      ? "other"
      : others.length === 0
        ? "only"
        : "also";
    text = t("notReady", {
      viewer,
      n: others.length,
      names: format.list(others, { type: "conjunction" }),
    });
  } else if (pregame.unofferedAiSeats.length > 0) {
    text = t("unoffered");
  } else if (pregame.viewerIsHost) {
    text = t("start");
  } else {
    const host = model.seats.find((each) => each.host);
    text = t("host", { name: host?.name?.name ?? "" });
  }
  return <p className={styles.status}>{text}</p>;
}

/** The code of a locked game, for those seated to pass on. */
function JoinCode({ code }: { code: string }) {
  const t = useTranslations("setup.code");
  return (
    <div className={styles.panel}>
      <h2 className={styles.label}>{t("title")}</h2>
      <p className={styles.figure}>{code}</p>
      <p className={styles.small}>{t("description")}</p>
    </div>
  );
}

function ReadyPanel({
  model,
  control,
}: {
  model: SetupModel;
  control: RoomControl;
}) {
  const t = useTranslations("setup");
  const { action, run } = control;
  const { pregame } = model;
  const viewerSeat = model.seats.find((each) => each.viewer);
  const notReady = viewerSeat
    ? pregame.notReadySeats.includes(viewerSeat.seat)
    : false;
  const canStart =
    pregame.freeSeats.length === 0 &&
    pregame.notReadySeats.length === 0 &&
    pregame.unofferedAiSeats.length === 0;

  let readyText: string;
  if (action?.kind === "setReady") {
    readyText = action.ready ? t("ready.marking") : t("ready.unmarking");
  } else {
    readyText = notReady ? t("ready.mark") : t("ready.unmark");
  }

  return (
    <div className={styles.panel}>
      <h2 className={styles.panelTitle}>{t("ready.title")}</h2>
      <p className={styles.small}>{t("ready.description")}</p>
      <div className={styles.buttons}>
        <button
          type="button"
          className={notReady ? controls.button : controls.quiet}
          disabled={action !== null}
          onClick={() => void run({ kind: "setReady", ready: notReady })}
        >
          {readyText}
        </button>
        {pregame.viewerIsHost && (
          <button
            type="button"
            className={controls.button}
            disabled={action !== null || !canStart}
            onClick={() => void run({ kind: "start" })}
          >
            {action?.kind === "start" ? t("start.starting") : t("start.button")}
          </button>
        )}
      </div>
    </div>
  );
}

/** How a viewer with no seat may take one. */
function JoinPanel({
  join,
  control,
}: {
  join: JoinOption;
  control: RoomControl;
}) {
  const t = useTranslations("setup.join");
  const { action, run } = control;

  switch (join) {
    case JoinOption.FREE_SEAT:
      return (
        <div className={styles.panel}>
          <button
            type="button"
            className={controls.button}
            disabled={action !== null}
            onClick={() => void run({ kind: "join" })}
          >
            {t("free")}
          </button>
        </div>
      );
    case JoinOption.AI_SEAT:
      return (
        <div className={styles.panel}>
          <p className={styles.small}>{t("aiNote")}</p>
          <div className={styles.buttons}>
            <button
              type="button"
              className={controls.button}
              disabled={action !== null}
              onClick={() => void run({ kind: "takeAiSeat" })}
            >
              {t("ai")}
            </button>
          </div>
        </div>
      );
    case JoinOption.FULL:
      return (
        <div className={styles.panel}>
          <p className={styles.small}>{t("full")}</p>
        </div>
      );
    default:
      return null;
  }
}

function QuickActions({
  model,
  snapshot,
  user,
  control,
  notify,
}: {
  model: SetupModel;
  snapshot: GameSnapshot;
  user: User;
  control: RoomControl;
  notify: (notice: Notice) => void;
}) {
  const t = useTranslations("setup.actions");
  const { pregame } = model;

  return (
    <div className={styles.panel}>
      <h2 className={styles.label}>{t("title")}</h2>
      <div className={tiles.tiles}>
        <InviteButton snapshot={snapshot} notify={notify} />
        {pregame.viewerIsHost && (
          <RenameButton control={control} name={snapshot.name} />
        )}
        <LeaveButton
          control={control}
          body={
            model.seated
              ? pregame.leaveDeletesGame
                ? "pregameLast"
                : "pregame"
              : null
          }
        />
        {(pregame.viewerIsHost || user.admin) && (
          <DeleteButton control={control} />
        )}
      </div>
    </div>
  );
}

/** The four seats: who sits in each, and whether they are ready. */
function SetupSeats({
  model,
  control,
}: {
  model: SetupModel;
  control: RoomControl;
}) {
  const t = useTranslations("setup.seats");
  const { action, run } = control;

  return (
    <section className={styles.card}>
      <h2 className={styles.panelTitle}>{t("title")}</h2>
      <ul className={styles.rows}>
        {model.seats.map((each) => (
          <li
            key={each.seat}
            className={each.viewer ? styles.ownRow : styles.row}
          >
            <div className={styles.rowHead}>
              <div>
                <p className={styles.label}>{t("seat", { n: each.seat })}</p>
                <p className={styles.name}>
                  {each.name ? (
                    <PlayerName
                      seat={{ name: each.name, viewer: each.viewer }}
                    />
                  ) : (
                    t("free")
                  )}
                  {each.unoffered ? (
                    <UnavailableLabel />
                  ) : (
                    each.aiPlayer && (
                      <AiLabel
                        ai={each.aiPlayer}
                        standsInFor={each.name?.standsInFor}
                      />
                    )
                  )}
                </p>
              </div>
              {each.name && (
                <span className={each.ready ? styles.readyPill : styles.pill}>
                  {each.ready ? t("ready") : t("notReady")}
                </span>
              )}
            </div>
            <div className={styles.pills}>
              {!each.ai && !each.name && (
                <span className={styles.outlinePill}>{t("open")}</span>
              )}
              {each.host && (
                <span className={styles.outlinePill}>{t("host")}</span>
              )}
              {model.pregame.viewerIsHost &&
                each.userId !== null &&
                !each.viewer && (
                  <button
                    type="button"
                    className={controls.quiet}
                    disabled={action !== null}
                    onClick={() => {
                      if (each.userId === null) return;
                      void run({ kind: "removePlayer", userId: each.userId });
                    }}
                  >
                    {t("remove", { name: each.name?.name ?? "" })}
                  </button>
                )}
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

/**
 * The host's AI players: add the default one, which is the first the server
 * offers, change which player holds a seat, or remove any. A seat whose player the server no longer offers
 * shows as such until the host chooses another.
 */
export function AiSeats({
  model,
  control,
}: {
  model: SetupModel;
  control: RoomControl;
}) {
  const t = useTranslations("setup.ai");
  const seatWords = useTranslations("setup.seats");
  const aiName = useAiName();
  const { action, run } = control;
  const { pregame } = model;
  const offers = pregame.offeredAi;
  const first = offers.at(0);

  if (!pregame.viewerIsHost) {
    return (
      <section className={styles.card}>
        <p className={styles.muted}>{t("notHost")}</p>
      </section>
    );
  }

  const aiSeats = model.seats.filter((each) => each.ai);
  return (
    <section className={styles.card}>
      <h2 className={styles.panelTitle}>{t("title")}</h2>
      <p className={styles.small}>
        {t("summary", { ai: model.ais, filled: model.occupied })}
      </p>
      <div className={styles.buttons}>
        <button
          type="button"
          className={controls.button}
          disabled={
            action !== null ||
            pregame.freeSeats.length === 0 ||
            first === undefined
          }
          onClick={() => {
            if (first !== undefined) {
              void run({
                kind: "addAi",
                personality: first.personality,
                difficulty: first.difficulties[0] ?? AiDifficulty.UNSPECIFIED,
              });
            }
          }}
        >
          {t("add")}
        </button>
      </div>
      {aiSeats.length > 0 ? (
        <ul className={styles.rows}>
          {aiSeats.map((each) => (
            <li key={each.seat} className={styles.row}>
              <div className={styles.rowHead}>
                <div>
                  <p className={styles.label}>
                    {seatWords("seat", { n: each.seat })}
                  </p>
                  <p className={styles.name}>{each.name?.name}</p>
                </div>
                <div className={styles.buttons}>
                  <select
                    className={styles.select}
                    aria-label={t("player.label", { n: each.seat })}
                    value={
                      each.unoffered
                        ? UNAVAILABLE
                        : (each.aiPlayer?.personality ?? UNAVAILABLE)
                    }
                    disabled={action !== null}
                    onChange={(event) => {
                      const offer = offers.find(
                        (entry) => entry.personality === event.target.value,
                      );
                      if (offer !== undefined) {
                        void run({
                          kind: "changeAi",
                          seat: each.seat,
                          personality: offer.personality,
                          difficulty:
                            offer.difficulties[0] ?? AiDifficulty.UNSPECIFIED,
                        });
                      }
                    }}
                  >
                    {each.unoffered && (
                      <option value={UNAVAILABLE} disabled>
                        {t("player.unavailable")}
                      </option>
                    )}
                    {offers.map((offer) => (
                      <option key={offer.personality} value={offer.personality}>
                        {aiName(offer.personality, offer.name)}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    className={styles.removeAi}
                    aria-label={t("remove", { n: each.seat })}
                    title={t("remove", { n: each.seat })}
                    disabled={action !== null}
                    onClick={() =>
                      void run({ kind: "removeAi", seat: each.seat })
                    }
                  >
                    <ActionIcon kind="delete" />
                  </button>
                </div>
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <p className={styles.empty}>{t("none")}</p>
      )}
      <p className={styles.label}>
        {t("open", { n: pregame.freeSeats.length })}
      </p>
    </section>
  );
}
