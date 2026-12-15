import { describe, expect, it } from "vitest";
import { initials } from "./initials";

describe("initials", () => {
  it.each([
    ["Ada Lovelace", "AL"],
    ["Grace Brewster Hopper", "GB"],
    ["Jean Claude Van Damme", "JC"],
    ["ada lovelace", "AL"],
  ])(
    "takes the first character of each of the first two words of %j",
    (name, expected) => {
      expect(initials(name)).toBe(expected);
    },
  );

  it.each([
    ["Ada", "AD"],
    ["grace", "GR"],
    ["Nommie42", "NO"],
  ])("takes the first two characters of the one word %j", (name, expected) => {
    expect(initials(name)).toBe(expected);
  });

  it("puts them in upper case", () => {
    expect(initials("émile zola")).toBe("ÉZ");
    expect(initials("ñu")).toBe("ÑU");
  });

  it("takes whole code points, never half of a pair", () => {
    // Each of these is one code point and two UTF-16 code units.
    expect(initials("😀 Bob")).toBe("😀B");
    expect(initials("Bob 😀")).toBe("B😀");
    expect(initials("😀😀x")).toBe("😀😀");
    expect(initials("𝒜𝒷 Zed")).toBe("𝒜Z");
  });

  it("gives the one character of a one-character name", () => {
    expect(initials("A")).toBe("A");
  });
});
