import { useTranslations } from "use-intl";
import { Seat, type GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import { progressOf } from "../table/tableModel";
import type { Notice } from "../toast/toasts";
import {
  DeleteButton,
  InviteButton,
  LeaveButton,
  type RoomControl,
} from "./RoomButtons";
import controls from "../styles/controls.module.css";
import tiles from "./ActionTile.module.css";
import styles from "./TableActions.module.css";

/**
 * The room's buttons at the foot of the table's side column: inviting others
 * to watch, for those who play, leaving, taking a seat back, and deleting, as the latest snapshot allows. Once the
 * game is over nobody may leave or return to it, so only a way home is left.
 */
export function TableActions({
  snapshot,
  user,
  control,
  notify,
}: {
  /** The latest snapshot, whatever moment the table shows. */
  snapshot: GameSnapshot;
  user: User;
  control: RoomControl;
  notify: (notice: Notice) => void;
}) {
  const t = useTranslations("room");
  const state = snapshot.state.case;
  const over = state === "finished";
  const progress = progressOf(snapshot);

  if (over || !progress) {
    return (
      <div className={tiles.tiles}>
        <LeaveButton control={control} body={null} />
      </div>
    );
  }

  const seated =
    (snapshot.viewer?.seat ?? Seat.SEAT_UNSPECIFIED) !== Seat.SEAT_UNSPECIFIED;
  const host = progress.hostUserId === user.id;
  return (
    <div className={styles.actions}>
      {progress.canTakeSeatBack && (
        <button
          type="button"
          className={controls.button}
          disabled={control.action !== null}
          onClick={() => void control.run({ kind: "takeSeatBack" })}
        >
          {t("seatBack.button")}
        </button>
      )}
      <div className={tiles.tiles}>
        {seated && <InviteButton snapshot={snapshot} notify={notify} />}
        <LeaveButton
          control={control}
          body={
            seated
              ? progress.leaveDeletesGame
                ? "startedLast"
                : "started"
              : null
          }
        />
        {(host || user.admin) && <DeleteButton control={control} />}
      </div>
    </div>
  );
}
