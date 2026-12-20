import { describe, expect, it } from "vitest";
import tokens from "./tokens.css?raw";

type Scheme = "light" | "dark";
type Pair = { light: string; dark: string };

/** Standard's colours, as they are today. */
const STANDARD: Record<string, [string, string]> = {
  "color-background": ["#e9f2f0", "#0a1210"],
  "color-surface": ["#fafcfa", "#112620"],
  "color-muted": ["#f4f8f5", "#0b1a16"],
  "color-text": ["#12231e", "#e5f4ed"],
  "color-text-muted": ["#5b6e66", "#849c95"],
  "color-border": ["#becec6", "#264439"],
  "color-accent": ["#ef954a", "#78e5ab"],
  "color-accent-strong": ["#a8520f", "#78e5ab"],
  "color-accent-text": ["#12231e", "#092418"],
  "color-danger": ["#cc3b3b", "#f87171"],
  "color-danger-text": ["#fff5f4", "#300808"],
  "color-focus": ["#da6200", "#fbbc62"],
  "color-success": ["#47b575", "#78e5ab"],
  "color-winner": ["#d9a400", "#f2c84b"],
  "color-shadow": ["#000000", "#000000"],
  "color-admin": ["#fbbf24", "#fbbf24"],
  "color-felt-highlight": ["#2a705c", "#1a4c40"],
  "color-felt-base": ["#0e4335", "#06251e"],
  "color-felt-shadow": ["#051b14", "#02100c"],
  "color-card-face": ["#fffcf8", "#fffcf8"],
  "color-card-face-end": ["#eef2f7", "#eef2f7"],
  "color-card-ink": ["#1e293b", "#1e293b"],
  "color-suit-red": ["#e11d48", "#e11d48"],
  "color-suit-black": ["#0f172a", "#0f172a"],
  "color-trump-red": ["#e11d48", "#e11d48"],
  "color-trump-black": ["#0f172a", "#0f172a"],
  "color-trump-outline": ["transparent", "#e5f4ed"],
};

/** What each other theme sets; every other colour is Standard's. */
const HIGH_ROLLER: Record<string, [string, string]> = {
  "color-background": ["#f5f5dc", "#1a0a0a"],
  "color-surface": ["#fffef8", "#2a1515"],
  "color-muted": ["#f8f2e8", "#1f0f0f"],
  "color-text": ["#2a0a0a", "#fff0e6"],
  "color-text-muted": ["#8a5a5a", "#b08870"],
  "color-border": ["#d4a574", "#5a3030"],
  "color-accent": ["#c41e3a", "#ff6b6b"],
  "color-accent-strong": ["#c41e3a", "#ff6b6b"],
  "color-accent-text": ["#fff5f5", "#2a0a0a"],
  "color-danger": ["#dc2626", "#f87171"],
  "color-danger-text": ["#fff5f5", "#2a0a0a"],
  "color-focus": ["#a67c00", "#ffd700"],
  "color-success": ["#16a34a", "#4ade80"],
  "color-winner": ["#daa520", "#ffd700"],
  "color-felt-highlight": ["#8b2a3a", "#6a1a2a"],
  "color-felt-base": ["#5a1a2a", "#3a0a1a"],
  "color-felt-shadow": ["#2a0a1a", "#1a0005"],
  "color-trump-outline": ["transparent", "#fff0e6"],
};

const OLDTIME: Record<string, [string, string]> = {
  "color-background": ["#fef9f5", "#0f0508"],
  "color-surface": ["#fffcfa", "#1a0a10"],
  "color-muted": ["#faede8", "#251015"],
  "color-text": ["#2d0510", "#fce1b8"],
  "color-text-muted": ["#7a3545", "#c96e87"],
  "color-border": ["#e8bac5", "#4a2030"],
  "color-accent": ["#ac0130", "#c96e87"],
  "color-accent-strong": ["#ac0130", "#c96e87"],
  "color-accent-text": ["#fce1b8", "#0f0508"],
  "color-danger": ["#ac0130", "#d94060"],
  "color-danger-text": ["#fff8f5", "#0f0508"],
  "color-focus": ["#ac0130", "#c96e87"],
  "color-success": ["#9a7840", "#c5a870"],
  "color-winner": ["#d5a765", "#fce1b8"],
  "color-shadow": ["#030002", "#030002"],
  "color-felt-highlight": ["#5a1828", "#4a1020"],
  "color-felt-base": ["#2d0510", "#251015"],
  "color-felt-shadow": ["#150208", "#0f0508"],
  "color-trump-outline": ["transparent", "#fce1b8"],
};

const THEMES = [
  { name: "standard", selector: ":root", own: STANDARD },
  {
    name: "high_roller",
    selector: ':root[data-theme="high_roller"]',
    own: HIGH_ROLLER,
  },
  {
    name: "oldtime",
    selector: ':root[data-theme="oldtime"]',
    own: OLDTIME,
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

describe("the values of the colours", () => {
  for (const { name, own } of THEMES) {
    it(`${name} sets exactly the colours its table gives, with the values given`, () => {
      const set = SET.get(name);
      expect([...(set?.keys() ?? [])].sort()).toEqual(Object.keys(own).sort());
      for (const [colour, [light, dark]] of Object.entries(own)) {
        expect(set?.get(colour)).toEqual({ light, dark });
      }
    });
  }

  it("each theme block's selector is exact and follows the :root block", () => {
    const root = tokens.indexOf(":root {");
    const high = tokens.indexOf(':root[data-theme="high_roller"] {');
    const old = tokens.indexOf(':root[data-theme="oldtime"] {');
    expect(root).toBeGreaterThanOrEqual(0);
    expect(high).toBeGreaterThan(root);
    expect(old).toBeGreaterThan(root);
  });
});

for (const { name: theme } of THEMES) {
  describe(`the ${theme} theme's cards' colours`, () => {
    const checks = [
      ["color-card-ink", TEXT_CONTRAST],
      ["color-suit-red", GRAPHIC_CONTRAST],
      ["color-suit-black", GRAPHIC_CONTRAST],
    ] as const;

    for (const [colour, least] of checks) {
      for (const face of ["color-card-face", "color-card-face-end"]) {
        for (const scheme of SCHEMES) {
          it(`--${colour} stands out from --${face} in the ${scheme} scheme`, () => {
            expect(
              contrast(
                token(theme, colour)[scheme],
                token(theme, face)[scheme],
              ),
            ).toBeGreaterThanOrEqual(least);
          });
        }
      }
    }
  });

  describe(`the ${theme} theme's trump colours`, () => {
    for (const scheme of SCHEMES) {
      it(`--color-trump-red stands out from --color-surface in the ${scheme} scheme`, () => {
        expect(
          contrast(
            token(theme, "color-trump-red")[scheme],
            token(theme, "color-surface")[scheme],
          ),
        ).toBeGreaterThanOrEqual(GRAPHIC_CONTRAST);
      });

      // A black suit's edge is its outline where it has one, else the symbol.
      it(`a black suit's edge stands out from --color-surface in the ${scheme} scheme`, () => {
        const outline = rawToken(theme, "color-trump-outline")[scheme];
        const edge =
          outline === "transparent"
            ? token(theme, "color-trump-black")[scheme]
            : outline;
        expect(
          contrast(edge, token(theme, "color-surface")[scheme]),
        ).toBeGreaterThanOrEqual(GRAPHIC_CONTRAST);
      });

      it(`--color-trump-black stands out from its outline in the ${scheme} scheme`, () => {
        const outline = rawToken(theme, "color-trump-outline")[scheme];
        if (outline === "transparent") return;
        expect(
          contrast(token(theme, "color-trump-black")[scheme], outline),
        ).toBeGreaterThanOrEqual(GRAPHIC_CONTRAST);
      });
    }
  });

  describe(`the ${theme} theme's page colours`, () => {
    const grounds = ["color-background", "color-surface", "color-muted"];
    const checks = [
      ["color-text", grounds, TEXT_CONTRAST],
      ["color-text-muted", grounds, TEXT_CONTRAST],
      ["color-focus", grounds, GRAPHIC_CONTRAST],
      ["color-accent-strong", grounds, TEXT_CONTRAST],
      ["color-accent-text", ["color-accent"], TEXT_CONTRAST],
      ["color-danger-text", ["color-danger"], TEXT_CONTRAST],
    ] as const;

    for (const [colour, on, least] of checks) {
      for (const ground of on) {
        for (const scheme of SCHEMES) {
          it(`--${colour} stands out from --${ground} in the ${scheme} scheme`, () => {
            expect(
              contrast(
                token(theme, colour)[scheme],
                token(theme, ground)[scheme],
              ),
            ).toBeGreaterThanOrEqual(least);
          });
        }
      }
    }
  });
}
