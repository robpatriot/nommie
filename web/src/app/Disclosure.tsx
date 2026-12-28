import { useEffect, useRef, type ReactNode } from "react";

/**
 * A button that shows and hides a panel below it: a disclosure, not an ARIA
 * menu, so its contents are reached by Tab. The owner holds whether it is
 * open, so that opening one closes another. It closes on a pointer press
 * outside it, and on Escape; closing on choosing an item is the item's part,
 * through `close`. Both of the last return the focus to its button, since the
 * item that had it is gone; an item that leads to another page moves it on.
 */
export function Disclosure({
  open,
  onOpenChange,
  className,
  buttonClassName,
  panelClassName,
  label,
  button,
  children,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  className: string | undefined;
  buttonClassName: string | undefined;
  panelClassName: string | undefined;
  /** The button's accessible name. */
  label: string;
  /** What the button shows. */
  button: ReactNode;
  children: (close: () => void) => ReactNode;
}) {
  const wrapper = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (!wrapper.current?.contains(event.target as Node)) {
        onOpenChange(false);
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onOpenChange(false);
        opener.current?.focus();
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open, onOpenChange]);

  return (
    <div ref={wrapper} className={className}>
      <button
        ref={opener}
        type="button"
        className={buttonClassName}
        aria-label={label}
        aria-expanded={open}
        onClick={() => {
          onOpenChange(!open);
        }}
      >
        {button}
      </button>
      {open && (
        <Panel
          className={panelClassName}
          close={() => {
            onOpenChange(false);
            opener.current?.focus();
          }}
        >
          {children}
        </Panel>
      )}
    </div>
  );
}

/**
 * What the button shows and hides. A component, so that `close` reaches the
 * items as a prop: called while the disclosure renders, a function that
 * reads its ref breaks React's rule for refs.
 */
function Panel({
  className,
  close,
  children,
}: {
  className: string | undefined;
  close: () => void;
  children: (close: () => void) => ReactNode;
}) {
  return <div className={className}>{children(close)}</div>;
}
