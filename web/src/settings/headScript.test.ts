import { describe, expect, it } from "vitest";
import html from "../../index.html?raw";

/** The text of the page's inline classic script. */
function inlineScript(): string {
  const match = /<script>([\s\S]*?)<\/script>/.exec(html);
  if (!match?.[1]) throw new Error("index.html has no inline script");
  return match[1];
}

/** Runs `body`, with the names it reads given the values `args`. */
function execute(names: string[], body: string, args: unknown[]) {
  // The script is the page's own text, run as a browser runs it.
  // eslint-disable-next-line @typescript-eslint/no-implied-eval
  const script = new Function(...names, body) as (...given: unknown[]) => void;
  script(...args);
}

/** What the script set on the root. */
interface Effect {
  /** Undefined when no scheme was set. */
  scheme: string | undefined;
  /** Undefined when no theme was set. */
  theme: string | undefined;
}

function rootOf() {
  return {
    style: { colorScheme: "" },
    dataset: {} as Record<string, string | undefined>,
  };
}

function effect(root: ReturnType<typeof rootOf>): Effect {
  // The scheme is chosen by the attribute alone, never by an inline style.
  expect(root.style.colorScheme).toBe("");
  return { scheme: root.dataset.scheme, theme: root.dataset.theme };
}

/** Runs the script in a document whose storage is `storage`. */
function runBoth(storage: unknown): Effect {
  const root = rootOf();
  const document = { documentElement: root };
  execute(["localStorage", "document"], inlineScript(), [storage, document]);
  return effect(root);
}

/** The colour scheme the script set. */
function run(storage: unknown): string | undefined {
  return runBoth(storage).scheme;
}

const holding = (value: string | null) => ({
  getItem: (key: string) => (key === "nommie.colour_scheme" ? value : null),
});

const holdingTheme = (value: string | null) => ({
  getItem: (key: string) => (key === "nommie.theme" ? value : null),
});

const holdingEntries = (scheme: string | null, theme: string | null) => ({
  getItem: (key: string) =>
    key === "nommie.colour_scheme"
      ? scheme
      : key === "nommie.theme"
        ? theme
        : null,
});

describe("the script in the head of index.html", () => {
  it("is classic, and runs before the app's module", () => {
    const script = html.indexOf("<script>");
    const app = html.indexOf('type="module"');
    expect(script).toBeGreaterThan(-1);
    expect(app).toBeGreaterThan(script);
  });

  it.each(["dark", "light"])("sets the root's colour scheme to %s", (value) => {
    expect(run(holding(value))).toBe(value);
  });

  it.each([null, "system", "blue", "", "Dark", "DARK", " dark"])(
    "sets nothing when the entry is %j",
    (value) => {
      expect(run(holding(value))).toBeUndefined();
    },
  );

  it.each(["high_roller", "oldtime"])(
    "sets the root's theme to %s",
    (value) => {
      expect(runBoth(holdingTheme(value)).theme).toBe(value);
    },
  );

  it.each([
    null,
    "standard",
    "blue",
    "",
    "Oldtime",
    "OLDTIME",
    "High_Roller",
    " oldtime",
    "oldtime ",
  ])("sets no theme when the entry is %j", (value) => {
    expect(runBoth(holdingTheme(value)).theme).toBeUndefined();
  });

  it("sets the theme alone when the colour scheme entry is absent or not a choice", () => {
    for (const scheme of [null, "system", "blue", ""]) {
      expect(runBoth(holdingEntries(scheme, "oldtime"))).toEqual({
        scheme: undefined,
        theme: "oldtime",
      });
    }
  });

  it("sets the colour scheme alone when the theme entry is absent or not a choice", () => {
    for (const theme of [null, "standard", "blue", ""]) {
      expect(runBoth(holdingEntries("dark", theme))).toEqual({
        scheme: "dark",
        theme: undefined,
      });
    }
  });

  it("sets both when both entries are valid", () => {
    expect(runBoth(holdingEntries("light", "high_roller"))).toEqual({
      scheme: "light",
      theme: "high_roller",
    });
  });

  it("reads only the entries nommie.colour_scheme and nommie.theme", () => {
    const keys: string[] = [];
    run({
      getItem: (key: string) => {
        keys.push(key);
        return "dark";
      },
    });
    expect([...new Set(keys)].sort()).toEqual([
      "nommie.colour_scheme",
      "nommie.theme",
    ]);
  });

  it("sets nothing and throws nothing when reading the storage throws", () => {
    const storage = {
      getItem: () => {
        throw new DOMException("blocked", "SecurityError");
      },
    };
    expect(() => run(storage)).not.toThrow();
    expect(runBoth(storage)).toEqual({ scheme: undefined, theme: undefined });
  });

  it("sets nothing and throws nothing when only the second read throws", () => {
    const storage = {
      getItem: (key: string) => {
        if (key === "nommie.theme") {
          throw new DOMException("blocked", "SecurityError");
        }
        return null;
      },
    };
    expect(() => runBoth(storage)).not.toThrow();
    expect(runBoth(storage).theme).toBeUndefined();
  });

  it("sets nothing and throws nothing when the storage itself cannot be reached", () => {
    const root = rootOf();
    const document = { documentElement: root };
    const refusing = Object.defineProperty({}, "localStorage", {
      get() {
        throw new DOMException("blocked", "SecurityError");
      },
    });
    expect(() => {
      execute(["window", "document"], `with (window) { ${inlineScript()} }`, [
        refusing,
        document,
      ]);
    }).not.toThrow();
    expect(effect(root)).toEqual({ scheme: undefined, theme: undefined });
  });
});
