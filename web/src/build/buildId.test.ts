import { createHash } from "node:crypto";
import { describe, expect, it } from "vitest";
import { buildIdOf } from "../api/build";
import { stampBuildId } from "./buildId";

const META = '<meta name="nommie-build" content="" />';

function page(extra = "") {
  return `<!doctype html>
<html lang="en">
  <head>
    <title>Nommie</title>
    ${META}
    <script type="module" src="/assets/index-a1b2c3.js"></script>
  </head>
  <body><div id="root"></div>${extra}</body>
</html>
`;
}

const ID = /^[0-9a-f]{12}$/;

describe("stampBuildId", () => {
  it("gives the same result for the same text", () => {
    expect(stampBuildId(page())).toBe(stampBuildId(page()));
  });

  it("writes the first 12 hex characters of the SHA-256 of the text as given", () => {
    const html = page();
    const expected = createHash("sha256")
      .update(html, "utf8")
      .digest("hex")
      .slice(0, 12);
    expect(buildIdOf(stampBuildId(html))).toBe(expected);
  });

  it("writes an id of 12 lower-case hex characters", () => {
    const id = buildIdOf(stampBuildId(page()));
    expect(id).toMatch(ID);
  });

  it("gives different ids for two texts that differ in one character outside the id", () => {
    const html = page();
    const start = html.indexOf(META);
    const end = start + META.length;
    const base = buildIdOf(stampBuildId(html));
    expect(base).not.toBeNull();
    const seen = new Set<string>([base ?? ""]);
    for (let i = 0; i < html.length; i++) {
      if (i >= start && i < end) continue;
      const replacement = html[i] === "#" ? "~" : "#";
      const changed = html.slice(0, i) + replacement + html.slice(i + 1);
      const id = buildIdOf(stampBuildId(changed));
      expect(id, `a change at ${String(i)}`).not.toBeNull();
      expect(id, `a change at ${String(i)}`).not.toBe(base);
      seen.add(id ?? "");
    }
    // Every one of the changes gave an id of its own as well.
    expect(seen.size).toBe(html.length - META.length + 1);
  });

  it("differs from its input only in the content of the nommie-build element", () => {
    const html = page();
    const result = stampBuildId(html);
    const id = buildIdOf(result);
    expect(id).not.toBeNull();
    expect(result).not.toBe(html);
    expect(result.replace(`content="${id ?? ""}"`, 'content=""')).toBe(html);
  });

  it("works with the attributes in either order and single quotes", () => {
    for (const tag of [
      "<meta content='' name='nommie-build'>",
      '<meta content="" name="nommie-build" />',
      "<meta name='nommie-build' content=''>",
    ]) {
      const html = `<html><head>${tag}</head><body></body></html>`;
      const result = stampBuildId(html);
      expect(buildIdOf(result)).toMatch(ID);
      expect(result.length).toBe(html.length + 12);
    }
  });

  it("throws for a text with no nommie-build element", () => {
    expect(() => stampBuildId("<html><head></head></html>")).toThrow();
    expect(() => stampBuildId("")).toThrow();
    expect(() =>
      stampBuildId(
        '<html><head><meta name="viewport" content=""></head></html>',
      ),
    ).toThrow();
  });

  it("throws for a nommie-build element whose content is not empty", () => {
    expect(() =>
      stampBuildId(
        '<html><head><meta name="nommie-build" content="0123456789ab"></head></html>',
      ),
    ).toThrow();
  });
});
