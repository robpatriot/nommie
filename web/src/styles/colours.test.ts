import { describe, expect, it } from "vitest";
import tokens from "./tokens.css?raw";

/** A colour token's light and dark values, as `light-dark()` gives them. */
function token(name: string): { light: string; dark: string } {
  const match = new RegExp(
    `--${name}:\\s*light-dark\\((#[0-9a-f]{6}),\\s*(#[0-9a-f]{6})\\)`,
    "i",
  ).exec(tokens);
  if (!match?.[1] || !match[2]) throw new Error(`no token --${name}`);
  return { light: match[1], dark: match[2] };
}

/** Relative luminance, as WCAG defines it. */
function luminance(hex: string): number {
  const channels = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  const [r = 0, g = 0, b = 0] = channels;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return ((hi ?? 0) + 0.05) / ((lo ?? 0) + 0.05);
}

/** WCAG's least contrast for text of ordinary size. */
const TEXT_CONTRAST = 4.5;
/** WCAG's least contrast for graphics, such as a suit or a focus ring. */
const GRAPHIC_CONTRAST = 3;

describe("the cards' colours", () => {
  const checks = [
    ["color-card-ink", TEXT_CONTRAST],
    ["color-suit-red", GRAPHIC_CONTRAST],
    ["color-suit-black", GRAPHIC_CONTRAST],
  ] as const;

  for (const [colour, least] of checks) {
    for (const face of ["color-card-face", "color-card-face-end"]) {
      for (const scheme of ["light", "dark"] as const) {
        it(`--${colour} stands out from --${face} in the ${scheme} scheme`, () => {
          expect(
            contrast(token(colour)[scheme], token(face)[scheme]),
          ).toBeGreaterThanOrEqual(least);
        });
      }
    }
  }
});

describe("the trump pill's colours", () => {
  for (const colour of ["color-trump-red", "color-trump-black"]) {
    for (const scheme of ["light", "dark"] as const) {
      it(`--${colour} stands out from --color-surface in the ${scheme} scheme`, () => {
        expect(
          contrast(token(colour)[scheme], token("color-surface")[scheme]),
        ).toBeGreaterThanOrEqual(GRAPHIC_CONTRAST);
      });
    }
  }
});

describe("the page's colours", () => {
  const grounds = ["color-background", "color-surface", "color-muted"];
  const checks = [
    ["color-text-muted", grounds, TEXT_CONTRAST],
    ["color-focus", grounds, GRAPHIC_CONTRAST],
    ["color-accent-text", ["color-accent"], TEXT_CONTRAST],
  ] as const;

  for (const [colour, on, least] of checks) {
    for (const ground of on) {
      for (const scheme of ["light", "dark"] as const) {
        it(`--${colour} stands out from --${ground} in the ${scheme} scheme`, () => {
          expect(
            contrast(token(colour)[scheme], token(ground)[scheme]),
          ).toBeGreaterThanOrEqual(least);
        });
      }
    }
  }
});
