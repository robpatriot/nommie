// @vitest-environment jsdom
import { fireEvent, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { describe, expect, it, vi } from "vitest";
import { ModalDialog } from "./ModalDialog";

const TITLE = "Title";

function Example({ onClose }: { onClose: () => void }) {
  const field = useRef<HTMLInputElement>(null);
  return (
    <ModalDialog
      className={undefined}
      labelledBy="title"
      initialFocus={field}
      onClose={onClose}
    >
      <div data-testid="content">
        <h2 id="title">{TITLE}</h2>
        <input ref={field} data-testid="field" defaultValue="some text" />
      </div>
    </ModalDialog>
  );
}

function setup() {
  const onClose = vi.fn<() => void>();
  render(<Example onClose={onClose} />);
  return {
    onClose,
    dialog: screen.getByRole("dialog"),
    content: screen.getByTestId("content"),
    field: screen.getByTestId("field"),
  };
}

/**
 * A press of the pointer from one element to another, with the click a
 * browser then sends: to the nearest element that holds both.
 */
function press(from: Element, to: Element) {
  fireEvent.pointerDown(from);
  fireEvent.mouseDown(from);
  fireEvent.pointerUp(to);
  fireEvent.mouseUp(to);
  let target: Element | null = from;
  while (target && !target.contains(to)) target = target.parentElement;
  if (!target) throw new Error("no element holds both");
  fireEvent.click(target);
}

describe("a press on a modal dialog", () => {
  it.each(["content", "field"] as const)(
    "that begins on its %s and ends on the backdrop does not close it",
    (from) => {
      const s = setup();
      press(s[from], s.dialog);
      expect(s.onClose).not.toHaveBeenCalled();
    },
  );

  it("that begins and ends on the backdrop closes it", () => {
    const s = setup();
    press(s.dialog, s.dialog);
    expect(s.onClose).toHaveBeenCalledTimes(1);
  });

  it("on the backdrop closes it straight after a drag from the content", () => {
    const s = setup();
    press(s.field, s.dialog);
    press(s.dialog, s.dialog);
    expect(s.onClose).toHaveBeenCalledTimes(1);
  });

  it("on the content does not close it", () => {
    const s = setup();
    press(s.content, s.content);
    expect(s.onClose).not.toHaveBeenCalled();
  });

  it("leaves Escape to close it after a drag from the content", () => {
    const s = setup();
    press(s.field, s.dialog);
    fireEvent.keyDown(s.field, { key: "Escape" });
    expect(s.onClose).toHaveBeenCalledTimes(1);
  });
});
