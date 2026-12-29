import { expect, it } from "vitest";
import { nameLengthOk, tidyName } from "./displayName";

it.each([
  ["\t Ada \n Augusta   Lovelace \n", "Ada Augusta Lovelace"],
  ["a\u00a0\u00a0b", "a b"],
  ["   ", ""],
])("tidies %j to %j", (text, tidied) => {
  expect(tidyName(text)).toBe(tidied);
});

it("accepts 1 to 20 characters, counted as code points", () => {
  expect(nameLengthOk("")).toBe(false);
  expect(nameLengthOk("a")).toBe(true);
  expect(nameLengthOk("😀".repeat(20))).toBe(true);
  expect(nameLengthOk("😀".repeat(21))).toBe(false);
});
