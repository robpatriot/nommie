// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { browserWake } from "./wake";

function setVisibility(state: DocumentVisibilityState) {
  Object.defineProperty(document, "visibilityState", {
    value: state,
    configurable: true,
  });
  document.dispatchEvent(new Event("visibilitychange"));
}

afterEach(() => {
  Reflect.deleteProperty(document, "visibilityState");
});

describe("browserWake", () => {
  it("fires when the browser comes online", () => {
    const listener = vi.fn();
    const unsubscribe = browserWake().subscribe(listener);
    window.dispatchEvent(new Event("online"));
    expect(listener).toHaveBeenCalledTimes(1);
    unsubscribe();
  });

  it("fires when the tab becomes visible, not when it is hidden", () => {
    const listener = vi.fn();
    const unsubscribe = browserWake().subscribe(listener);
    setVisibility("hidden");
    expect(listener).not.toHaveBeenCalled();
    setVisibility("visible");
    expect(listener).toHaveBeenCalledTimes(1);
    unsubscribe();
  });

  it("fires no more once unsubscribed", () => {
    const listener = vi.fn();
    browserWake().subscribe(listener)();
    window.dispatchEvent(new Event("online"));
    setVisibility("visible");
    expect(listener).not.toHaveBeenCalled();
  });
});
