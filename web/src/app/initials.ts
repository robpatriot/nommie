/**
 * The initials of a display name, in upper case: for two or more words, the
 * first character of each of the first two; for one word, its first two.
 * A character is a whole code point, so a letter outside the Basic
 * Multilingual Plane is never split.
 */
export function initials(displayName: string): string {
  const words = displayName.trim().split(/\s+/u).filter(Boolean);
  const [first, second] = words;
  if (first === undefined) return "";
  const letters =
    second === undefined
      ? Array.from(first).slice(0, 2)
      : [Array.from(first)[0], Array.from(second)[0]];
  return letters.join("").toUpperCase();
}
