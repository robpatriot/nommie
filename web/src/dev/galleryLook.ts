/**
 * Sets the root's theme and colour scheme from a gallery's address:
 * `theme=high_roller` or `theme=oldtime`, and `scheme=light` or
 * `scheme=dark`. The script in the page's head has already set them from
 * the browser's copy, so what the address does not name is cleared, and a
 * gallery is in Standard and the device's scheme.
 */
export function applyGalleryLook(search: string) {
  const params = new URLSearchParams(search);
  const root = document.documentElement;
  const theme = params.get("theme");
  if (theme === "high_roller" || theme === "oldtime") {
    root.dataset.theme = theme;
  } else {
    delete root.dataset.theme;
  }
  const scheme = params.get("scheme");
  if (scheme === "light" || scheme === "dark") {
    root.style.setProperty("color-scheme", scheme);
  } else {
    root.style.removeProperty("color-scheme");
  }
}
