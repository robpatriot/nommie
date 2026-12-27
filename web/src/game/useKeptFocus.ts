import { useEffect, useRef, type RefObject } from "react";
import type { RoomAction } from "../live/roomActions";

/**
 * Keeps the keyboard's place in the setup room. Every button is disabled
 * while an action is in hand, and a browser takes the focus from a disabled
 * button. Once the action ends, the control that had the focus is given it
 * again, or the heading if that control has gone or stays disabled. The
 * heading has it on arrival too. Focus that is anywhere else is left alone.
 */
export function useKeptFocus(action: RoomAction | null): {
  readonly page: RefObject<HTMLElement | null>;
  readonly heading: RefObject<HTMLHeadingElement | null>;
} {
  const page = useRef<HTMLElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const last = useRef<HTMLElement | null>(null);

  useEffect(() => {
    const element = page.current;
    if (!element) return;
    const onFocusIn = ({ target }: FocusEvent) => {
      // A dialog gives the focus to what opened it, which is disabled if the
      // action is still in hand, so its own controls are not the place to keep.
      if (
        target instanceof HTMLElement &&
        target !== heading.current &&
        !target.closest("dialog")
      ) {
        last.current = target;
      }
    };
    element.addEventListener("focusin", onFocusIn);
    return () => {
      element.removeEventListener("focusin", onFocusIn);
    };
  }, []);

  useEffect(() => {
    if (nothingFocused()) heading.current?.focus({ preventScroll: true });
  }, []);

  const inHand = action !== null;
  const wasInHand = useRef(inHand);
  useEffect(() => {
    const ended = wasInHand.current && !inHand;
    wasInHand.current = inHand;
    if (!ended || !last.current || !nothingFocused()) return;
    if (last.current.isConnected && !last.current.matches(":disabled")) {
      last.current.focus({ preventScroll: true });
    } else {
      heading.current?.focus({ preventScroll: true });
    }
  }, [inHand]);

  return { page, heading };
}

function nothingFocused(): boolean {
  return !document.activeElement || document.activeElement === document.body;
}
