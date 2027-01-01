// @vitest-environment jsdom
import { fireEvent, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { offerFocus, useKeyboardFollowed } from "./focus";

let area: HTMLDivElement;
let first: HTMLButtonElement;
let field: HTMLInputElement;
let button: HTMLButtonElement;
let link: HTMLAnchorElement;
let inside: HTMLSpanElement;

const scrolled = vi.fn<(element: Element) => void>();

beforeEach(() => {
  scrolled.mockClear();
  vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (
    this: Element,
  ) {
    scrolled(this);
  });
  area = document.createElement("div");
  first = document.createElement("button");
  area.append(first, document.createElement("button"));
  field = document.createElement("input");
  button = document.createElement("button");
  inside = document.createElement("span");
  button.append(inside);
  link = document.createElement("a");
  link.href = "#there";
  document.body.append(field, button, link, area);
  renderHook(() => {
    useKeyboardFollowed();
  });
});

afterEach(() => {
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

const key = (init: KeyboardEventInit, on: Element = document.body) =>
  fireEvent.keyDown(on, init);

/** Offers the area the focus with no control holding it. */
function offered(): Element | null {
  (document.activeElement as HTMLElement | null)?.blur();
  offerFocus(area);
  return document.activeElement;
}

describe("offering the focus", () => {
  it("gives it to the first button only while the keyboard is in use, and scrolls either way", () => {
    // A page just loaded.
    expect(offered()).toBe(document.body);
    expect(scrolled.mock.calls).toEqual([[area]]);

    key({ key: "Tab" });
    expect(offered()).toBe(first);
    expect(scrolled.mock.calls).toEqual([[area], [area]]);

    fireEvent.pointerDown(document.body);
    expect(offered()).toBe(document.body);
    expect(scrolled).toHaveBeenCalledTimes(3);
  });

  it("counts Tab, and a button or link pressed without a pointer, and nothing else", () => {
    const uncounted = () => {
      key({ key: "Tab", ctrlKey: true });
      key({ key: "Tab", altKey: true });
      key({ key: "Tab", metaKey: true });
      for (const other of ["a", "ArrowDown", "Enter", " ", "F11", "Shift"]) {
        key({ key: other });
      }
      // By a pointer, and on what is neither a button nor a link.
      fireEvent.click(button, { detail: 1 });
      fireEvent.click(document.body, { detail: 0 });
      // Enter in a field clicks its form's button, and the field keeps focus.
      field.focus();
      key({ key: "Enter" }, field);
      fireEvent.click(button, { detail: 0 });
      field.blur();
    };
    const counted = [
      () => key({ key: "Tab" }, field),
      () => key({ key: "Tab", shiftKey: true }),
      () => fireEvent.click(button, { detail: 0 }),
      () => fireEvent.click(link, { detail: 0 }),
      () => fireEvent.click(inside, { detail: 0 }),
    ];

    uncounted();
    expect(offered()).toBe(document.body);

    for (const [index, use] of counted.entries()) {
      fireEvent.pointerDown(document.body);
      use();
      expect(offered(), `counted input ${String(index)}`).toBe(first);
    }

    // What does not count does not undo the use of the keyboard either.
    uncounted();
    expect(offered()).toBe(first);
  });
});
