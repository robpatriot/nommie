import type { Size } from "../table/layout";

const defaultSize: Size = { width: 1024, height: 700 };

/** The size every observed element reports unless a rule matches it. */
let observedSize: Size = defaultSize;

/** Sizes for the elements a predicate matches; the first match wins. */
let rules: { match: (target: Element) => boolean; size: Size }[] = [];

/** Every observer not yet disconnected. */
const live = new Set<FakeResizeObserver>();

export function setObservedSize(size: Size): void {
  observedSize = size;
}

/**
 * Gives the elements `match` accepts a size of their own. Rules are
 * matched when a report runs, so a predicate may read the element as it
 * is then.
 */
export function setObservedSizeOf(
  match: (target: Element) => boolean,
  size: Size,
): void {
  rules.push({ match, size });
}

export function resetObservedSize(): void {
  observedSize = defaultSize;
  rules = [];
}

/**
 * Has every connected observer report again, as sizes are now: one
 * callback for each, with one entry for each of its targets.
 */
export function resizeObserved(): void {
  for (const observer of live) observer.report();
}

function sizeOf(target: Element, fallback: Size): Size {
  return rules.find((rule) => rule.match(target))?.size ?? fallback;
}

/**
 * jsdom lays nothing out, so it has no ResizeObserver. This one reports
 * the size a test chose as an element is first observed, and again when a
 * test calls `resizeObserved`.
 */
export class FakeResizeObserver {
  readonly #callback: ResizeObserverCallback;
  readonly #targets: Element[] = [];
  #connected = true;

  constructor(callback: ResizeObserverCallback) {
    this.#callback = callback;
    live.add(this);
  }

  observe(target: Element): void {
    this.#targets.push(target);
    // The default as it is when observed, as a real first report would be.
    this.#queue([target], observedSize);
  }

  unobserve(target: Element): void {
    const at = this.#targets.indexOf(target);
    if (at !== -1) this.#targets.splice(at, 1);
  }

  disconnect(): void {
    this.#connected = false;
    this.#targets.length = 0;
    live.delete(this);
  }

  /** Queues a report of every target. */
  report(): void {
    this.#queue([...this.#targets], observedSize);
  }

  #queue(targets: Element[], fallback: Size): void {
    if (targets.length === 0) return;
    queueMicrotask(() => {
      if (!this.#connected) return;
      this.#callback(
        targets.map(
          (target) =>
            ({
              target,
              contentRect: { ...sizeOf(target, fallback) },
            }) as unknown as ResizeObserverEntry,
        ),
        this,
      );
    });
  }
}
