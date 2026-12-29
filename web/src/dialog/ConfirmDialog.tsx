import { useId, useRef, type RefObject } from "react";
import { ModalDialog } from "./ModalDialog";
import controls from "../styles/controls.module.css";
import styles from "./ConfirmDialog.module.css";

/**
 * A modal question with a confirm and a cancel button, open while it is
 * rendered. The focus starts on cancel, the safe choice. Escape and a press
 * on the backdrop cancel. While `busy`, confirm is disabled and cancel is
 * not.
 */
export function ConfirmDialog({
  title,
  body,
  confirm,
  cancel,
  busy,
  danger = false,
  opener,
  onConfirm,
  onCancel,
}: {
  title: string;
  body: string;
  /** The confirm button's words, which the owner changes while it is busy. */
  confirm: string;
  cancel: string;
  busy: boolean;
  /** Fills the confirm button with the danger colour, for what cannot be undone. */
  danger?: boolean;
  /** Has the focus on closing; left out by an owner that places it itself. */
  opener?: RefObject<HTMLElement | null>;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const titleId = useId();
  const cancelButton = useRef<HTMLButtonElement>(null);

  return (
    <ModalDialog
      className={styles.dialog}
      labelledBy={titleId}
      initialFocus={cancelButton}
      opener={opener}
      onClose={onCancel}
    >
      <div className={styles.content}>
        <h2 className={styles.title} id={titleId}>
          {title}
        </h2>
        <p className={styles.body}>{body}</p>
        <div className={styles.buttons}>
          <button
            ref={cancelButton}
            type="button"
            className={controls.quiet}
            onClick={onCancel}
          >
            {cancel}
          </button>
          <button
            type="button"
            className={danger ? controls.danger : controls.button}
            disabled={busy}
            onClick={onConfirm}
          >
            {confirm}
          </button>
        </div>
      </div>
    </ModalDialog>
  );
}
