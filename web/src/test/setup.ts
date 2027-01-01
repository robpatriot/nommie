import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";
import { FakeResizeObserver, resetObservedSize } from "./resizeObserver";

// Testing Library unmounts between tests on its own only when the test
// functions are globals, and they are not here.
afterEach(cleanup);

globalThis.ResizeObserver = FakeResizeObserver;
afterEach(resetObservedSize);

// jsdom draws a dialog but implements none of its methods. This stands in
// for the two the app calls, with only their effect on `open` and the
// `close` event; the app handles Escape and the backdrop itself. Guarded
// because this file runs for every test, including those with no DOM.
if (typeof HTMLDialogElement !== "undefined") {
  HTMLDialogElement.prototype.showModal = function showModal(
    this: HTMLDialogElement,
  ) {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    if (!this.hasAttribute("open")) return;
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  };
}

// jsdom lays nothing out, so it has nothing to scroll and leaves this out.
if (typeof Element !== "undefined") {
  Element.prototype.scrollIntoView = () => undefined;
}
