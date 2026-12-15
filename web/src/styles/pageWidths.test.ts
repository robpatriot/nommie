import { describe, expect, it } from "vitest";
import tokens from "./tokens.css?raw";

/** A length token's value, such as "72rem". */
function length(name: string): string {
  const match = new RegExp(`--${name}:\\s*([0-9.]+rem)\\s*;`).exec(tokens);
  if (!match?.[1]) throw new Error(`no length token --${name}`);
  return match[1];
}

describe("the pages' widths", () => {
  it("cap the lobby, the setup screen and the header's row at 72 rem", () => {
    expect(length("page-width-wide")).toBe("72rem");
  });

  it("cap the Game Over and abandoned games' pages at 56 rem", () => {
    expect(length("page-width-medium")).toBe("56rem");
  });

  it("keep the pages of text at 40 rem", () => {
    expect(length("page-width")).toBe("40rem");
  });
});
