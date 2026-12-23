import { useEffect, useState, type RefObject } from "react";

/**
 * Whether `content` is no wider than `box`, kept current as either
 * changes. True until both have been measured. Neither width may depend
 * on what is done with the answer, or the two would feed back.
 */
export function useFits(
  box: RefObject<HTMLElement | null>,
  content: RefObject<HTMLElement | null>,
): boolean {
  const [fits, setFits] = useState(true);

  useEffect(() => {
    const boxElement = box.current;
    const contentElement = content.current;
    if (!boxElement || !contentElement) return;
    let boxWidth: number | null = null;
    let contentWidth: number | null = null;
    const observer = new ResizeObserver((entries) => {
      for (const entry of entries) {
        if (entry.target === boxElement) boxWidth = entry.contentRect.width;
        if (entry.target === contentElement)
          contentWidth = entry.contentRect.width;
      }
      if (boxWidth === null || contentWidth === null) return;
      setFits(contentWidth <= boxWidth);
    });
    observer.observe(boxElement);
    observer.observe(contentElement);
    return () => {
      observer.disconnect();
    };
  }, [box, content]);

  return fits;
}
