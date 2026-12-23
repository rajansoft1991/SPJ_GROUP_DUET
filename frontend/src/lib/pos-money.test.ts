import { describe, expect, it } from "vitest";
import { formatFixed, sumMoney } from "./pos";

describe("sumMoney", () => {
  it("adds receipt amounts in paise", () => {
    expect(formatFixed(sumMoney(["0.10", "0.20"]), 2)).toBe("0.30");
    expect(formatFixed(sumMoney(["180.00", "180.00", "0.00"]), 2)).toBe("360.00");
  });
});
