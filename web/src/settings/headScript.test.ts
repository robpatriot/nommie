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

/** Runs the script in a document whose storage is `storage`. */
function run(storage: unknown): string {
  const root = { style: { colorScheme: "" } };
  const document = { documentElement: root };
  execute(["localStorage", "document"], inlineScript(), [storage, document]);
  return root.style.colorScheme;
}

const holding = (value: string | null) => ({
  getItem: (key: string) => (key === "nommie.colour_scheme" ? value : null),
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
      expect(run(holding(value))).toBe("");
    },
  );

  it("reads only the entry nommie.colour_scheme", () => {
    const keys: string[] = [];
    run({
      getItem: (key: string) => {
        keys.push(key);
        return "dark";
      },
    });
    expect(keys).toEqual(["nommie.colour_scheme"]);
  });

  it("sets nothing and throws nothing when reading the storage throws", () => {
    const storage = {
      getItem: () => {
        throw new DOMException("blocked", "SecurityError");
      },
    };
    expect(() => run(storage)).not.toThrow();
    expect(run(storage)).toBe("");
  });

  it("sets nothing and throws nothing when the storage itself cannot be reached", () => {
    const root = { style: { colorScheme: "" } };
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
    expect(root.style.colorScheme).toBe("");
  });
});
