import { describe, expect, it } from "vitest";
import { matchesSearch } from "./search";

describe("matchesSearch", () => {
  const item = { code: "ITM45", name: "Urea 45kg", digits: "31021000" };

  it("searches digits in code and digit fields", () => {
    expect(matchesSearch("45", item)).toBe(true);
    expect(matchesSearch("3102", item)).toBe(true);
    expect(matchesSearch("99", item)).toBe(false);
  });

  it("searches letters in the name and letter part of the code", () => {
    expect(matchesSearch("urea", item)).toBe(true);
    expect(matchesSearch("itm", item)).toBe(true);
    expect(matchesSearch("cement", item)).toBe(false);
  });
});
