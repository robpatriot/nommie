import { useEffect, useRef, type ReactNode, type RefObject } from "react";

/**
 * A native modal dialog, open while it is rendered: the owner renders it to
 * open it, and stops on `onClose`, which comes from Escape or a press on the
 * backdrop as well as from the owner's own buttons. The focus goes to
 * `initialFocus` when it opens; returning it to the control that opened the
 * dialog is the owner's part.
 */
export function ModalDialog({
  className,
  labelledBy,
  initialFocus,
  onClose,
  children,
}: {
  className: string | undefined;
  /** The id of the element that titles the dialog. */
  labelledBy: string;
  initialFocus: RefObject<HTMLElement | null>;
  onClose: () => void;
  /** One element that fills the dialog, so a press on the dialog itself is the backdrop. */
  children: ReactNode;
}) {
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const element = dialog.current;
    if (!element) return;
    if (!element.open) element.showModal();
    initialFocus.current?.focus();
    return () => {
      if (element.open) element.close();
    };
  }, [initialFocus]);

  return (
    <dialog
      ref={dialog}
      className={className}
      aria-labelledby={labelledBy}
      // Escape is handled here rather than left to the browser, so the
      // owner hears of it however the dialog is implemented.
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          onClose();
        }
      }}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        // The dialog fills its content, so only the backdrop is the
        // dialog itself.
        if (event.target === event.currentTarget) onClose();
      }}
    >
      {children}
    </dialog>
  );
}
