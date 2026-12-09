import { useEffect, useState, type RefObject } from "react";
import type { Size } from "./layout";

/**
 * The size of an element's content box, kept current as it changes. Null
 * until it has been measured. The element must take its size from its
 * container, never from what is drawn in it: the table is laid out for this
 * size, and nothing laid out is measured and fed back.
 */
export function useElementSize(
  ref: RefObject<HTMLElement | null>,
): Size | null {
  const [size, setSize] = useState<Size | null>(null);

  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const observer = new ResizeObserver(([entry]) => {
      if (!entry) return;
      const { width, height } = entry.contentRect;
      setSize((previous) =>
        previous?.width === width && previous.height === height
          ? previous
          : { width, height },
      );
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
    };
  }, [ref]);

  return size;
}
