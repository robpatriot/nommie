import { useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";

/**
 * A native modal dialog, open while it is rendered: the owner renders it to
 * open it, and stops on `onClose`, which comes from Escape or a press on the
 * backdrop as well as from the owner's own buttons. The focus goes to
 * `initialFocus` when it opens, and to `opener`, if given, when it closes,
 * however it is closed.
 */
export function ModalDialog({
  className,
  labelledBy,
  initialFocus,
  opener,
  onClose,
  children,
}: {
  className: string | undefined;
  /** The id of the element that titles the dialog. */
  labelledBy: string;
  initialFocus: RefObject<HTMLElement | null>;
  /**
   * The control that opened it. It is named rather than left to the
   * browser, which gives the focus back only to what had it: Safari gives a
   * button none when it is pressed by pointer.
   */
  opener?: RefObject<HTMLElement | null> | undefined;
  onClose: () => void;
  /** One element that fills the dialog, so a press on the dialog itself is the backdrop. */
  children: ReactNode;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  // A press that starts on the content and ends on the backdrop, as when text
  // is selected by dragging, is a click on the dialog itself.
  const pressedInside = useRef(false);

  // A layout effect: its cleanup runs while the dialog is still in the page.
  // The page behind an open dialog is inert and takes no focus, so the dialog
  // is closed first, and an owner cannot give the focus back itself.
  useLayoutEffect(() => {
    const element = dialog.current;
    if (!element) return;
    const openedBy = opener?.current;
    if (!element.open) element.showModal();
    initialFocus.current?.focus();
    return () => {
      if (element.open) element.close();
      openedBy?.focus();
    };
  }, [initialFocus, opener]);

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
      onPointerDown={(event) => {
        pressedInside.current = event.target !== event.currentTarget;
      }}
      onClick={(event) => {
        // The dialog fills its content, so only the backdrop is the
        // dialog itself.
        if (event.target === event.currentTarget && !pressedInside.current) {
          onClose();
        }
      }}
    >
      {children}
    </dialog>
  );
}
