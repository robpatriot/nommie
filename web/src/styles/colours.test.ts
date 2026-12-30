import { describe, expect, it } from "vitest";
import tokens from "./tokens.css?raw";

type Scheme = "light" | "dark";
type Pair = { light: string; dark: string };

const THEMES = [
  { name: "standard", selector: ":root" },
  {
    name: "high_roller",
    selector: ':root[data-theme="high_roller"]',
  },
  {
    name: "oldtime",
    selector: ':root[data-theme="oldtime"]',
  },
] as const;

/** The text between a rule's braces. */
function blockOf(selector: string): string {
  const start = tokens.indexOf(`${selector} {`);
  if (start < 0) throw new Error(`no rule for ${selector}`);
  const open = tokens.indexOf("{", start);
  return tokens.slice(open + 1, tokens.indexOf("}", open));
}

/** The colours a block sets with `light-dark()`, by name. */
function colours(block: string): Map<string, Pair> {
  const found = new Map<string, Pair>();
  const pattern = /--([a-z-]+):\s*light-dark\(\s*([^,]+?)\s*,\s*([^)]+?)\s*\)/g;
  for (const match of block.matchAll(pattern)) {
    const [, name, light, dark] = match;
    if (name && light && dark) found.set(name, { light, dark });
  }
  return found;
}

const SET = new Map<string, Map<string, Pair>>(
  THEMES.map(
    ({ name, selector }) => [name, colours(blockOf(selector))] as const,
  ),
);

/** A theme's colour, or Standard's where the theme does not set it. */
function rawToken(theme: string, name: string): Pair {
  const own = THEMES.find((each) => each.name === theme);
  // Set in a form not read here, it would pass on Standard's values.
  if (
    own &&
    !SET.get(theme)?.has(name) &&
    blockOf(own.selector).includes(`--${name}:`)
  ) {
    throw new Error(`--${name} is not a light-dark() colour in ${theme}`);
  }
  const found = SET.get(theme)?.get(name) ?? SET.get("standard")?.get(name);
  if (!found) throw new Error(`no token --${name}`);
  return found;
}

/** A colour token's light and dark values, as hex. */
function token(theme: string, name: string): Pair {
  const pair = rawToken(theme, name);
  for (const value of [pair.light, pair.dark]) {
    if (!/^#[0-9a-f]{6}$/i.test(value)) {
      throw new Error(`--${name} is not a hex colour in ${theme}`);
    }
  }
  return pair;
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

const SCHEMES = ["light", "dark"] as const satisfies readonly Scheme[];

const GROUNDS = ["color-background", "color-surface", "color-muted"];

/** Each colour, what it is seen against, and the least contrast. */
const CHECKS: readonly [string, readonly string[], number][] = [
  ["color-card-ink", ["color-card-face", "color-card-face-end"], TEXT_CONTRAST],
  [
    "color-suit-red",
    ["color-card-face", "color-card-face-end"],
    GRAPHIC_CONTRAST,
  ],
  [
    "color-suit-black",
    ["color-card-face", "color-card-face-end"],
    GRAPHIC_CONTRAST,
  ],
  ["color-text", GROUNDS, TEXT_CONTRAST],
  ["color-text-muted", GROUNDS, TEXT_CONTRAST],
  ["color-accent-strong", GROUNDS, TEXT_CONTRAST],
  ["color-focus", GROUNDS, GRAPHIC_CONTRAST],
  ["color-accent-text", ["color-accent"], TEXT_CONTRAST],
  ["color-danger-text", ["color-danger"], TEXT_CONTRAST],
  ["color-trump-red", ["color-surface"], GRAPHIC_CONTRAST],
];

describe.each(THEMES)("the $name theme's colours", ({ name: theme }) => {
  it.each(SCHEMES)("stand out from what is behind them, %s", (scheme) => {
    const weak: string[] = [];
    const check = (what: string, a: string, b: string, least: number) => {
      const got = contrast(a, b);
      if (got < least) weak.push(`${what}: ${got.toFixed(2)}`);
    };
    for (const [colour, grounds, least] of CHECKS) {
      for (const ground of grounds) {
        check(
          `--${colour} on --${ground}`,
          token(theme, colour)[scheme],
          token(theme, ground)[scheme],
          least,
        );
      }
    }

    // A black suit's edge is its outline where it has one, else the symbol.
    const black = token(theme, "color-trump-black")[scheme];
    const surface = token(theme, "color-surface")[scheme];
    const outline = rawToken(theme, "color-trump-outline")[scheme];
    const outlined = outline !== "transparent";
    check(
      "black trump's edge",
      outlined ? outline : black,
      surface,
      GRAPHIC_CONTRAST,
    );
    if (outlined)
      check("black trump in its outline", black, outline, GRAPHIC_CONTRAST);

    expect(weak).toEqual([]);
  });
});
