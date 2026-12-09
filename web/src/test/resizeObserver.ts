import type { Size } from "../table/layout";

/** The size every observed element reports. A test sets it before render. */
let observedSize: Size = { width: 1024, height: 700 };

export function setObservedSize(size: Size): void {
  observedSize = size;
}

export function resetObservedSize(): void {
  observedSize = { width: 1024, height: 700 };
}

/**
 * jsdom lays nothing out, so it has no ResizeObserver. This one reports the
 * size a test chose, once, as an element is first observed.
 */
export class FakeResizeObserver {
  readonly #callback: ResizeObserverCallback;
  #connected = true;

  constructor(callback: ResizeObserverCallback) {
    this.#callback = callback;
  }

  observe(target: Element): void {
    const size = observedSize;
    queueMicrotask(() => {
      if (!this.#connected) return;
      this.#callback(
        [
          {
            target,
            contentRect: { ...size },
          } as unknown as ResizeObserverEntry,
        ],
        this,
      );
    });
  }

  unobserve(): void {
    // Nothing is watched after the first report.
  }

  disconnect(): void {
    this.#connected = false;
  }
}
