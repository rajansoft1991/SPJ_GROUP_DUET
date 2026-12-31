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

  it("keeps a dropdown label searchable by code digits or name letters", () => {
    const state = { code: "27", name: "Maharashtra" };
    expect(matchesSearch("27", state)).toBe(true);
    expect(matchesSearch("maha", state)).toBe(true);
    expect(matchesSearch("27", { code: "29", name: "Karnataka" })).toBe(false);
    expect(matchesSearch("maha", { code: "29", name: "Karnataka" })).toBe(false);
  });
});
