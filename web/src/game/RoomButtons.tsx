import { useRef, useState } from "react";
import { useTranslations } from "use-intl";
import type { RoomAction } from "../live/roomActions";
import { ConfirmDialog } from "../dialog/ConfirmDialog";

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
  className,
}: {
  control: RoomControl;
  /** What leaving would do, or null when the viewer has no seat to leave. */
  body: LeaveBody | null;
  className: string | undefined;
}) {
  const t = useTranslations("room.leave");

  if (body === null) {
    return (
      <button type="button" className={className} onClick={control.onHome}>
        {t("button")}
      </button>
    );
  }
  return (
    <ConfirmedButton
      control={control}
      action={{ kind: "leave" }}
      className={className}
      label={t("button")}
      title={t("title")}
      body={t(body)}
      confirm={control.action?.kind === "leave" ? t("leaving") : t("confirm")}
      cancel={t("cancel")}
    />
  );
}

/** "Delete game", which asks first, then deletes the game and goes home. */
export function DeleteButton({
  control,
  className,
}: {
  control: RoomControl;
  className: string | undefined;
}) {
  const t = useTranslations("room.delete");

  return (
    <ConfirmedButton
      control={control}
      action={{ kind: "delete" }}
      className={className}
      label={t("button")}
      title={t("title")}
      body={t("body")}
      confirm={control.action?.kind === "delete" ? t("deleting") : t("confirm")}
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
  className,
  label,
  title,
  body,
  confirm,
  cancel,
}: {
  control: RoomControl;
  action: RoomAction;
  className: string | undefined;
  label: string;
  title: string;
  body: string;
  confirm: string;
  cancel: string;
}) {
  const [isOpen, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  const close = () => {
    setOpen(false);
    opener.current?.focus();
  };

  return (
    <>
      <button
        ref={opener}
        type="button"
        className={className}
        disabled={control.action !== null}
        onClick={() => {
          setOpen(true);
        }}
      >
        {label}
      </button>
      {isOpen && (
        <ConfirmDialog
          title={title}
          body={body}
          confirm={confirm}
          cancel={cancel}
          busy={control.action !== null}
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
