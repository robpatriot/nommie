/** The most characters the server accepts in a display name. */
export const MAX_DISPLAY_NAME = 20;

/**
 * A name tidied as the server tidies it: the whitespace at its ends removed
 * and each run of it inside made one space. JavaScript's whitespace and
 * Go's differ on a few rare characters (U+FEFF, U+0085), so this is a check
 * before sending; the server's answer decides.
 */
export function tidyName(text: string): string {
  return text.trim().replace(/\s+/g, " ");
}

/**
 * Whether a tidied name has a length the server accepts, counted in
 * characters (code points), as the server counts them, not UTF-16 units.
 */
export function nameLengthOk(tidied: string): boolean {
  const length = Array.from(tidied).length;
  return length >= 1 && length <= MAX_DISPLAY_NAME;
}
