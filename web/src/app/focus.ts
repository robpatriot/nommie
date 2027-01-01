import { useEffect } from "react";

/** Marks the element that holds the page, which `PageFrame` draws. */
export const PAGE_FRAME = "data-page-frame";

/**
 * Whether no control has the focus, so that one may take it without taking
 * it from the person. The page's own frame is no control: it has the focus
 * after moving to a page, and after a press on an empty part of it.
 */
export function focusIsFree(): boolean {
  const held = document.activeElement;
  return !held || held === document.body || held.hasAttribute(PAGE_FRAME);
}

/** Whether the person last worked the page with the keyboard. */
let byKeyboard = false;

/** Whether the key is Tab moving the focus, not a switch of tab or window. */
function movesFocus(event: KeyboardEvent): boolean {
  return (
    event.key === "Tab" && !event.ctrlKey && !event.altKey && !event.metaKey
  );
}

/**
 * Whether a click came from no pointer: from a key, or from a screen reader,
 * which may keep the keys it is worked with from the page. Enter in a field
 * clicks its form's button too, but everyone types in fields.
 */
function pressedWithoutPointer(event: MouseEvent): boolean {
  return (
    event.detail === 0 &&
    event.target instanceof Element &&
    event.target.closest("button, a") !== null &&
    !document.activeElement?.matches("input, textarea")
  );
}

/**
 * Follows whether the person works the page with the keyboard, for
 * `offerFocus`. Used once, at the root of the app. Other keys say nothing:
 * they may be a shortcut, or meant for another window.
 */
export function useKeyboardFollowed(): void {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (movesFocus(event)) byKeyboard = true;
    };
    const onClick = (event: MouseEvent) => {
      if (pressedWithoutPointer(event)) byKeyboard = true;
    };
    const onPointerDown = () => {
      byKeyboard = false;
    };
    // Captured, so that a control that stops the event does not hide it.
    document.addEventListener("keydown", onKeyDown, true);
    document.addEventListener("click", onClick, true);
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
      document.removeEventListener("click", onClick, true);
      document.removeEventListener("pointerdown", onPointerDown, true);
      byKeyboard = false;
    };
  }, []);
}

/**
 * Brings `area` into view when the game, not the person, makes it theirs to
 * act in, and gives its first button the focus if they are using the
 * keyboard. Anyone else would see only an unexplained ring around it: with
 * no pointer used since the page loaded, a browser shows the ring on
 * whatever a script focuses. Does nothing while a control has the focus.
 */
export function offerFocus(area: HTMLElement | null): void {
  if (!area || !focusIsFree()) return;
  area.scrollIntoView({ block: "nearest", inline: "nearest" });
  if (byKeyboard) area.querySelector("button")?.focus();
}
