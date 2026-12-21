import { describe, expect, it } from "vitest";
import tokens from "./tokens.css?raw";

/** A length token's value, such as "72rem". */
function length(name: string): string {
  const match = new RegExp(`--${name}:\\s*([0-9.]+rem)\\s*;`).exec(tokens);
  if (!match?.[1]) throw new Error(`no length token --${name}`);
  return match[1];
}

describe("the pages' widths", () => {
  it("caps every page, the table and the header's row at 72 rem", () => {
    expect(length("page-width")).toBe("72rem");
  });

  it("caps the settings at 56 rem", () => {
    expect(length("page-width-narrow")).toBe("56rem");
  });
});
