import { describe, expect, it } from "vitest";
import { entryDateLimits, workingYearBounds } from "./fiscal-year";

describe("working year dates", () => {
  it("bounds an April year and a January year", () => {
    expect(workingYearBounds("2627", 4)).toEqual({
      min: "2026-04-01",
      max: "2027-03-31",
    });
    expect(workingYearBounds("2008", 1)).toEqual({
      min: "2008-01-01",
      max: "2008-12-31",
    });
  });

  it("keeps a voucher date inside the chosen year and not after today", () => {
    expect(entryDateLimits("2026-12-25", "2627", 4)).toEqual({
      min: "2026-04-01",
      max: "2026-12-25",
    });
    expect(entryDateLimits("2026-12-25", "2526", 4)).toEqual({
      min: "2025-04-01",
      max: "2026-03-31",
    });
  });
});
