import { describe, expect, it } from "vitest";
import { buildIdOf } from "../api/build";
import { stampBuildId } from "./buildId";

const page = (content: string, body = "") =>
  `<html><head><meta name="nommie-build" content="${content}" /></head><body>${body}</body></html>`;

describe("stampBuildId", () => {
  it("writes an id that the page can read back and that follows the content", () => {
    const id = buildIdOf(stampBuildId(page("")));
    expect(id).not.toBeNull();
    expect(buildIdOf(stampBuildId(page("")))).toBe(id);

    const other = buildIdOf(stampBuildId(page("", "x")));
    expect(other).not.toBeNull();
    expect(other).not.toBe(id);
  });

  it("throws for a text with no nommie-build element", () => {
    expect(() => stampBuildId("<html><head></head></html>")).toThrow();
  });

  it("throws for a nommie-build element whose content is not empty", () => {
    expect(() => stampBuildId(page("0123456789ab"))).toThrow();
  });
});
