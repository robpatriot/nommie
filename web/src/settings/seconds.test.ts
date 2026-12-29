import { describe, expect, it } from "vitest";
import { formatSeconds, parseSeconds } from "./seconds";

describe("parseSeconds", () => {
  it.each([
    ["0", 0],
    ["02", 2000],
    ["1.5", 1500],
    ["1,5", 1500],
    [" 7 ", 7000],
    ["10.0", 10000],
  ])("reads %j as %i milliseconds", (text, ms) => {
    expect(parseSeconds(text)).toBe(ms);
  });

  it.each(["", "abc", "1.25", "10.5", "11", "-1", ".5", "1."])(
    "does not read %j",
    (text) => {
      expect(parseSeconds(text)).toBeNull();
    },
  );
});

describe("formatSeconds", () => {
  it.each([
    [2000, "en-GB", "2"],
    [1500, "en-GB", "1.5"],
    [1500, "fr-FR", "1,5"],
  ])("writes %i ms in %s as %j", (ms, locale, text) => {
    expect(formatSeconds(ms, locale)).toBe(text);
  });
});
