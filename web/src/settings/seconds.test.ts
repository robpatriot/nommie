import { describe, expect, it } from "vitest";
import { formatSeconds, parseSeconds } from "./seconds";

describe("parseSeconds", () => {
  it.each([
    ["0", 0],
    ["1", 1000],
    ["10", 10000],
    ["02", 2000],
    ["1.5", 1500],
    ["1,5", 1500],
    ["0.5", 500],
    ["0,3", 300],
    ["9.9", 9900],
    ["10.0", 10000],
    ["10,0", 10000],
    [" 1.5 ", 1500],
    ["  7", 7000],
    ["7   ", 7000],
    ["2.0", 2000],
  ])("reads %j as %i milliseconds", (text, ms) => {
    expect(parseSeconds(text)).toBe(ms);
  });

  it.each([
    [""],
    ["   "],
    ["abc"],
    ["1.25"],
    ["10.5"],
    ["11"],
    ["99"],
    ["-1"],
    [".5"],
    [",5"],
    ["1."],
    ["1,"],
    ["1.5.5"],
    ["1 5"],
    ["100"],
    ["001"],
    ["1e1"],
    ["+1"],
    ["1 s"],
    ["１"],
  ])("does not read %j", (text) => {
    expect(parseSeconds(text)).toBeNull();
  });
});

describe("formatSeconds", () => {
  it.each([
    [2000, "en-GB", "2"],
    [1500, "en-GB", "1.5"],
    [0, "en-GB", "0"],
    [10000, "en-GB", "10"],
    [500, "en-GB", "0.5"],
    [9900, "en-GB", "9.9"],
    [1500, "fr-FR", "1,5"],
    [1500, "de-DE", "1,5"],
    [1500, "es-ES", "1,5"],
    [1500, "it-IT", "1,5"],
    [2000, "fr-FR", "2"],
    [10000, "fr-FR", "10"],
  ])("writes %i ms in %s as %j", (ms, locale, text) => {
    expect(formatSeconds(ms, locale)).toBe(text);
  });
});
