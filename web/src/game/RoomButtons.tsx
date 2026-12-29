import { useEffect, useId, useRef, useState, type RefObject } from "react";
import { useTranslations } from "use-intl";
import type { GameSnapshot } from "../gen/nommie/v1/game_pb";
import type { RoomAction } from "../live/roomActions";
import { ConfirmDialog } from "../dialog/ConfirmDialog";
import { ModalDialog } from "../dialog/ModalDialog";
import dialogStyles from "../lobby/CreateGameDialog.module.css";
import controls from "../styles/controls.module.css";
import { ActionTile, type TileKind } from "./ActionTile";
import type { Notice } from "../toast/toasts";
import { inviteLink } from "./invite";
import styles from "./RenameDialog.module.css";

/** The most characters a game's name may have, as the server counts them. */
const MAX_NAME_LENGTH = 40;

/** What the room's buttons need to act: the action in hand, and how to start one. */
export interface RoomControl {
  readonly action: RoomAction | null;
  readonly run: (action: RoomAction) => Promise<boolean>;
  /** Goes to the lobby. */
  readonly onHome: () => void;
}

/** What leaving would do, as the latest snapshot says. */
export type LeaveBody = "pregame" | "pregameLast" | "started" | "startedLast";

/**
 * "Leave". For a seated viewer it asks first, in words that follow the
 * latest snapshot, then leaves and goes home; for anyone else it goes home
 * at once, calling nothing.
 */
export function LeaveButton({
  control,
  body,
}: {
  control: RoomControl;
  /** What leaving would do, or null when the viewer has no seat to leave. */
  body: LeaveBody | null;
}) {
  const t = useTranslations("room.leave");

  if (body === null) {
    return (
      <ActionTile
        kind="leave"
        kicker={t("kicker")}
        label={t("button")}
        onClick={control.onHome}
      />
    );
  }
  return (
    <ConfirmedButton
      control={control}
      action={{ kind: "leave" }}
      kind="leave"
      kicker={t("kicker")}
      label={t("button")}
      title={t("title")}
      body={t(body)}
      confirm={control.action?.kind === "leave" ? t("leaving") : t("confirm")}
      danger={body === "pregameLast" || body === "startedLast"}
      cancel={t("cancel")}
    />
  );
}

/** "Copy invite link", which carries the code of a locked game. */
export function InviteButton({
  snapshot,
  notify,
}: {
  snapshot: GameSnapshot;
  notify: (notice: Notice) => void;
}) {
  const t = useTranslations("setup.actions");
  const { gameId, joinCode } = snapshot;

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(
        inviteLink(window.location.origin, gameId, joinCode),
      );
      notify({ key: "linkCopied" });
    } catch {
      // The address bar holds the link, but never the code.
      notify(
        joinCode
          ? { key: "codeNotCopied", code: joinCode }
          : { key: "linkNotCopied" },
      );
    }
  };

  return (
    <ActionTile
      kind="share"
      kicker={t("copyKicker")}
      label={t("copy")}
      onClick={() => void copy()}
    />
  );
}

/**
 * "Rename game", for the host before the start. It opens a dialog holding
 * the game's name, which sends the new one as a room action.
 */
export function RenameButton({
  control,
  name,
}: {
  control: RoomControl;
  /** The game's name in the latest snapshot. */
  name: string;
}) {
  const t = useTranslations("setup.actions");
  const [isOpen, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  return (
    <>
      <ActionTile
        ref={opener}
        kind="rename"
        kicker={t("renameKicker")}
        label={t("rename")}
        disabled={control.action !== null}
        onClick={() => {
          setOpen(true);
        }}
      />
      {isOpen && (
        <RenameDialog
          control={control}
          name={name}
          opener={opener}
          onClose={() => {
            setOpen(false);
          }}
        />
      )}
    </>
  );
}

/**
 * The name field and its Save. The text is sent as typed: the blank rule
 * is the server's. The page checks only the length, so the server's refusal
 * of it is reached only where their trimming differs. The dialog stays
 * open until the action has left hand: a success stays in hand until the
 * stream shows the new name, so the dialog closes onto it with the tile
 * enabled again to take the focus; a failure ends at once, and its toast
 * is not hidden behind the dialog.
 */
function RenameDialog({
  control,
  name,
  opener,
  onClose,
}: {
  control: RoomControl;
  name: string;
  opener: RefObject<HTMLElement | null>;
  onClose: () => void;
}) {
  const t = useTranslations("room.rename");
  const titleId = useId();
  const helpId = useId();
  const invalidId = useId();
  const field = useRef<HTMLInputElement>(null);
  const [text, setText] = useState(name);
  const [sent, setSent] = useState(false);
  // A second submit may come before the disabled button is drawn.
  const busy = useRef(false);

  const trimmed = text.trim();
  // Counted in code points, as the server counts characters.
  const tooLong = Array.from(trimmed).length > MAX_NAME_LENGTH;
  const saving = sent || control.action?.kind === "rename";
  const working = saving || control.action !== null;
  const disabled = working || tooLong || trimmed === name;

  useEffect(() => {
    if (sent && control.action === null) onClose();
  }, [sent, control.action, onClose]);

  const save = () => {
    if (busy.current || disabled) return;
    busy.current = true;
    void control.run({ kind: "rename", name: text }).then(() => {
      setSent(true);
    });
  };

  return (
    <ModalDialog
      className={dialogStyles.dialog}
      labelledBy={titleId}
      initialFocus={field}
      opener={opener}
      onClose={() => {
        if (!busy.current) onClose();
      }}
    >
      <form
        className={dialogStyles.content}
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        <header className={dialogStyles.heading}>
          <p className={dialogStyles.kicker}>{t("kicker")}</p>
          <h2 className={dialogStyles.title} id={titleId}>
            {t("title")}
          </h2>
        </header>
        <label className={dialogStyles.field}>
          <span>{t("name")}</span>
          <input
            ref={field}
            type="text"
            className={dialogStyles.input}
            value={text}
            readOnly={working}
            aria-invalid={tooLong || undefined}
            aria-describedby={tooLong ? `${helpId} ${invalidId}` : helpId}
            onChange={(event) => {
              setText(event.target.value);
            }}
          />
        </label>
        <p id={helpId} className={dialogStyles.helper}>
          {t("helper")}
        </p>
        {tooLong && (
          <p id={invalidId} className={styles.invalid}>
            {t("tooLong")}
          </p>
        )}
        <div className={dialogStyles.buttons}>
          <button
            type="button"
            className={controls.quiet}
            disabled={working}
            onClick={onClose}
          >
            {t("cancel")}
          </button>
          <button type="submit" className={controls.button} disabled={disabled}>
            {saving ? t("saving") : t("save")}
          </button>
        </div>
      </form>
    </ModalDialog>
  );
}

/** "Delete game", which asks first, then deletes the game and goes home. */
export function DeleteButton({ control }: { control: RoomControl }) {
  const t = useTranslations("room.delete");

  return (
    <ConfirmedButton
      control={control}
      action={{ kind: "delete" }}
      kind="delete"
      kicker={t("kicker")}
      label={t("button")}
      title={t("title")}
      body={t("body")}
      confirm={control.action?.kind === "delete" ? t("deleting") : t("confirm")}
      danger
      cancel={t("cancel")}
    />
  );
}

/**
 * A button that opens a confirm dialog. Cancelled, the dialog closes with
 * the focus back on the button; confirmed, it runs the action, closes, and
 * goes home if the action succeeded.
 */
function ConfirmedButton({
  control,
  action,
  kind,
  kicker,
  label,
  title,
  body,
  confirm,
  danger,
  cancel,
}: {
  control: RoomControl;
  action: RoomAction;
  kind: TileKind;
  kicker: string;
  label: string;
  title: string;
  body: string;
  confirm: string;
  /** Whether confirming deletes the game. */
  danger?: boolean;
  cancel: string;
}) {
  const [isOpen, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  const close = () => {
    setOpen(false);
  };

  return (
    <>
      <ActionTile
        ref={opener}
        kind={kind}
        kicker={kicker}
        label={label}
        disabled={control.action !== null}
        onClick={() => {
          setOpen(true);
        }}
      />
      {isOpen && (
        <ConfirmDialog
          title={title}
          body={body}
          confirm={confirm}
          danger={danger}
          cancel={cancel}
          busy={control.action !== null}
          opener={opener}
          onConfirm={() => {
            void control.run(action).then((ok) => {
              close();
              if (ok) control.onHome();
            });
          }}
          onCancel={close}
        />
      )}
    </>
  );
}
