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
