import { describe, expect, it } from "vitest";
import { nameLengthOk, tidyName } from "./displayName";

describe("tidyName", () => {
  it.each([
    ["Ada", "Ada"],
    ["  Ada", "Ada"],
    ["Ada  ", "Ada"],
    ["  Ada Lovelace  ", "Ada Lovelace"],
    ["Ada    Lovelace", "Ada Lovelace"],
    ["Ada \t\n Lovelace", "Ada Lovelace"],
    ["\t Ada \n Augusta   Lovelace \n", "Ada Augusta Lovelace"],
    ["", ""],
    ["   ", ""],
    ["\t\n ", ""],
    ["a\u00a0\u00a0b", "a b"],
  ])("tidies %j to %j", (text, tidied) => {
    expect(tidyName(text)).toBe(tidied);
  });

  it("is idempotent", () => {
    for (const text of [" a  b ", "x", "", "  \t ", "é  😀   z"]) {
      expect(tidyName(tidyName(text))).toBe(tidyName(text));
    }
  });
});

describe("nameLengthOk", () => {
  it("refuses the empty name", () => {
    expect(nameLengthOk("")).toBe(false);
  });

  it("accepts 1 character", () => {
    expect(nameLengthOk("a")).toBe(true);
  });

  it("accepts 20 characters and refuses 21", () => {
    expect(nameLengthOk("a".repeat(20))).toBe(true);
    expect(nameLengthOk("a".repeat(21))).toBe(false);
  });

  it("counts code points, not UTF-16 units: 20 emoji pass, 21 do not", () => {
    expect(nameLengthOk("😀".repeat(20))).toBe(true);
    expect(nameLengthOk("😀".repeat(21))).toBe(false);
  });

  it("counts a character outside the Basic Multilingual Plane as one", () => {
    expect(nameLengthOk("a".repeat(19) + "😀")).toBe(true);
    expect(nameLengthOk("a".repeat(20) + "😀")).toBe(false);
  });

  it("counts an inner space as one character", () => {
    expect(nameLengthOk("a ".repeat(10).trim())).toBe(true);
    expect(nameLengthOk("a ".repeat(11).trim())).toBe(false);
  });
});
