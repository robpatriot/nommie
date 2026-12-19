// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { applyGalleryLook } from "./galleryLook";

const root = () => document.documentElement;

afterEach(() => {
  root().removeAttribute("data-scheme");
  root().removeAttribute("data-theme");
});

describe("a gallery's look", () => {
  it.each(["light", "dark"])(
    "sets the root's data-scheme to %s, and no inline colour scheme",
    (scheme) => {
      applyGalleryLook(`?scheme=${scheme}`);
      expect(root().getAttribute("data-scheme")).toBe(scheme);
      expect(root().style.getPropertyValue("color-scheme")).toBe("");
    },
  );

  it.each(["", "?theme=oldtime", "?scheme=blue", "?scheme=Dark"])(
    "leaves no data-scheme when the address is %j, clearing one set before",
    (search) => {
      root().dataset.scheme = "dark";
      applyGalleryLook(search);
      expect(root().hasAttribute("data-scheme")).toBe(false);
      expect(root().style.getPropertyValue("color-scheme")).toBe("");
    },
  );

  it("sets the scheme and the theme together", () => {
    applyGalleryLook("?scheme=light&theme=high_roller");
    expect(root().getAttribute("data-scheme")).toBe("light");
    expect(root().getAttribute("data-theme")).toBe("high_roller");
  });
});
