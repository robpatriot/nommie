import { useEffect, useRef, type ReactNode } from "react";

/**
 * A button that shows and hides a panel below it: a disclosure, not an ARIA
 * menu, so its contents are reached by Tab. The owner holds whether it is
 * open, so that opening one closes another. It closes on a pointer press
 * outside it, and on Escape, which returns the focus to its button; closing
 * on choosing an item is the item's part, through `close`.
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
        <div className={panelClassName}>
          {children(() => {
            onOpenChange(false);
          })}
        </div>
      )}
    </div>
  );
}
