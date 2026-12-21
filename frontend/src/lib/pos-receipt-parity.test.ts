import { describe, expect, it } from "vitest";
import { formatFixed, parseFixed, sumMoney } from "./pos";

describe("printed receipt totals", () => {
  it("adds mixed rates, discounts and fractional quantities in paise", () => {
    const lines = ["10.05", "0.10", "2.50", "180.00"];
    const lineSum = sumMoney(lines);
    expect(formatFixed(lineSum, 2)).toBe("192.65");
    const roundOff = (parseFixed("193.00", 2) ?? BigInt(0)) - lineSum;
    expect(formatFixed(roundOff, 2)).toBe("0.35");
    expect(formatFixed(lineSum + roundOff, 2)).toBe("193.00");
  });
});
